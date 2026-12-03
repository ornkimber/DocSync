import {test,expect} from '@playwright/test';
import {build} from 'esbuild';
import {readFile,writeFile} from 'node:fs/promises';
import path from 'node:path';
import {launchExtension,fixtureURL} from './helpers';
import type {FetchOutcome} from '../../src/public-fetch';

test('Chinese browser locale retains configured identity and refuses login or invalid targets',async()=>{
  // Bundle the production fetch module unchanged into the temporary test copy.
  // There is no test message endpoint or alternate fetch mode in production.
  const bundle=await build({entryPoints:[path.resolve('src/public-fetch.ts')],bundle:true,format:'iife',globalName:'DocSyncFetch',platform:'browser',write:false,target:'chrome120'});
  const {context,worker,id}=await launchExtension({rendered:false,locale:'zh-CN',testOrigins:['https://source.android.com/*'],testWorkerScripts:['fetch-harness.js'],testFiles:{
    'fetch-harness.html':'<!doctype html><html><head><meta charset="utf-8"><script src="fetch-harness.js"></script></head><body>Isolated production fetch test</body></html>',
    'fetch-harness.js':bundle.outputFiles[0]!.text,
  }});
  try{
    const localizedURL=fixtureURL+'?hl=zh-CN';
    const loginRedirect='https://source.android.com/docs/core/login-redirect';
    const pathRedirect='https://source.android.com/docs/core/path-redirect';
    const observations:{url:string;language:string;status:number;cookie:boolean;authorization:boolean}[]=[];
    const unexpectedRequests:string[]=[];
    const article=await readFile('tests/fixtures/article.html','utf8');
    await context.route('https://**/*',async route=>{
      const request=route.request();const url=request.url();const headers=await request.allHeaders();
      const language=headers['accept-language'] || '';
      let status=200;let location:string|undefined;let body=article;
      if(url===fixtureURL && language!=='en'){status=302;location=localizedURL;}
      else if(url===localizedURL){body=article.replace('lang="en"','lang="zh-CN"').replaceAll('DocSync architecture fixture','DocSync 架构文档');}
      else if(url===loginRedirect){status=302;location='https://accounts.google.com/ServiceLogin';}
      else if(url===pathRedirect){status=302;location='https://source.android.com/docs/%73ecurity';}
      else if(url!==fixtureURL){unexpectedRequests.push(url);await route.abort();return;}
      observations.push({url,language,status,cookie:!!headers.cookie,authorization:!!headers.authorization});
      await route.fulfill({status,headers:{'content-type':'text/html; charset=utf-8',...(location?{location}:{})},body});
    });
    const page=await context.newPage();await page.goto(`chrome-extension://${id}/fetch-harness.html`);
    expect(await page.evaluate(()=>navigator.language)).toBe('zh-CN');
    const baseline=await page.evaluate(async url=>{
      const response=await fetch(url,{credentials:'omit',redirect:'manual',referrerPolicy:'no-referrer',cache:'no-store',targetAddressSpace:'public'} as RequestInit);
      return {status:response.status,type:response.type};
    },fixtureURL);
    expect(observations[0]?.language.toLowerCase()).toContain('zh-cn');expect(observations[0]?.status).toBe(302);
    expect(baseline.type==='opaqueredirect' || baseline.status===302).toBe(true);
    const acquire=async(url:string):Promise<FetchOutcome>=>await worker.evaluate(async input=>{
      const harness=globalThis as unknown as {DocSyncFetch:{fetchPublicHTML:(url:string,signal:AbortSignal)=>Promise<FetchOutcome>}};
      return await harness.DocSyncFetch.fetchPublicHTML(input,AbortSignal.timeout(10000));
    },url);
    const negotiated=await acquire(fixtureURL);expect(negotiated).toMatchObject({ok:true,url:fixtureURL,final_url:localizedURL,status:200});
    const translated=await acquire(localizedURL);expect(translated).toMatchObject({ok:true,url:localizedURL,status:200});
    expect(observations.at(-1)?.language.toLowerCase()).toContain('zh-cn');
    if(!translated.ok || !('html' in translated)) throw new Error('Expected a localized HTML snapshot');
    const nonce='localized-snapshot';const parser=await context.newPage();await parser.goto(`chrome-extension://${id}/snapshot.html#${nonce}`);
    const parsed=await worker.evaluate(async message=>await chrome.runtime.sendMessage(message),{type:'docsync:parse-snapshot',nonce,url:localizedURL,html:translated.html});
    expect(parsed.ok,JSON.stringify({error:parsed.error,diagnostics:parsed.diagnostics})).toBe(true);
    expect(parsed.url).toBe(localizedURL);expect(parsed.title).toBe('DocSync 架构文档');expect(parsed.markdown).toContain('return 42;');
    expect(await acquire(loginRedirect)).toMatchObject({ok:false,url:loginRedirect,error_code:'auth_required'});
    expect(await acquire(pathRedirect)).toMatchObject({ok:false,url:pathRedirect,error_code:'unexpected_document'});
    expect(unexpectedRequests).toEqual([]);expect(observations).toHaveLength(6);
    expect(observations.every(item=>!item.cookie && !item.authorization)).toBe(true);
    await writeFile('test-results/aosp-language.json',JSON.stringify({browserLocale:'zh-CN',observations,localizedExtraction:{ok:parsed.ok,url:parsed.url,title:parsed.title},redirectsFollowed:unexpectedRequests},null,2));
  }finally{await context.close();}
});
