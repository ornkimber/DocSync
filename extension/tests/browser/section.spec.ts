import {test,expect} from '@playwright/test';
import {build} from 'esbuild';
import path from 'node:path';
import {writeFile} from 'node:fs/promises';
import {launchExtension} from './helpers';
import type {ExtractionResult} from '../../src/protocol';

test('authorized rendered sections discover selected navigation and confine document requests',async()=>{
  const bundle=await build({entryPoints:[path.resolve('src/section-client.ts')],bundle:true,format:'iife',globalName:'DocSyncSection',platform:'browser',write:false,target:'chrome128'});
  const {context,worker,id}=await launchExtension({rendered:false,testOrigins:['https://docs.example.org/*','https://source.android.com/*'],testWorkerScripts:['section-harness.js'],testFiles:{'section-harness.js':bundle.outputFiles[0]!.text}});
  try{
    const root='https://docs.example.org/manual/index.html';const base='https://docs.example.org/manual/';
    const secret='synthetic-session-'+Math.random().toString(36).slice(2);
    await context.addCookies([{name:'fixture-session',value:secret,url:root,httpOnly:true,secure:true,sameSite:'Lax'}]);
    let ambiguous=false;let tree=false;let redirect:string|undefined;let forcedStatus=200;
    const requests:{url:string;signedIn:boolean}[]=[];
    const text='The rendered interface defines stable behavior, initialization requirements, compatibility contracts and useful technical outcomes. '.repeat(5);
    await context.route('https://**/*',async route=>{
      const request=route.request();const url=request.url();const headers=await request.allHeaders();requests.push({url,signedIn:(headers.cookie || '').includes(secret)});
      if(url==='https://source.android.com/'){await route.fulfill({status:200,contentType:'text/html',body:'<nav><a href="/docs/overview?hl=en">Overview</a></nav>'});return;}
      if(!url.startsWith(base)){await route.abort();return;}
      if(url===base+'connection-reset'){await route.abort('connectionreset');return;}
      if(url===base+'redirect' && redirect){await route.fulfill({status:302,headers:{location:redirect},body:''});return;}
      if(!(headers.cookie || '').includes(secret)){await route.fulfill({status:401,contentType:'text/html',body:'<h1>Sign in</h1>'});return;}
      if(forcedStatus!==200){await route.fulfill({status:forcedStatus,contentType:'text/html',body:'<h1>Access unavailable</h1>'});return;}
      if(url===base+'attachment'){await route.fulfill({status:200,headers:{'content-type':'application/octet-stream','content-disposition':'attachment; filename="fixture.bin"'},body:'must-not-download'});return;}
      const nav='<a href="one">One</a><a href="two">Two</a><a href="reference.pdf">PDF</a><a href="logout">Logout</a><a href="download" download>Download</a><a href="/outside">Outside</a>'+
        (tree?'<ul><li>More<ul hidden><li><a href="two/nested">Nested article</a></li><li><a href="/outside">Outside</a></li></ul></li></ul>':'');
      const html=url===root?`<html><head><title>Fixture manual</title></head><body><h1>Fixture manual</h1><nav id="fixture-navigation" style="padding:24px"></nav><aside><a href="unselected">Unselected</a></aside>${ambiguous?'<nav id="second"><a href="three">Three</a><a href="four">Four</a></nav>':''}<script>setTimeout(()=>{document.querySelector('#fixture-navigation').innerHTML=${JSON.stringify(nav)}},1500)</script></body></html>`:`<html><head><title>Rendered fixture article</title><link rel="canonical" href="${url}"></head><body><article><h1>Rendered fixture article</h1><p>${text}</p><p id="dynamic">Waiting for rendering.</p><a href="download?token=${secret}">Signed reference</a><form><input type="hidden" value="${secret}"><textarea>${secret}</textarea></form><pre><code>return 42;</code></pre></article><script>setTimeout(()=>{document.querySelector('#dynamic').textContent='Dynamic publisher rendering completed successfully.';${url===base+'spa'?"history.pushState(null,'','./two');":''}},1500)</script></body></html>`;
      await route.fulfill({status:200,contentType:'text/html; charset=utf-8',body:html});
    });
    const capture=async(url:string,discover=false,captureRoot=root):Promise<ExtractionResult>=>await worker.evaluate(async args=>{
      const harness=globalThis as unknown as {DocSyncSection:{acquireSection:(job:{id:string;lease_token:string;url:string;timeout_ms:number;section:{root:string;discover:boolean}},signal:AbortSignal)=>Promise<ExtractionResult>}};
      return await harness.DocSyncSection.acquireSection({id:'fixture',lease_token:'fixture',url:args.url,timeout_ms:15000,section:{root:args.root,discover:args.discover}},AbortSignal.timeout(15000));
    },{url,root:captureRoot,discover});
    const android=await capture('https://source.android.com/',true,'https://source.android.com/');
    expect(android,JSON.stringify({error:android.error,diagnostics:android.diagnostics,requests:requests.map(request=>request.url)})).toMatchObject({ok:true,discovered_urls:['https://source.android.com/docs/overview?hl=en']});
    const initial=await capture(root,true);expect(initial,JSON.stringify({error:initial.error,diagnostics:initial.diagnostics})).toMatchObject({ok:true,url:root,discovered_urls:[base+'one',base+'two']});expect(initial.markdown).toBeUndefined();
    tree=true;ambiguous=true;requests.length=0;
    const structured=await capture(root,true);
    expect(structured).toMatchObject({ok:true,discovered_urls:[base+'one',base+'two',base+'two/nested']});
    expect(structured.diagnostics).toContain('discovery:structured_navigation_region');
    expect(requests.map(request=>request.url)).toEqual([root]);
    tree=false;ambiguous=false;
    const article=await capture(base+'one');expect(article,JSON.stringify({error:article.error})).toMatchObject({ok:true,url:base+'one'});expect(article.markdown).toContain('Dynamic publisher rendering completed successfully.');expect(article.markdown).toContain('return 42;');expect(JSON.stringify(article)).not.toContain(secret);
    ambiguous=true;const unclear=await capture(root,true);expect(unclear).toMatchObject({ok:false,error_code:'incomplete'});expect(unclear.error).toContain('Several navigation regions');
    const rootPage=await context.newPage();await rootPage.goto(root);await expect(rootPage.locator('#fixture-navigation a')).toHaveCount(6);const popup=await context.newPage();await popup.goto(`chrome-extension://${id}/popup.html`);
    await popup.locator('#enable-sections').click();await popup.locator('#section-root').fill(root);await popup.locator('#choose-navigation').click();
    await expect(rootPage.locator('[data-docsync-picker]')).toBeVisible();await rootPage.locator('#fixture-navigation').click({position:{x:3,y:3}});await expect(rootPage.locator('[data-docsync-picker]')).toHaveCount(0);
    const picked=await capture(root,true);expect(picked).toMatchObject({ok:true,discovered_urls:[base+'one',base+'two']});
    await rootPage.close();await popup.close();
    const blocked=[['off-origin','https://elsewhere.example.org/manual/article'],['outside-root','https://docs.example.org/outside'],['credentials','https://user:password@docs.example.org/manual/one'],['secret-query',base+'one?token=do-not-send'],['logout',base+'logout'],['download',base+'reference.pdf'],['login',base+'login'],['external-login','https://accounts.google.com/ServiceLogin?continue=https%3A%2F%2Fdocs.example.org']];
    const outcomes:{name:string;ok:boolean;requests:number;code?:string}[]=[];
    for(const [name,target] of blocked){redirect=target;requests.length=0;const result=await capture(base+'redirect');expect(result.ok,JSON.stringify({name,error:result.error})).toBe(false);expect(requests.map(item=>item.url),name).toEqual([base+'redirect']);expect(result.error_code).not.toBe('timeout');if(name==='login' || name==='external-login') expect(result.error_code).toBe('auth_required');outcomes.push({name:name!,ok:result.ok,requests:requests.length,code:result.error_code});}
    redirect=undefined;
    expect(await capture(base+'connection-reset')).toMatchObject({
      ok:false,error_code:'navigation_failed',error:'Chrome could not load this page (net::ERR_CONNECTION_RESET).',
    });
    expect(await capture(base+'spa')).toMatchObject({ok:false,error_code:'unexpected_document'});
    expect((await capture(base+'attachment')).ok).toBe(false);
    for(const [status,code] of [[401,'auth_required'],[403,'access_denied'],[429,'rate_limited']] as const){forcedStatus=status;expect(await capture(root,true)).toMatchObject({ok:false,error_code:code});}
    expect(await worker.evaluate(()=>chrome.declarativeNetRequest.getSessionRules())).toEqual([]);
    await writeFile('test-results/section-policy.json',JSON.stringify({browser:context.browser()?.version(),automaticDiscovery:initial.discovered_urls,manualDiscovery:picked.discovered_urls,rendered:true,secretAbsent:!JSON.stringify(article).includes(secret),outcomes},null,2));
  }finally{await context.close();}
});
