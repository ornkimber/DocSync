// Diagnose production section rule registration in actual isolated Chromium.
// No native registration, website navigation, session cookies or live traffic.
import fs from 'node:fs/promises';
import path from 'node:path';
import {createRequire} from 'node:module';
import {fileURLToPath} from 'node:url';
const root=path.resolve(path.dirname(fileURLToPath(import.meta.url)),'..');
const require=createRequire(path.join(root,'extension','package.json'));
const {chromium}=require('playwright');
const {build}=require('esbuild');
const run=path.join(root,'.runtime','qa-section-dnr-'+Date.now());
const extension=path.join(run,'extension');
let browser;
try{
  await fs.mkdir(run,{recursive:true});await fs.cp(path.join(root,'extension','.output','chrome-mv3'),extension,{recursive:true});
  const manifest=JSON.parse(await fs.readFile(path.join(extension,'manifest.json'),'utf8'));
  manifest.host_permissions=['https://docs.example.org/*'];await fs.writeFile(path.join(extension,'manifest.json'),JSON.stringify(manifest));
  const compiled=await build({entryPoints:[path.join(root,'extension','src','section-policy.ts')],bundle:true,platform:'browser',format:'iife',globalName:'DocSyncSectionPolicy',write:false});
  browser=await chromium.launchPersistentContext(path.join(run,'profile'),{channel:'chromium',headless:true,executablePath:process.env.DOCSYNC_CHROMIUM_EXECUTABLE||undefined,args:[`--disable-extensions-except=${extension}`,`--load-extension=${extension}`]});
  const worker=browser.serviceWorkers()[0]||await browser.waitForEvent('serviceworker');
  await worker.evaluate(compiled.outputFiles[0].text+';globalThis.__docsyncQASectionPolicy=DocSyncSectionPolicy;');
  const report=await worker.evaluate(async()=>{
    const tab=await chrome.tabs.create({url:'about:blank',active:false});
    const rules=globalThis.__docsyncQASectionPolicy.sectionRules(tab.id,'https://docs.example.org/manual/','https://docs.example.org/manual/');
    const results=[];
    for(const rule of rules){
      try{await chrome.declarativeNetRequest.updateSessionRules({removeRuleIds:[rule.id],addRules:[rule]});results.push({id:rule.id,ok:true});}
      catch(error){results.push({id:rule.id,ok:false,error:String(error)});}
    }
    await chrome.declarativeNetRequest.updateSessionRules({removeRuleIds:rules.map(rule=>rule.id)});
    await chrome.tabs.remove(tab.id);
    return {results,rules};
  });
  await fs.writeFile(path.join(run,'report.json'),JSON.stringify(report,null,2));console.log(JSON.stringify(report.results));
  if(report.results.some(result=>!result.ok))process.exitCode=1;
}catch(error){console.error(error.stack);process.exitCode=1;}finally{await browser?.close().catch(()=>{});console.log('Artifacts: '+run);}
