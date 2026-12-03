// Empirical Chrome redirect visibility probe. All HTTPS responses are routed
// fixtures; no native registry, personal profile or live source is accessed.
import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import path from 'node:path';
import {createRequire} from 'node:module';
import {fileURLToPath} from 'node:url';

const root=path.resolve(path.dirname(fileURLToPath(import.meta.url)),'..');
const require=createRequire(path.join(root,'extension','package.json'));
const {chromium}=require('playwright');
const run=path.join(root,'.runtime','qa-redirect-observer-'+Date.now());
const extension=path.join(run,'extension');
const start='https://source.android.com/docs/compatibility/overview';
const destination='https://source.android.com/docs/compatibility/final/';
const requests=[];
let browser;
let result;
try {
  await fs.mkdir(run,{recursive:true});
  await fs.cp(path.join(root,'extension','.output','chrome-mv3'),extension,{recursive:true});
  const manifestPath=path.join(extension,'manifest.json');
  const manifest=JSON.parse(await fs.readFile(manifestPath,'utf8'));
  manifest.permissions=[...new Set([...(manifest.permissions || []),'webRequest'])];
  manifest.host_permissions=['https://source.android.com/*'];
  await fs.writeFile(manifestPath,JSON.stringify(manifest));
  browser=await chromium.launchPersistentContext(path.join(run,'profile'),{channel:'chromium',headless:true,locale:'en-US',executablePath:process.env.DOCSYNC_CHROMIUM_EXECUTABLE || undefined,args:[`--disable-extensions-except=${extension}`,`--load-extension=${extension}`]});
  await browser.route('https://source.android.com/**',async route=>{
    const request=route.request();
    const headers=await request.allHeaders();
    requests.push({url:request.url(),cookie_present:!!headers.cookie,authorization_present:!!headers.authorization});
    if(request.url()===start) await route.fulfill({status:302,headers:{Location:'./final/'}});
    else await route.fulfill({status:500,body:'Unexpected automatic redirect follow'});
  });
  const worker=browser.serviceWorkers()[0] || await browser.waitForEvent('serviceworker');
  result=await worker.evaluate(async ({start,destination})=>{
    const events=[];
    const summarize=raw=>{
      try {const parsed=new URL(raw,start);return {origin:parsed.origin,path:parsed.pathname,has_query:!!parsed.search,matches_destination:parsed.href===destination};}
      catch{return {invalid:true};}
    };
    let observedHeaders;
    const headerEvent=new Promise(resolve=>{observedHeaders=resolve;});
    const before=details=>{
      if(details.url===start) events.push({event:'onBeforeRequest',request_id:details.requestId,method:details.method,type:details.type,tab_id:details.tabId,initiator_is_extension:details.initiator===chrome.runtime.getURL('').slice(0,-1)});
    };
    const headers=details=>{
      if(details.url!==start) return;
      const location=details.responseHeaders?.find(header=>header.name.toLowerCase()==='location')?.value;
      events.push({event:'onHeadersReceived',request_id:details.requestId,status:details.statusCode,method:details.method,type:details.type,tab_id:details.tabId,initiator_is_extension:details.initiator===chrome.runtime.getURL('').slice(0,-1),location:location?summarize(location):null});
      observedHeaders();
    };
    const redirected=details=>{
      if(details.url===start) events.push({event:'onBeforeRedirect',status:details.statusCode,destination:summarize(details.redirectUrl)});
    };
    chrome.webRequest.onBeforeRequest.addListener(before,{urls:['https://source.android.com/*']});
    chrome.webRequest.onHeadersReceived.addListener(headers,{urls:['https://source.android.com/*']},['responseHeaders']);
    chrome.webRequest.onBeforeRedirect.addListener(redirected,{urls:['https://source.android.com/*']});
    let timer;
    try {
      const response=await fetch(start,{credentials:'omit',redirect:'manual',cache:'no-store',referrerPolicy:'no-referrer',targetAddressSpace:'public',headers:{'Accept-Language':'en'}});
      await Promise.race([headerEvent,new Promise(resolve=>{timer=setTimeout(resolve,1000);})]);
      await response.body?.cancel();
      return {fetch:{status:response.status,type:response.type,location_exposed:response.headers.has('location')},events};
    } finally {
      clearTimeout(timer);
      chrome.webRequest.onBeforeRequest.removeListener(before);
      chrome.webRequest.onHeadersReceived.removeListener(headers);
      chrome.webRequest.onBeforeRedirect.removeListener(redirected);
    }
  },{start,destination});
  assert.ok(result.fetch.type==='opaqueredirect'||result.fetch.status===302);
  assert.equal(requests.length,1,'Manual fetch must not request the redirect target');
  assert.ok(result.events.some(event=>event.event==='onHeadersReceived'&&event.status===302&&event.location?.matches_destination),'Read-only response observer must expose the exact relative Location');
  const before=result.events.find(event=>event.event==='onBeforeRequest');
  const headers=result.events.find(event=>event.event==='onHeadersReceived');
  assert.equal(before.request_id,headers.request_id,'Response must correlate with the started request');
  for(const event of [before,headers]){
    assert.equal(event.initiator_is_extension,true);
    assert.equal(event.tab_id,-1);
    assert.equal(event.method,'GET');
    assert.equal(event.type,'xmlhttprequest');
  }
  console.log(JSON.stringify(result));
  console.log('PASS read-only redirect observation without automatic follow');
} catch(error) {
  process.exitCode=1;
  result={...result,error:error.stack};
  console.error(error.stack);
} finally {
  await browser?.close().catch(()=>{});
  await fs.writeFile(path.join(run,'evidence.json'),JSON.stringify({result,requests,permission_test_mode:'test copy with exact AOSP and read-only webRequest grants'},null,2));
  console.log(`Artifacts: ${run}`);
}
