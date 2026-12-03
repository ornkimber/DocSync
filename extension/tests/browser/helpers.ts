import {chromium,type BrowserContext,type Worker} from '@playwright/test';
import path from 'node:path';
import {mkdir,mkdtemp,cp,readFile,writeFile} from 'node:fs/promises';
import type {ExtractionResult} from '../../src/protocol';

export const fixtureURL='https://source.android.com/docs/core/architecture';
export async function launchExtension(options:{rendered?:boolean;testOrigins?:string[];testConnectSources?:string[];locale?:string;testFiles?:Record<string,string>;testWorkerScripts?:string[]}={rendered:true}):Promise<{context:BrowserContext;worker:Worker;id:string}>{
  await mkdir('test-results',{recursive:true});
  const run=await mkdtemp(path.resolve('test-results/extraction-'));
  const profile=path.join(run,'profile');
  const extension=path.join(run,'extension');
  // A fresh extension path yields a distinct unpacked ID, so extraction-only
  // tests cannot connect to an already installed user's native-host origin.
  await cp(path.resolve('.output/chrome-mv3'),extension,{recursive:true});
  for(const [filename,content] of Object.entries(options.testFiles || {})){
    if(!/^[a-z0-9-]+\.(?:html|js)$/.test(filename)) throw new Error('Test harness filename must remain inside the copied extension');
    await writeFile(path.join(extension,filename),content);
  }
  if(options.rendered || options.testOrigins?.length || options.testWorkerScripts?.length){
    // Retained rendered-fidelity tests are a separately scoped test-only
    // harness. Production has neither scripting nor mandatory host grants.
    const manifestPath=path.join(extension,'manifest.json');
    const manifest=JSON.parse(await readFile(manifestPath,'utf8'));
    if(options.rendered || options.testOrigins?.length) manifest.host_permissions=options.testOrigins || ['https://source.android.com/*'];
    if(options.rendered) manifest.permissions=[...new Set([...(manifest.permissions || []),'scripting'])];
    if(options.testConnectSources?.length) manifest.content_security_policy.extension_pages=manifest.content_security_policy.extension_pages.replace('connect-src https:;',`connect-src https: ${options.testConnectSources.join(' ')};`);
    if(options.testWorkerScripts?.length){
      if(options.testWorkerScripts.some(filename=>!options.testFiles?.[filename] || !/^[a-z0-9-]+\.js$/.test(filename))) throw new Error('Worker test scripts must be packaged test files');
      await writeFile(path.join(extension,'test-worker.js'),`importScripts(${[...options.testWorkerScripts,manifest.background.service_worker].map(filename=>JSON.stringify(filename)).join(',')});`);
      manifest.background.service_worker='test-worker.js';
    }
    await writeFile(manifestPath,JSON.stringify(manifest));
  }
  const context=await chromium.launchPersistentContext(profile,{channel:'chromium',executablePath:process.env.DOCSYNC_CHROMIUM_EXECUTABLE || undefined,locale:options.locale || 'en-US',headless:true,args:[`--disable-extensions-except=${extension}`,`--load-extension=${extension}`]});
  const worker=context.serviceWorkers()[0] || await context.waitForEvent('serviceworker');
  return {context,worker,id:new URL(worker.url()).hostname};
}
export async function extractInExtension(context:BrowserContext,worker:Worker,url:string):Promise<ExtractionResult>{
  // Attach Playwright before navigating. Starting a URL in tabs.create can
  // race context routing and accidentally reach the live publisher in a
  // fixture test. Native end-to-end tests cover production tab navigation.
  const pageReady=context.waitForEvent('page');
  const [tabID,page]=await Promise.all([
    worker.evaluate(async()=>{
      const tab=await chrome.tabs.create({url:'about:blank',active:false});
      if(tab.id===undefined) throw new Error('No tab');
      return tab.id;
    }),
    pageReady,
  ]);
  try {
    await page.goto(url,{waitUntil:'load',timeout:45000});
    const current=page.url().split('#')[0]?.replace(/\/+$/,'');
    const expected=url.split('#')[0]?.replace(/\/+$/,'');
    if(current!==expected) throw new Error(`Document navigation changed the configured URL: ${current} (expected ${expected})`);
    return await worker.evaluate(async({tabID,target})=>{
      await chrome.scripting.executeScript({target:{tabId:tabID},files:['extractor.js']});
      return await chrome.tabs.sendMessage(tabID,{type:'docsync:extract',url:target});
    },{tabID,target:url});
  } finally {await page.close().catch(()=>{});}
}
