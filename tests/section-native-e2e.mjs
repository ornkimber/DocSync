// Real Windows Native Messaging section acceptance. Uses disposable browser
// profiles, copied build artifacts and only its own temporary Chromium host key.
// node tests/section-native-e2e.mjs --register-test-host [--live]
import assert from 'node:assert/strict';
import {spawn,spawnSync} from 'node:child_process';
import {createHash,randomBytes} from 'node:crypto';
import fs from 'node:fs/promises';
import path from 'node:path';
import {createRequire} from 'node:module';
import {fileURLToPath} from 'node:url';

const root=path.resolve(path.dirname(fileURLToPath(import.meta.url)),'..');
const require=createRequire(path.join(root,'extension','package.json'));
const {chromium}=require('playwright');
const args=new Set(process.argv.slice(2));
if(process.platform!=='win32'||!args.has('--register-test-host')) throw new Error('Windows and explicit --register-test-host are required.');
const live=args.has('--live');
const sessionOnly=args.has('--session-only');
const sectionControls=args.has('--section-controls');
const run=path.join(root,'.runtime','qa-section-'+(live?'live-':'fixture-')+Date.now());
const home=path.join(run,'home');
const extension=path.join(run,'extension');
const hostDirectory=path.join(run,'host');
const manifestFile=path.join(hostDirectory,'native-host.json');
const binaryRoot=process.env.DOCSYNC_BIN_DIR?path.resolve(process.env.DOCSYNC_BIN_DIR):path.join(root,'bin');
const registryKey='HKCU\\Software\\Chromium\\NativeMessagingHosts\\com.docsync.bridge';
const fixtureOrigin='https://docs.example.org';
const sectionURL=live?'https://source.android.com/':fixtureOrigin+'/manual/';
const fixtureURLs=[fixtureOrigin+'/manual/first',fixtureOrigin+'/manual/second'];
const results=[];const requests=[];const navigation=[];const exports=[];
const started=Date.now();
const sessionCanary=randomBytes(24).toString('hex');
const linkCanary=randomBytes(24).toString('hex');
const hiddenCanary=randomBytes(24).toString('hex');
const canaries=[sessionCanary,linkCanary,hiddenCanary];
let browser,daemon,dashboard,address,token,extensionId,registered=false,cleanupPromise;
let bundleHash='',productionManifest={},browserVersion='',daemonLog='';
const binaryHashes={};
let fixtureVersion=1;let denyFirst=false;let missingFirst=false;let phase='setup';
const sleep=milliseconds=>new Promise(resolve=>setTimeout(resolve,milliseconds));
const registry=(...argv)=>spawnSync('reg.exe',argv,{encoding:'utf8',windowsHide:true});
function pass(name,detail=''){results.push({name,detail,elapsed_ms:Date.now()-started});console.log('PASS '+name+(detail?': '+detail:''));}
class TerminalError extends Error {}
async function until(predicate,description,timeout=45000){
  const deadline=Date.now()+timeout;let last;
  while(Date.now()<deadline){
    try{const result=await predicate();if(result)return result;}catch(error){if(error instanceof TerminalError)throw error;last=error;}
    await sleep(250);
  }
  throw new Error('Timed out: '+description+(last?' ('+last.message+')':''));
}
async function status(){const response=await fetch('http://'+address+'/api/status',{headers:{Authorization:'Bearer '+token}});assert.equal(response.status,200);return response.json();}
async function action(name,fields={}){
  const csrf=createHash('sha256').update('docsync-csrf-v1:'+token).digest('hex');
  const response=await fetch('http://'+address+'/action',{method:'POST',redirect:'manual',headers:{Authorization:'Bearer '+token,'Content-Type':'application/x-www-form-urlencoded'},body:new URLSearchParams({action:name,csrf,...fields})});
  assert.equal(response.status,303,'Dashboard action '+name+' failed');
}
function safeURL(raw){
  try{const parsed=new URL(raw);if(!live)return {url:parsed.origin+parsed.pathname,has_query:!!parsed.search};return {origin:parsed.origin,is_root:parsed.origin===new URL(sectionURL).origin&&parsed.pathname==='/',has_query:!!parsed.search};}
  catch{return {invalid:true};}
}
function articleHTML(url){
  const first=url===fixtureURLs[0];const version=first?fixtureVersion:1;
  const paragraphs=Array.from({length:8},(_,index)=>'<p>Signed-in fixture technical component '+index+' preserves a stable integration contract, nested implementation details, and offline documentation context. These synthetic paragraphs contain no credentials or production information.</p>').join('');
  const body='<h1>Session '+(first?'first':'second')+' article</h1><p>Rendered session fixture version '+version+'.</p>'+paragraphs+'<h2 id="interfaces">Rendered interfaces</h2><table><tr><th>Component</th><th>Guarantee</th></tr><tr><td>Session renderer</td><td>Visible only after fixture session</td></tr></table><pre><code>const revision = '+version+';</code></pre><aside class="note">Note: preserve this rendered technical detail.</aside><p><a href="'+fixtureURLs[first?1:0]+'">Other section article</a></p><p><a href="/manual/download?token='+linkCanary+'">Personal attachment link</a></p><form><input type="hidden" name="csrf_token" value="'+hiddenCanary+'"></form>';
  return '<!doctype html><html><head><meta charset="utf-8"><title>Session article</title><link rel="canonical" href="'+url+'"></head><body><nav aria-label="Fixture documents"><a href="'+sectionURL+'">Section index</a></nav><main><article id="content"><h1>Loading fixture</h1></article></main><script>setTimeout(()=>{document.getElementById("content").innerHTML='+JSON.stringify(body)+';document.documentElement.dataset.fixtureReady="yes"},150)</script></body></html>';
}
function indexHTML(){
  return '<!doctype html><html><head><title>Signed-in fixture manual</title></head><body><h1>Signed-in fixture manual</h1><nav id="fixture-navigation" aria-label="Fixture documents"><h2>Manual contents</h2><ul><li><a href="'+fixtureURLs[0]+'">First article</a></li><li><a href="'+fixtureURLs[1]+'">Second article</a></li><li><a href="'+fixtureURLs[0]+'#interfaces">Duplicate anchor</a></li><li><a href="'+fixtureOrigin+'/manual-other/outside">Out of section</a></li><li><a href="https://unconfigured.example.net/manual/remote">Off-site</a></li><li><a href="'+fixtureOrigin+'/manual/archive.pdf">Attachment</a></li></ul></nav><aside><a href="'+fixtureOrigin+'/manual/unselected">Outside selected navigation region</a></aside><main><p>Select the document navigation region. This index is not an article to export.</p></main></body></html>';
}
async function routes(context){
  if(live)return;
  await context.addCookies([{name:'qa_fixture_session',value:sessionCanary,url:sectionURL,httpOnly:true,secure:true,sameSite:'Lax'}]);
  await context.route(/^https:\/\/(?:docs\.example\.org|unconfigured\.example\.net)\//,async route=>{
    const request=route.request();const url=request.url().split('#')[0];const headers=await request.allHeaders();
    const sessionPresent=(headers.cookie||'').includes('qa_fixture_session='+sessionCanary);
    if(!sessionPresent&&new URL(url).origin===fixtureOrigin){await route.fulfill({status:401,contentType:'text/html',body:'<h1>Sign in required</h1>'});return;}
    if(url===sectionURL){await route.fulfill({status:200,contentType:'text/html',body:indexHTML()});return;}
    if(fixtureURLs.includes(url)){
      const first=url===fixtureURLs[0];
      if(first&&missingFirst){await route.fulfill({status:404,contentType:'text/html',body:'<h1>Not found</h1>'});return;}
      await route.fulfill({status:denyFirst&&first?403:200,contentType:'text/html',body:denyFirst&&first?'<h1>Access denied</h1>':articleHTML(url)});return;
    }
    await route.abort('blockedbyclient');
  });
}
async function launch(){
  const context=await chromium.launchPersistentContext(path.join(run,'profile'),{channel:'chromium',headless:!args.has('--headed'),locale:'en-US',executablePath:process.env.DOCSYNC_CHROMIUM_EXECUTABLE||undefined,args:[`--disable-extensions-except=${extension}`,`--load-extension=${extension}`]});
  browserVersion=context.browser()?.version()||'unknown';
  context.on('request',async request=>{
    try{const parsed=new URL(request.url());if(parsed.protocol!=='https:')return;const headers=await request.allHeaders();requests.push({...safeURL(request.url()),phase,type:request.resourceType(),cookie_present:!!headers.cookie,authorization_present:!!headers.authorization});}catch{}
  });
  context.on('response',response=>{try{if(response.request().isNavigationRequest())navigation.push({kind:'response',...safeURL(response.url()),status:response.status()});}catch{}});
  context.on('requestfailed',request=>{try{if(request.isNavigationRequest())navigation.push({kind:'failed',...safeURL(request.url()),error:request.failure()?.errorText});}catch{}});
  await routes(context);
  const worker=context.serviceWorkers()[0]||await context.waitForEvent('serviceworker',{timeout:15000});
  extensionId=new URL(worker.url()).host;
  return context;
}
async function startDaemon(){
  daemon=spawn(path.join(hostDirectory,'docsync.exe'),['--home',home,'--config',path.join(run,'config.yaml'),'--headless'],{cwd:root,windowsHide:true,stdio:['ignore','pipe','pipe']});
  daemon.stdout.on('data',data=>{daemonLog+=data;});daemon.stderr.on('data',data=>{daemonLog+=data;});daemon.on('error',error=>{daemonLog+=error.message;});
  await until(async()=>{
    if(daemon.exitCode!==null)throw new TerminalError('Daemon exited '+daemon.exitCode);
    address=(await fs.readFile(path.join(home,'data','dashboard-address'),'utf8')).trim();token=(await fs.readFile(path.join(home,'data','dashboard-token'),'utf8')).trim();
    return (await status()).counts;
  },'daemon ready',20000);
}
async function openDashboard(){
  dashboard=await browser.newPage();await dashboard.goto('http://'+address+'/#token='+encodeURIComponent(token));await dashboard.waitForSelector('body[data-dashboard]');return dashboard;
}
async function dashboardAction(name,fields={}){
  await dashboard.goto('http://'+address+'/');
  if(name==='restart-section') await dashboard.getByText('Stopped sections',{exact:true}).click();
  let form=dashboard.locator('form').filter({has:dashboard.locator('[name="action"][value="'+name+'"]')});
  if(fields.section)form=form.filter({has:dashboard.locator('input[name="section"][value="'+fields.section+'"]')});
  assert.equal(await form.count(),1,'Expected one visible form for '+name);
  if(fields.origin)form=form.filter({has:dashboard.locator('input[name="origin"][value="'+fields.origin+'"]')});
  for(const [key,value] of Object.entries(fields))if(key!=='section'&&key!=='origin')await form.locator('[name="'+key+'"]').fill(value);
  const specific=form.locator('button[name="action"][value="'+name+'"]');
  await (await specific.count()?specific:form.locator('button').first()).click();
}
async function sectionState(id,predicate,description,timeout=45000){
  return until(async()=>{
    const state=await status();const section=state.sections?.find(value=>value.id===id);
    if(section?.state==='failed')throw new TerminalError('Section failed: '+section.error);
    if(state.source_blocked)throw new TerminalError('Source blocked: '+state.source_blocked);
    return section&&predicate(section,state)&&{section,state};
  },description,timeout);
}
async function verifyFiles(state){
  const files=[];
  for(const document of state.documents.filter(document=>document.revision>0)){
    const absolute=path.resolve(home,'library',document.filename);
    assert.ok(absolute.startsWith(path.resolve(home,'library')+path.sep));
    const markdown=await fs.readFile(absolute,'utf8');assert.ok(markdown.startsWith('---\n'));
    assert.ok(markdown.length>300);assert.ok(canaries.every(value=>!markdown.includes(value)),'Synthetic private canary leaked into export');
    if(!live){assert.ok(markdown.includes('Rendered interfaces'));assert.ok(markdown.includes('Visible only after fixture session'));assert.ok(markdown.includes('const revision ='));}
    const entry={document_id:document.id,revision:document.revision,relative_path:document.filename,bytes:Buffer.byteLength(markdown),sha256:createHash('sha256').update(markdown).digest('hex')};files.push(entry);
  }
  exports.push({phase,files});return files;
}
function verifyPrivateCanaries(){
  assert.ok(canaries.every(value=>!daemonLog.includes(value)),'Synthetic private canary leaked into daemon log');
  const scanned=spawnSync('python',[path.join(root,'tests','privacy-scan.py')],{input:JSON.stringify({home,canaries}),encoding:'utf8',windowsHide:true});
  assert.equal(scanned.status,0,'Privacy scan failed: '+scanned.stdout+' '+scanned.stderr);
  const report=JSON.parse(scanned.stdout);assert.deepEqual(report.hits,[],'Synthetic canary found in stored logical fields');return report;
}
async function cleanup(){
  if(cleanupPromise)return cleanupPromise;
  cleanupPromise=(async()=>{
    if(address&&token){try{await action('pause');await action('cancel');await fs.writeFile(path.join(run,'status.json'),JSON.stringify(await status(),null,2));}catch{}}
    await browser?.close().catch(()=>{});
    if(daemon&&daemon.exitCode===null){daemon.kill();await Promise.race([new Promise(resolve=>daemon.once('exit',resolve)),sleep(5000)]);if(daemon.exitCode===null)daemon.kill('SIGKILL');}
    if(registered){const current=registry('query',registryKey,'/ve');if(current.status===0&&current.stdout.includes(manifestFile)){const deleted=registry('delete',registryKey,'/f');if(deleted.status!==0){process.exitCode=1;results.push({name:'CLEANUP FAILURE',detail:'Could not remove owned registration'});}else registered=false;}else{process.exitCode=1;results.push({name:'CLEANUP FAILURE',detail:'Registration changed; refused to alter another owner'});}}
    await fs.mkdir(run,{recursive:true});
    await Promise.all([fs.writeFile(path.join(run,'results.json'),JSON.stringify({live,section_url:sectionURL,permission_mode:'exact-origin pregrant in disposable manifest; native permission prompt not automated',extension_version:productionManifest.version,background_sha256:bundleHash,binary_sha256:binaryHashes,browser:browserVersion,playwright:require('playwright/package.json').version,results,exports,elapsed_ms:Date.now()-started},null,2)),fs.writeFile(path.join(run,'requests.json'),JSON.stringify(requests,null,2)),fs.writeFile(path.join(run,'navigation.json'),JSON.stringify(navigation,null,2)),fs.writeFile(path.join(run,'daemon.log'),daemonLog)]);
    console.log('Artifacts: '+run);
  })();return cleanupPromise;
}
for(const signal of ['SIGINT','SIGTERM'])process.once(signal,()=>{process.exitCode=130;void cleanup().finally(()=>process.exit(130));});

try{
  assert.notEqual(registry('query',registryKey).status,0,'Refusing to overwrite existing native registration');
  await fs.mkdir(hostDirectory,{recursive:true});await fs.cp(path.join(root,'extension','.output','chrome-mv3'),extension,{recursive:true});
  productionManifest=JSON.parse(await fs.readFile(path.join(extension,'manifest.json'),'utf8'));
  bundleHash=createHash('sha256').update(await fs.readFile(path.join(extension,'background.js'))).digest('hex');
  await fs.writeFile(path.join(extension,'manifest.json'),JSON.stringify({...productionManifest,host_permissions:[new URL(sectionURL).origin+'/*']}));
  await fs.writeFile(path.join(run,'config.yaml'),'dashboard_address: 127.0.0.1:0\npace_seconds: 10\ncollections:\n  - id: docs\n    name: Documentation\n    interval: 24h\n    documents: []\n');
  // Obtain the actual unpacked ID before registering a native origin. No job
  // or source exists during this first launch.
  browser=await launch();await browser.close();browser=undefined;
  for(const filename of ['docsync.exe','docsync-host.exe']){await fs.copyFile(path.join(binaryRoot,filename),path.join(hostDirectory,filename));binaryHashes[filename]=createHash('sha256').update(await fs.readFile(path.join(hostDirectory,filename))).digest('hex');}
  await fs.writeFile(path.join(hostDirectory,'docsync-host.json'),JSON.stringify({home,allowed_origin:'chrome-extension://'+extensionId+'/'}));
  await fs.writeFile(manifestFile,JSON.stringify({name:'com.docsync.bridge',description:'DocSync isolated section acceptance host',path:path.join(hostDirectory,'docsync-host.exe'),type:'stdio',allowed_origins:['chrome-extension://'+extensionId+'/']}));
  const registration=registry('add',registryKey,'/ve','/t','REG_SZ','/d',manifestFile);assert.equal(registration.status,0,registration.stderr);registered=true;
  await startDaemon();await action('pause');browser=await launch();await openDashboard();
  await until(async()=>{const state=await status();return state.browser_connected;},'real native connection',15000);
  pass('real Chromium extension connects through Native Messaging to independent Go daemon');
  await runScenario();
}catch(error){
  process.exitCode=1;results.push({name:'FAIL',detail:error.stack});console.error(error.stack);
  if(live&&phase!=='setup'){
    const contacted=requests.some(request=>request.origin==='https://source.android.com'&&request.is_root&&request.type==='document');
    const evidence=navigation.filter(entry=>entry.origin==='https://source.android.com'&&entry.is_root);
    results.push({name:contacted?'OBSERVED live root navigation request':'FAIL live root never requested',detail:JSON.stringify(evidence)});
    console.error(JSON.stringify({live_root_navigation_requested:contacted,navigation:evidence}));
  }
}finally{await cleanup();}

async function runScenario(){
  const popup=await browser.newPage();
  await popup.goto('chrome-extension://'+extensionId+'/popup.html');
  await popup.locator('#enable-sections').click();
  await until(async()=>{const state=await status();return state.browsers?.length===1;},'section-enabled browser is advertised to the daemon',15000);
  await popup.getByRole('button',{name:'Reconnect',exact:true}).click();
  await popup.locator('#status').filter({hasText:'Connected; waiting for configured public work'}).or(
    popup.locator('#status').filter({hasText:'Connected; allow a configured source'}),
  ).waitFor({timeout:15000});
  await popup.close();
  pass('rendered section mode enabled and bridge reconnected through actual extension popup');
  phase='preview';
  await dashboardAction('preview-section',{label:live?'Public Android QA':'Synthetic signed-in QA',url:sectionURL});
  const initial=await until(async()=>{const state=await status();return state.sections?.find(section=>section.root===sectionURL);},'dashboard creates bound section preview',10000);
  assert.ok(initial.browser_id&&initial.browser_id.length>=16);
  await action('resume');
  const preview=await sectionState(initial.id,section=>section.state==='ready','root navigation preview without manual picker',live?45000:60000);
  assert.equal(preview.state.counts.indexed,0,'Preview must not export article content');
  assert.ok(preview.section.candidate_urls.length>0);
  if(live){
    assert.ok(requests.some(request=>request.origin==='https://source.android.com'&&request.is_root&&request.type==='document'),'Live preview did not contact the supplied public root');
  }else{
    assert.deepEqual([...preview.section.candidate_urls].sort(),[...fixtureURLs].sort(),'Preview escaped its single navigation region or included an unsupported link');
    assert.ok(!requests.some(request=>fixtureURLs.includes(request.url)),'Preview requested an article before approval');
    assert.ok(requests.some(request=>request.url===sectionURL&&request.type==='document'&&request.cookie_present),'Preview did not use the isolated Chrome session');
  }
  await dashboard.goto('http://'+address+'/');await dashboard.screenshot({path:path.join(run,'preview.png'),fullPage:true});
  pass('actual dashboard preview discovers only the bounded navigation without fetching articles',String(preview.section.candidate_urls.length)+' candidates');
  phase='acquisition';await dashboardAction('approve-section',{section:initial.id});
  if(live){
    const first=await until(async()=>{
      const state=await status();
      const saved=state.documents.filter(document=>document.revision>0);
      if(saved.length){await action('pause');await action('cancel');return state;}
      if(state.source_blocked||state.documents.some(document=>document.status==='failed'))throw new TerminalError('Live article failed: '+JSON.stringify(state.documents.filter(document=>document.error).map(document=>({error:document.error}))));
      return false;
    },'one live public article export',45000);
    assert.equal(first.documents.filter(document=>document.revision>0).length,1,'Live check exceeded its single-article limit');
    const saved=await verifyFiles(first);assert.equal(saved.length,1);
    pass('one public Android article produced actual local Markdown; remaining work paused and cancelled',String(saved[0].bytes)+' bytes');
    return;
  }
  let current=await sectionState(initial.id,(section,state)=>section.completed===2&&state.documents.every(document=>document.status==='current'),'two rendered session articles exported',60000);
  let files=await verifyFiles(current.state);assert.equal(files.length,2);
  assert.ok(current.state.documents.every(document=>document.revision===1));
  assert.ok(requests.filter(request=>fixtureURLs.includes(request.url)).every(request=>request.type==='document'&&request.cookie_present&&!request.authorization_present),'Rendered articles were not acquired using the isolated Chrome session');
  assert.ok(requests.every(request=>[sectionURL,...fixtureURLs].includes(request.url)),'Acquisition followed a linked target outside the approved navigation candidates');
  let privacy=verifyPrivateCanaries();
  pass('real Native Messaging persists two JavaScript-rendered session articles and exports Markdown',files.map(file=>file.relative_path).join(', '));
  pass('session, signed-link and hidden-input canaries absent from SQLite, exports and logs',String(privacy.logical_cells_checked)+' logical values checked');
  if(sectionControls){
    await verifySectionControls(initial.id,current.state);
    return;
  }
  let first=current.state.documents.find(document=>document.url===fixtureURLs[0]);
  let validExport=await fs.readFile(path.join(home,'library',first.filename),'utf8');
  let source=current.state.sources.find(value=>value.scope===initial.id);
  if(!sessionOnly){
    const initialTimes=new Map(current.state.documents.map(document=>[document.id,document.last_success]));
    const previousDiscovery=current.section.last_discovery;
    phase='repeat';await dashboardAction('refresh-section',{section:initial.id});
    current=await sectionState(initial.id,(section,state)=>section.completed===2&&section.last_discovery!==previousDiscovery&&state.documents.every(document=>document.status==='current'&&document.last_success!==initialTimes.get(document.id)),'repeat rendered refresh',60000);
    assert.ok(current.state.documents.every(document=>document.revision===1));
    files=await verifyFiles(current.state);assert.equal(files.length,2);
    pass('repeat section refresh retains two revision-one documents');
    const beforeChange=new Map(current.state.documents.map(document=>[document.id,document.last_success]));
    const previousChangeDiscovery=current.section.last_discovery;
    fixtureVersion=2;phase='changed';await dashboardAction('refresh-section',{section:initial.id});
    current=await sectionState(initial.id,(section,state)=>section.completed===2&&section.last_discovery!==previousChangeDiscovery&&state.documents.every(document=>document.status==='current'&&document.last_success!==beforeChange.get(document.id)),'changed rendered refresh',60000);
    first=current.state.documents.find(document=>document.url===fixtureURLs[0]);
    const second=current.state.documents.find(document=>document.url===fixtureURLs[1]);
    assert.equal(first.revision,2);assert.equal(second.revision,1);
    validExport=await fs.readFile(path.join(home,'library',first.filename),'utf8');
    assert.ok(validExport.includes('const revision = 2;'));
    await verifyFiles(current.state);
    pass('changed rendered content creates only the appropriate new revision');
    denyFirst=true;phase='denied';await dashboardAction('refresh-section',{section:initial.id});
    const denied=await until(async()=>{const state=await status();const document=state.documents.find(value=>value.url===fixtureURLs[0]);return document?.status==='failed'&&{state,document};},'HTTP403 stops signed-in section acquisition',60000);
    assert.equal(denied.document.revision,2);
    assert.ok(denied.state.source_blocked||denied.state.sources?.some(source=>source.blocked_reason));
    assert.equal(await fs.readFile(path.join(home,'library',first.filename),'utf8'),validExport,'Access denial replaced a valid export');
    privacy=verifyPrivateCanaries();
    pass('access denial preserves revision two and its complete export');
    source = denied.state.sources.find(value => value.scope === initial.id);
  }
  assert.ok(source?.id, 'Section source has a scoped resume control');
  denyFirst = false;
  phase = 'expired-session';
  await browser.clearCookies({name:'qa_fixture_session'});
  if(sessionOnly) await dashboardAction('refresh-section',{section:initial.id});
  else await dashboardAction('resume-source',{origin:source.id});
  await until(async () => {
    const state = await status();
    return state.sources.find(value => value.id === source.id)?.blocked_reason.includes('auth_required');
  }, 'expired browser session blocks the section', 60000);
  assert.equal(await fs.readFile(path.join(home,'library',first.filename),'utf8'), validExport);
  phase = 'restored-session';
  await browser.addCookies([{name:'qa_fixture_session',value:sessionCanary,url:sectionURL,httpOnly:true,secure:true,sameSite:'Lax'}]);
  await dashboardAction('resume-source',{origin:source.id});
  const recovered = await sectionState(initial.id,(section,state)=>section.completed===2&&state.documents.every(document=>document.status==='current'),'section resumed after signing in',60000);
  assert.equal(recovered.state.documents.find(value=>value.url===fixtureURLs[0]).revision,first.revision);
  assert.equal(await fs.readFile(path.join(home,'library',first.filename),'utf8'), validExport);
  privacy=verifyPrivateCanaries();
  pass('session expiry preserves the export and scoped Resume recovers after sign-in');
  pass('final logical database and managed-file privacy scan passes',String(privacy.logical_cells_checked)+' values / '+privacy.files_checked+' files');
  await dashboard.goto('http://'+address+'/');await dashboard.screenshot({path:path.join(run,'final.png'),fullPage:true});
}

async function verifySectionControls(id,initialState){
  missingFirst=true;
  phase='page-error';
  await dashboardAction('refresh-section',{section:id});
  const failed=await sectionState(id,section=>section.failed===1 && section.pending===0 && section.running===0,'one page fails and the other finishes',60000);
  assert.equal(failed.section.error,'');
  assert.equal(failed.section.failures[0].url,fixtureURLs[0]);
  const unaffected=failed.state.documents.find(document=>document.url===fixtureURLs[1]);
  missingFirst=false;
  phase='retry-failed';
  await dashboardAction('retry-section-pages',{section:id});
  const recovered=await sectionState(id,section=>section.completed===2,'only the failed page is retried',45000);
  assert.equal(recovered.state.documents.find(document=>document.id===unaffected.id).last_success,unaffected.last_success);
  assert.ok(recovered.state.documents.every(document=>document.revision===1));
  pass('dashboard retry queues only the failed page and preserves saved revisions');

  await dashboardAction('stop-section',{section:id});
  await sectionState(id,section=>section.state==='stopped','section stopped',10000);
  await dashboard.locator('#stopped-section-list summary').waitFor();
  assert.equal(await dashboard.getByRole('button',{name:'Restart section'}).isVisible(),false);
  phase='restart';
  await dashboardAction('restart-section',{section:id});
  const restarted=await sectionState(id,(section,state)=>section.state==='active'&&section.completed===2&&state.sections.length===1,'restarted section refreshes its existing collection',60000);
  assert.deepEqual(restarted.state.documents.map(d=>[d.id,d.revision,d.filename]),initialState.documents.map(d=>[d.id,d.revision,d.filename]));
  await verifyFiles(restarted.state);
  pass('dashboard restarts the saved section with the original documents, revisions and exports');
}
