import {test,expect} from '@playwright/test';
import {build} from 'esbuild';
import {readFile,writeFile} from 'node:fs/promises';
import path from 'node:path';
import {launchExtension,fixtureURL} from './helpers';
import type {FetchOutcome} from '../../src/public-fetch';

test('production worker follows only verified public redirect hops and keeps configured identity',async()=>{
  const bundle=await build({entryPoints:[path.resolve('src/public-fetch.ts')],bundle:true,format:'iife',globalName:'DocSyncFetch',platform:'browser',write:false,target:'chrome120'});
  const {context,worker,id}=await launchExtension({rendered:false,testOrigins:['https://source.android.com/*'],testWorkerScripts:['fetch-harness.js'],testFiles:{'fetch-harness.js':bundle.outputFiles[0]!.text}});
  try{
    let final='https://source.android.com/docs/core/final/';const localized=fixtureURL+'?hl=zh-cn';
    const fixture=await readFile('tests/fixtures/article.html','utf8');
    let location='./final/';let redirectStatus=302;let source=fixtureURL;let finalStatus=200;let mode='relative';
    const requests:{url:string;cookie:boolean;authorization:boolean;language:string}[]=[];
    const outcomes:{name:string;ok:boolean;requests:number;diagnostics?:string[]}[]=[];
    await context.addCookies([{name:'docsync-test-session',value:'must-not-be-sent',url:fixtureURL}]);
    await context.route('https://**/*',async route=>{
      const request=route.request();const url=request.url();const headers=await request.allHeaders();
      requests.push({url,cookie:!!headers.cookie,authorization:!!headers.authorization,language:headers['accept-language'] || ''});
      if(url===source){await route.fulfill({status:redirectStatus,headers:{...(mode==='missing'?{}:{location}),'content-type':'text/html'},body:''});return;}
      if(mode==='loop' && url===final){await route.fulfill({status:302,headers:{location:source},body:''});return;}
      if(mode==='limit' && /^https:\/\/source\.android\.com\/docs\/core\/hop[123]$/.test(url)){const n=Number(url.at(-1));await route.fulfill({status:302,headers:{location:'./hop'+(n+1)},body:''});return;}
      if((mode==='relative' && url===final) || (mode==='locale' && url===localized)){
        const canonical=mode==='locale'?fixtureURL:final;
        const html=fixture.replace(fixtureURL,canonical).replace('/docs/security#overview','child#overview');
        await route.fulfill({status:finalStatus,contentType:'text/html; charset=utf-8',body:html});return;
      }
      await route.abort();
    });
    const acquire=async(input:string):Promise<FetchOutcome>=>await worker.evaluate(async url=>{
      const harness=globalThis as unknown as {DocSyncFetch:{fetchPublicHTML:(url:string,signal:AbortSignal)=>Promise<FetchOutcome>}};
      return await harness.DocSyncFetch.fetchPublicHTML(url,AbortSignal.timeout(10000));
    },input);
    const nonce='redirect-parser';const page=await context.newPage();await page.goto(`chrome-extension://${id}/snapshot.html#${nonce}`);
    for(const status of [301,302,303,307,308]){
      redirectStatus=status;requests.length=0;
      const result=await acquire(source);expect(result,JSON.stringify({ok:result.ok,diagnostics:result.diagnostics})).toMatchObject({ok:true,url:source,final_url:final});
      expect(requests.map(item=>item.url)).toEqual([source,final]);expect(result.diagnostics).toContain('redirect_hops:1');
      if(!result.ok || !('html' in result)) throw new Error('Expected public HTML');
      const parsed=await worker.evaluate(async message=>await chrome.runtime.sendMessage(message),{type:'docsync:parse-snapshot',nonce,url:source,final_url:result.final_url,html:result.html});
      expect(parsed.ok,JSON.stringify({error:parsed.error})).toBe(true);expect(parsed.url).toBe(source);expect(parsed.markdown).toContain(final+'child#overview');
      expect(requests.every(item=>!item.cookie && !item.authorization)).toBe(true);
      outcomes.push({name:'relative-'+status,ok:result.ok,requests:requests.length,diagnostics:result.diagnostics});
    }
    final='https://source.android.com/docs/authentication/overview/';location='/docs/authentication/overview/';requests.length=0;
    const authTopic=await acquire(source);expect(authTopic).toMatchObject({ok:true,url:source,final_url:final});expect(requests.map(item=>item.url)).toEqual([source,final]);
    outcomes.push({name:'public-authentication-topic',ok:authTopic.ok,requests:requests.length,diagnostics:authTopic.diagnostics});
    final='https://source.android.com/docs/core/final/';
    redirectStatus=302;mode='locale';location='?hl=zh-cn';requests.length=0;
    const selected=await acquire(source);expect(selected).toMatchObject({ok:true,url:source,final_url:localized});expect(selected.diagnostics).toContain('effective_language:zh-cn');
    expect(requests[0]?.language).toBe(requests[1]?.language);outcomes.push({name:'publisher-locale',ok:selected.ok,requests:requests.length,diagnostics:selected.diagnostics});
    source=fixtureURL+'?hl=zh-CN';requests.length=0;
    expect(await acquire(source)).toMatchObject({ok:true,url:source,final_url:localized});expect(requests).toHaveLength(2);
    const blocked:[string,string,string][]=[
      ['cross-origin','https://docs.example.org/article','unexpected_document'],
      ['sign-in','https://accounts.google.com/ServiceLogin?continue=https%3A%2F%2Fsource.android.com%2Fdocs%2Fa','auth_required'],
      ['challenge','/docs/challenge','access_denied'],
      ['private-network','https://127.0.0.1/','unexpected_document'],
      ['encoded-path','./%2e%2e/secret','unexpected_document'],
      ['secret-selector','/docs/core/final?token=secret','unexpected_document'],
      ['ambiguous-location','/docs/a,/docs/b','unexpected_document'],
      ['language-switch','?hl=en','unexpected_document'],
    ];
    for(const [name,target,code] of blocked){
      mode='blocked';location=target;requests.length=0;const result=await acquire(source);
      expect(result,JSON.stringify({name,diagnostics:result.diagnostics,error:'error' in result?result.error:undefined})).toMatchObject({ok:false,url:source,error_code:code});expect(requests.map(item=>item.url)).toEqual([source]);
      expect(JSON.stringify(result)).not.toContain(target);outcomes.push({name,ok:result.ok,requests:requests.length,diagnostics:result.diagnostics});
    }
    source=fixtureURL;location='./final/';mode='relative';finalStatus=429;requests.length=0;
    expect(await acquire(source)).toMatchObject({ok:false,url:source,error_code:'rate_limited'});expect(requests.map(item=>item.url)).toEqual([source,final]);
    mode='loop';requests.length=0;const loop=await acquire(source);expect(loop).toMatchObject({ok:false,diagnostics:expect.arrayContaining(['redirect_rejected:loop'])});expect(requests).toHaveLength(2);outcomes.push({name:'loop',ok:loop.ok,requests:requests.length,diagnostics:loop.diagnostics});
    mode='limit';location='./hop1';requests.length=0;const limit=await acquire(source);expect(limit).toMatchObject({ok:false,diagnostics:expect.arrayContaining(['redirect_rejected:hop_limit'])});expect(requests).toHaveLength(4);outcomes.push({name:'limit',ok:limit.ok,requests:requests.length,diagnostics:limit.diagnostics});
    mode='missing';requests.length=0;expect(await acquire(source)).toMatchObject({ok:false,diagnostics:expect.arrayContaining(['redirect_rejected:unavailable_or_ambiguous_headers'])});expect(requests).toHaveLength(1);
    await writeFile('test-results/redirect-policy.json',JSON.stringify({browser:context.browser()?.version(),outcomes},null,2));
  }finally{await context.close();}
});
