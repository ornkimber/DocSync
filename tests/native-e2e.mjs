// Windows acceptance test: actual Chromium -> Native Messaging executable ->
// user-only named pipe -> Go daemon -> SQLite -> managed Markdown.
// Usage: node tests/native-e2e.mjs --register-test-host [--live] [--public] [--headed]
// Focused AOSP check: --live --live-url=https://source.android.com/docs/compatibility/overview --locale=zh-CN
// Deterministic locale regression: --locale-fixture --locale=zh-CN
// Focused safe redirect regression: --redirect-fixture
// The explicit switch permits a temporary HKCU Chromium native-host key. An
// existing key is never overwritten; finally removes only this test's key.
import assert from 'node:assert/strict';
import { spawn, spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { once } from 'node:events';
import fs from 'node:fs/promises';
import path from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const require = createRequire(path.join(root, 'extension', 'package.json'));
const { chromium } = require('playwright');
const args = new Set(process.argv.slice(2));
if (process.platform !== 'win32') throw new Error('Native registry acceptance test is Windows-only.');
if (!args.has('--register-test-host')) throw new Error('Pass --register-test-host to permit temporary current-user Chromium host registration.');
const live = args.has('--live');
const publicWorkflow = args.has('--public');
const localeFixture = args.has('--locale-fixture');
const redirectFixture = args.has('--redirect-fixture');
const valueArgument = name => [...args].find(value=>value.startsWith(name+'='))?.slice(name.length+1);
const locale = valueArgument('--locale') || (localeFixture?'zh-CN':'en-US');
if(!['en-US','zh-CN'].includes(locale)) throw new Error('Test locale must be en-US or zh-CN.');
const compatibilityURL = 'https://source.android.com/docs/compatibility/overview';
const liveTarget = valueArgument('--live-url');
if(liveTarget && (!live || liveTarget!==compatibilityURL)) throw new Error('--live-url is restricted to the explicitly requested public AOSP compatibility overview.');
if (live && publicWorkflow) throw new Error('--public uses deterministic fixtures only.');
if(localeFixture && (live || publicWorkflow)) throw new Error('--locale-fixture is a focused deterministic test only.');
if(redirectFixture && (live || publicWorkflow || localeFixture)) throw new Error('--redirect-fixture is a focused deterministic test only.');
const run = path.join(root, '.runtime', `qa-native-${live ? 'live' : 'fixture'}-${Date.now()}`);
const home = path.join(run, 'home');
let profile = path.join(run, 'isolated-profile');
const sourceExtension = path.join(root, 'extension', '.output', 'chrome-mv3');
// A unique unpacked path gives this byte-identical build a test-only ID, so
// unrelated Chromium profiles cannot connect through our temporary manifest.
const extension = path.join(run, 'extension');
const hostName = 'com.docsync.bridge';
const registryKey = `HKCU\\Software\\Chromium\\NativeMessagingHosts\\${hostName}`;
const hostDirectory = path.join(run, 'host');
const manifestFile = path.join(hostDirectory, 'native-host.json');
const configFile = path.join(run, 'config.yaml');
const architectureURL = 'https://source.android.com/docs/core/architecture';
const url = localeFixture||redirectFixture?compatibilityURL:architectureURL;
const redirectedURL = 'https://source.android.com/docs/compatibility/final/';
const publicURL = 'https://docs.example.org/guide/start';
const publicOrigin = 'https://docs.example.org';
const downloadURL = 'https://source.android.com/docs/setup/download';
const liveURLs = [architectureURL, compatibilityURL, 'https://source.android.com/docs/security/overview', downloadURL];
const configuredURLs = live ? (liveTarget?[liveTarget]:liveURLs) : [url];
const focusedLocaleCheck = localeFixture || !!liveTarget;
const results = [];
const dashboardEvents = [];
const sourceNavigation = [];
const sourceRequests = [];
let browser, daemon, registered = false, address, token, version = 1, extensionId;
let daemonOutput = '';
let cleanupPromise;
let browserVersion = '';
let productionManifest = '';
let extensionBundleHash = '';
let observedLocale;
let requestPhase = 'cold';
let redirectCase = 'allowed';
const started = Date.now();

function summarizeSourceURL(target) {
  if(!live) return {url:target.origin+target.pathname,has_query:!!target.search};
  const sameArticle=configuredURLs.some(value=>{const configured=new URL(value);return configured.origin===target.origin&&configured.pathname.replace(/\/$/,'')===target.pathname.replace(/\/$/,'');});
  const summary={origin:target.origin,same_article:sameArticle,has_query:!!target.search};
  // Only the explicitly configured public path is retained in live evidence.
  // A publisher redirect path/query can contain data that the test must not log.
  if(sameArticle)summary.url=target.origin+target.pathname;
  const selector=target.searchParams.get('hl');
  if([...target.searchParams.keys()].length===1&&/^[A-Za-z]{2,3}(?:-[A-Za-z0-9]{2,8}){0,3}$/.test(selector || ''))summary.hl=selector;
  return summary;
}

function step(name, detail = '') {
  results.push({ name, detail, elapsed_ms: Date.now() - started });
  console.log(`PASS ${name}${detail ? ': ' + detail : ''}`);
}
const delay = ms => new Promise(resolve => setTimeout(resolve, ms));
class TerminalSyncError extends Error {}
async function eventually(fn, description, timeout = 90000) {
  const until = Date.now() + timeout;
  let last;
  while (Date.now() < until) {
    try { const value = await fn(); if (value) return value; } catch (error) { if (error instanceof TerminalSyncError) throw error; last = error; }
    await delay(500);
  }
  throw new Error(`Timed out: ${description}${last ? ` (${last.message})` : ''}`);
}
function registry(...argv) { return spawnSync('reg.exe', argv, { encoding: 'utf8', windowsHide: true }); }
async function exists(filename) { try { await fs.access(filename); return true; } catch { return false; } }
function fixture(expectedURL = url) {
  if (version === -1) return '<!doctype html><html><head><title>Access denied</title></head><body><main><h1>Access denied</h1><p>This resource is unavailable.</p></main></body></html>';
  const paragraphs = Array.from({length: 8}, (_, i) => `<p>Android platform component ${i + 1} provides a stable interface for hardware integration, security isolation, and compatibility verification. This public technical documentation describes observable system behavior and implementation constraints.</p>`).join('');
  return `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Architecture overview</title><link rel="canonical" href="${expectedURL}"></head><body><header>Site navigation</header><main><article class="devsite-article"><h1 class="devsite-page-title">Architecture overview</h1><div class="devsite-article-body"><p>Revision fixture ${version}.</p>${paragraphs}<h2 id="interfaces">System interfaces</h2><h3>Compatibility contract</h3><ol><li>Configure the interface.</li><li>Verify its behavior.<ul><li>Preserve technical details.</li></ul></li></ol><table><thead><tr><th>Layer</th><th>Contract</th></tr></thead><tbody><tr><td>HAL</td><td>Stable interface</td></tr><tr><td>Kernel</td><td>Process isolation</td></tr></tbody></table><pre><code class="language-cpp">int main() {\n  return ${version};\n}</code></pre><aside class="note"><strong>Note:</strong> Keep the implementation compatible.</aside><p><a href="/docs/security/overview">Security overview</a> and <a href="https://www.android.com/">Android</a>.</p><figure><img src="https://source.android.com/static/docs/core/images/architecture.svg" alt="Architecture layer diagram"><figcaption>Platform layers</figcaption></figure><p>Static technical metadata is ready.</p></div></article></main><footer>Site footer</footer><script>fetch('https://unconfigured.example.net/fixture-script');document.body.append('SCRIPT_EXECUTED_MUST_NOT_APPEAR');</script></body></html>`;
}

async function launchBrowser(probe = false) {
  const context = await chromium.launchPersistentContext(profile, {
    channel: 'chromium', headless: !args.has('--headed'), locale,
    executablePath: process.env.DOCSYNC_CHROMIUM_EXECUTABLE || undefined,
    args: [`--disable-extensions-except=${extension}`, `--load-extension=${extension}`, `--lang=${locale}`],
  });
  browserVersion = context.browser()?.version() || 'unknown';
  context.on('request', async request => {
    try {
      const target = new URL(request.url());
      const phase = requestPhase;
      if(target.protocol==='https:'&&['source.android.com','docs.example.org','unconfigured.example.net','outside.example.org','127.0.0.1'].includes(target.hostname) && sourceRequests.length<100){
        const headers=await request.allHeaders();
        sourceRequests.push({...summarizeSourceURL(target),resource_type:request.resourceType(),phase,accept_language:headers['accept-language'] || '',cookie_present:!!headers.cookie,authorization_present:!!headers.authorization});
      }
      if (target.origin !== `http://${address}` || !['/login','/action'].includes(target.pathname)) return;
      const headers = await request.allHeaders();
      dashboardEvents.push({kind:'request',path:target.pathname,method:request.method(),action:target.pathname==='/action'?new URLSearchParams(request.postData()||'').get('action'):null,headers:Object.fromEntries(['origin','referer','sec-fetch-site','sec-fetch-mode','content-type'].map(name=>[name,headers[name]??null]))});
    } catch { /* Teardown can close a request before header inspection. */ }
  });
  context.on('response', async response => {
    try {
      const target = new URL(response.url());
      if (['source.android.com','docs.example.org'].includes(target.hostname) && ['document','fetch','xhr'].includes(response.request().resourceType()) && sourceNavigation.length < 100) {
        const entry={kind:'response',...summarizeSourceURL(target),status:response.status(),resource_type:response.request().resourceType(),from_service_worker:response.fromServiceWorker()};
        if(response.status()>=300&&response.status()<400){
          const location=(await response.allHeaders()).location;
          if(location){try{const destination=new URL(location,response.url());entry.redirect_to=live?summarizeSourceURL(destination):{origin:destination.origin,path:destination.pathname.slice(0,300),has_query:!!destination.search};if(live)delete entry.redirect_to.url;}catch{entry.redirect_to={invalid:true};}}
        }
        sourceNavigation.push(entry);
      }
      if (target.origin !== `http://${address}` || !['/login','/action'].includes(target.pathname)) return;
      dashboardEvents.push({kind:'response',path:target.pathname,status:response.status()});
    } catch { /* Teardown only. */ }
  });
  context.on('requestfailed', request => {
    try {
      const target = new URL(request.url());
      if (['source.android.com','docs.example.org'].includes(target.hostname) && ['document','fetch','xhr'].includes(request.resourceType()) && sourceNavigation.length < 100) sourceNavigation.push({kind:'failed',...summarizeSourceURL(target),resource_type:request.resourceType(),error:request.failure()?.errorText});
    } catch { /* No headers or bodies are recorded. */ }
  });
  if (!live && !probe) {
    await context.addCookies([{name:'qa_existing_session',value:'QA_ONLY_MUST_NOT_SEND',url}, {name:'qa_existing_session',value:'QA_ONLY_MUST_NOT_SEND',url:publicURL}]);
    await context.route(/^https:\/\/(?:source\.android\.com|docs\.example\.org|unconfigured\.example\.net|outside\.example\.org|127\.0\.0\.1)\//, async route => {
      const request = route.request();
      const headers = await request.allHeaders();
      if(redirectFixture){
        if(request.url()===compatibilityURL){
          const locations={allowed:'./final/',cross_origin:'https://outside.example.org/forbidden',private:'https://127.0.0.1/private',login:'/docs/account/login',secret:'/docs/compatibility/final/?token=fixture-only',loop:'/docs/compatibility/loop',hop_limit:'/docs/compatibility/hop-1'};
          await route.fulfill({status:302,headers:{Location:locations[redirectCase]}});
        }else if(request.url()===redirectedURL&&redirectCase==='allowed'){
          await route.fulfill({status:200,contentType:'text/html',body:fixture(redirectedURL).replace('Static technical metadata is ready.','Static technical metadata is ready. <a href="child">Relative child reference</a>')});
        }else if(request.url()==='https://source.android.com/docs/compatibility/loop'&&redirectCase==='loop') await route.fulfill({status:302,headers:{Location:compatibilityURL}});
        else if(redirectCase==='hop_limit'&&/^https:\/\/source\.android\.com\/docs\/compatibility\/hop-[1-3]$/.test(request.url())) await route.fulfill({status:302,headers:{Location:'./hop-'+(Number(request.url().slice(-1))+1)}});
        else await route.abort('blockedbyclient');
      }
      else if(localeFixture && request.url()===compatibilityURL && !/^en(?:[-,;]|$)/i.test(headers['accept-language'] || '')) await route.fulfill({status:302,headers:{Location:compatibilityURL+'?hl=zh-cn'}});
      else if(localeFixture && request.url()===compatibilityURL+'?hl=zh-cn') await route.fulfill({status:200,contentType:'text/html',body:fixture(compatibilityURL)});
      else if ([url, publicURL].includes(request.url().split('#')[0])) await route.fulfill({ status: version === -2 ? 429 : 200, contentType: 'text/html', body: fixture(request.url().split('#')[0]) });
      else await route.abort('blockedbyclient');
    });
  }
  const worker = context.serviceWorkers()[0] || await context.waitForEvent('serviceworker', { timeout: 30000 });
  extensionId = new URL(worker.url()).host;
  return context;
}

async function startDaemon() {
  daemonOutput = '';
  daemon = spawn(path.join(root, 'bin', 'docsync.exe'), ['--home', home, '--config', configFile, '--headless'], { cwd: root, windowsHide: true, stdio: ['ignore', 'pipe', 'pipe'] });
  daemon.stdout.on('data', data => { daemonOutput += data; });
  daemon.stderr.on('data', data => { daemonOutput += data; });
  daemon.on('error', error => { daemonOutput += error.message; });
  await eventually(async () => {
    if (daemon.exitCode !== null) throw new Error(`Daemon exited ${daemon.exitCode}: ${daemonOutput}`);
    address = (await fs.readFile(path.join(home, 'data', 'dashboard-address'), 'utf8')).trim();
    token = (await fs.readFile(path.join(home, 'data', 'dashboard-token'), 'utf8')).trim();
    const response = await fetch(`http://${address}/api/status`, { headers: { Authorization: `Bearer ${token}` } });
    return response.ok;
  }, 'daemon dashboard ready', 30000);
}
async function stopDaemon() {
  if (!daemon || daemon.exitCode !== null) return;
  const process = daemon;
  process.kill();
  await Promise.race([once(process, 'exit'), delay(5000)]);
  if (process.exitCode === null) process.kill('SIGKILL');
  await fs.writeFile(path.join(run, `daemon-${Date.now()}.log`), daemonOutput);
  daemon = undefined;
}
async function status() {
  const response = await fetch(`http://${address}/api/status`, { headers: { Authorization: `Bearer ${token}` } });
  assert.equal(response.status, 200);
  return response.json();
}
async function action(action, fields = {}) {
  const csrf = createHash('sha256').update('docsync-csrf-v1:' + token).digest('hex');
  const response = await fetch(`http://${address}/action`, { method: 'POST', redirect: 'manual', headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/x-www-form-urlencoded' }, body: new URLSearchParams({ action, csrf, ...fields }) });
  assert.equal(response.status, 303, `action ${action}`);
}
async function synced(previousJobs = 0) {
  return eventually(async () => {
    const s = await status();
    if (s.source_blocked) throw new TerminalSyncError(`Source blocked: ${s.source_blocked}`);
    if (s.counts.pending === 0 && s.counts.running === 0 && s.counts.failed > 0) {
      throw new TerminalSyncError(`Synchronization terminated: ${JSON.stringify(s.documents.filter(d => d.error).map(d => ({url:d.url,error:d.error,diagnostics:d.diagnostics})))}`);
    }
    return s.counts.current === s.counts.total && s.jobs.filter(j => j.state === 'succeeded').length > previousJobs ? s : false;
  }, 'all documents successfully synchronized', focusedLocaleCheck||redirectFixture?45000:90000);
}

async function verifyRedirectWorkflow(initial) {
  const doc=initial.documents[0];
  assert.equal(doc.url,compatibilityURL);
  assert.equal(doc.revision,1);
  assert.ok(doc.diagnostics.includes('redirect_hops:1'),'Successful diagnostics must expose the redirect count');
  const filename=path.join(home,'library',doc.filename);
  const original=await fs.readFile(filename,'utf8');
  assert.ok(original.includes(redirectedURL+'child'),'Relative links must use the actual final wire directory');
  assert.ok(original.includes('source_url: '+compatibilityURL),'Configured source identity must remain stable');
  const successful=()=>sourceRequests.filter(request=>request.phase===requestPhase);
  assert.deepEqual(successful().map(request=>request.url),[compatibilityURL,redirectedURL]);
  step('safe relative redirect uses final directory and retains configured identity');
  let completed=initial.jobs.filter(job=>job.state==='succeeded').length;
  requestPhase='redirect-repeat';await action('sync');
  let state=await synced(completed);
  assert.equal(state.documents[0].revision,1);
  assert.equal(state.documents[0].id,doc.id);
  assert.deepEqual(successful().map(request=>request.url),[compatibilityURL,redirectedURL]);
  step('repeat redirected acquisition creates no redundant revision');
  for(const blocked of ['cross_origin','private','login','secret','loop','hop_limit']){
    redirectCase=blocked;requestPhase='blocked-'+blocked;
    const earlierJobIDs=new Set(state.jobs.map(job=>job.id));
    await action('sync');
    state=await eventually(async()=>{const current=await status();return current.documents[0].status==='failed'&&current.jobs.some(job=>!earlierJobIDs.has(job.id)&&job.state==='failed')&&current;},'redirect target rejected: '+blocked,20000);
    assert.equal(state.documents[0].revision,1);
    assert.equal(await fs.readFile(filename,'utf8'),original,'Rejected redirect must preserve the last valid export');
    const expected=blocked==='loop'?[compatibilityURL,'https://source.android.com/docs/compatibility/loop']:blocked==='hop_limit'?[compatibilityURL,...[1,2,3].map(number=>'https://source.android.com/docs/compatibility/hop-'+number)]:[compatibilityURL];
    assert.deepEqual(successful().map(request=>request.url),expected,'Forbidden destination was requested: '+blocked);
    assert.ok(!state.documents[0].error.includes('fixture-only'),'Failure text must not retain raw redirect query secrets');
    step('redirect '+blocked+' rejected before forbidden follow',`${expected.length} fixture request(s); revision retained`);
    await action('resume');
  }
  redirectCase='allowed';requestPhase='redirect-recovery';
  completed=state.jobs.filter(job=>job.state==='succeeded').length;
  await action('sync');state=await synced(completed);
  assert.equal(state.documents[0].revision,1);
  assert.ok(sourceRequests.every(request=>!request.cookie_present&&!request.authorization_present));
  step('safe redirect recovery keeps revision and omits credentials at every hop');
}

async function verifyPublicWorkflow() {
  const page = await browser.newPage();
  let popup;
  try {
    await action('pause');
    await page.goto(`http://${address}/#token=${encodeURIComponent(token)}`);
    await page.waitForSelector('body[data-dashboard]');
    const form = page.locator('form').filter({has:page.locator('input[name="url"]')});
    await form.locator('select[name="collection"]').selectOption('reference');
    await form.locator('input[name="url"]').fill(publicURL);
    await form.getByRole('button',{name:'Add document',exact:true}).click();
    let s = await eventually(async () => {const state=await status();return state.documents.some(document=>document.url===publicURL)&&state;},'dashboard adds exact public URL');
    assert.equal(s.documents.find(document=>document.url===publicURL).collection,'reference');
    step('dashboard adds exact public URL to chosen collection');
    popup = await browser.newPage();
    await popup.goto(`chrome-extension://${extensionId}/popup.html`);
    const granted = () => popup.evaluate(origin => chrome.permissions.contains({origins:[origin+'/*']}),publicOrigin);
    assert.equal(await granted(),true,'Positive test profile grants only the two exact fixture origins');
    s=await status();
    assert.equal(s.documents.find(document=>document.url===publicURL).revision,0);
    assert.equal(s.jobs.filter(job=>job.url===publicURL).every(job=>job.attempts===0),true);
    assert.equal(sourceRequests.some(request=>request.url===publicURL),false);
    step('pregranted public origin is not acquired before exact URL is added and scheduling resumed');
    await popup.evaluate(() => chrome.runtime.sendMessage({type:'docsync:reconnect'}));
    await action('resume');
    s=await synced();
    let generic=s.documents.find(document=>document.url===publicURL);
    assert.equal(generic.revision,1);
    const markdown=await fs.readFile(path.join(home,'library',generic.filename),'utf8');
    assert.ok(markdown.includes(publicURL));
    assert.ok(!markdown.includes('https://source.android.com/license'),'Generic document must not claim AOSP licensing');
    assert.ok(markdown.includes('Stable interface')&&markdown.includes('int main()'));
    step('granted public snapshot persists with correct provenance');
    const completed=s.jobs.filter(job=>job.state==='succeeded').length;
    await action('sync',{collection:'reference'});
    s=await synced(completed);
    assert.equal(s.documents.find(document=>document.url===publicURL).revision,1);
    step('repeated public acquisition creates no redundant revision');
    await popup.close();popup=undefined;
    await page.close();
    await browser.close();browser=undefined;
    await stopDaemon();await startDaemon();
    s=await status();
    generic=s.documents.find(document=>document.url===publicURL);
    assert.equal(generic.collection,'reference');assert.equal(generic.revision,1);
    step('dashboard-added public document survives application restart');
  } finally {
    await popup?.close().catch(()=>{});
    await page.close().catch(()=>{});
  }
}

async function workerRecovery() {
  const page = await browser.newPage();
  const session = await browser.newCDPSession(page);
  let current, observedStopped = false;
  session.on('ServiceWorker.workerVersionUpdated', ({ versions }) => {
    for (const worker of versions) {
      if (worker.scriptURL?.startsWith(`chrome-extension://${extensionId}/`)) {
        current = worker;
        if (worker.runningStatus === 'stopped') observedStopped = true;
      }
    }
  });
  try {
    await session.send('ServiceWorker.enable');
    const worker = await eventually(() => current?.runningStatus === 'running' && current, 'extension service-worker DevTools version', 10000);
    observedStopped = false;
    await session.send('ServiceWorker.stopWorker', { versionId: worker.versionId });
    await eventually(() => observedStopped, 'extension worker stopped', 10000);
    const completed = (await status()).jobs.filter(j => j.state === 'succeeded').length;
    await action('sync');
    const recovered = await synced(completed);
    assert.equal(recovered.documents[0].revision, 2);
    step('forced MV3 worker termination and alarm reconnection');
  } finally {
    await session.detach();
    await page.close();
  }
}

async function cleanup() {
  if (cleanupPromise) return cleanupPromise;
  cleanupPromise = (async () => {
    await browser?.close().catch(() => {});
    await stopDaemon();
    if (registered) {
      const current = registry('query', registryKey, '/ve');
      if (current.status === 0 && current.stdout.includes(manifestFile)) {
        const removed = registry('delete', registryKey, '/f');
        if (removed.status !== 0) { process.exitCode = 1; results.push({name:'CLEANUP FAILURE',detail:`Remove test registry key ${registryKey}; reg.exe returned ${removed.status}`}); }
        else registered = false;
      } else { process.exitCode = 1; results.push({name:'CLEANUP FAILURE',detail:'Registry changed during test; refusing to remove unrelated value.'}); }
    }
    await fs.mkdir(run, {recursive:true});
    await fs.writeFile(path.join(run, 'dashboard-events.json'), JSON.stringify(dashboardEvents,null,2));
    await fs.writeFile(path.join(run, 'source-navigation.json'), JSON.stringify(sourceNavigation,null,2));
    await fs.writeFile(path.join(run, 'source-requests.json'), JSON.stringify(sourceRequests,null,2));
    await fs.writeFile(path.join(run, 'results.json'), JSON.stringify({ mode: live ? 'live' : redirectFixture ? 'redirect-fixture' : localeFixture ? 'locale-fixture' : publicWorkflow ? 'public-fixtures' : 'fixtures',configured_urls:configuredURLs,permission_test_mode:'authentic cold negative; exact-fixture pregrant positive; native Allow dialog not automated',locale,observed_locale:observedLocale,extension_version:productionManifest?JSON.parse(productionManifest).version:null,extension_background_sha256:extensionBundleHash,playwright:require('playwright/package.json').version, browser:browserVersion, executable_override:process.env.DOCSYNC_CHROMIUM_EXECUTABLE || null, results, elapsed_ms: Date.now() - started }, null, 2));
    console.log(`Artifacts: ${run}`);
  })();
  return cleanupPromise;
}
for (const [signal, code] of [['SIGINT', 130], ['SIGTERM', 143]]) {
  process.once(signal, () => {
    process.exitCode = code;
    results.push({name:'INTERRUPTED',detail:signal});
    void cleanup().finally(() => process.exit(code));
  });
}

try {
  assert.ok(await exists(path.join(sourceExtension, 'manifest.json')), 'Build extension first.');
  assert.ok(await exists(path.join(root, 'bin', 'docsync-host.exe')), 'Build Go binaries first.');
  const existing = registry('query', registryKey);
  if (existing.status === 0) throw new Error(`Refusing to replace existing ${registryKey}. Remove your installation explicitly or test on a different Windows account.`);
  await fs.mkdir(hostDirectory, { recursive: true });
  await fs.cp(sourceExtension, extension, {recursive:true});
  productionManifest=await fs.readFile(path.join(extension,'manifest.json'),'utf8');
  extensionBundleHash=createHash('sha256').update(await fs.readFile(path.join(extension,'background.js'))).digest('hex');
  await fs.copyFile(path.join(root, 'bin', 'docsync-host.exe'), path.join(hostDirectory, 'docsync-host.exe'));
  await fs.writeFile(configFile, `dashboard_address: 127.0.0.1:0\npace_seconds: 10\ncollections:\n  - id: aosp\n    name: Public AOSP QA\n    interval: 24h\n    documents:\n${configuredURLs.map(u => `      - ${u}`).join('\n')}\n${publicWorkflow?'  - id: reference\n    name: Public reference QA\n    interval: 24h\n    documents: []\n':''}`);
  browser = await launchBrowser(true);
  const nativePath = extension.replace(/^[a-z]:/,drive=>drive.toUpperCase());
  const pathHash = createHash('sha256').update(Buffer.from(nativePath,'utf16le')).digest().subarray(0,16);
  const derivedID = [...pathHash].map(byte=>String.fromCharCode(97+(byte>>4),97+(byte&15))).join('');
  assert.equal(extensionId,derivedID,'Desktop native registration must derive the actual unpacked extension identity');
  step('desktop path identity matches Chromium extension ID');
  await browser.close(); browser = undefined;
  const origin = `chrome-extension://${extensionId}/`;
  await fs.writeFile(path.join(hostDirectory, 'docsync-host.json'), JSON.stringify({ home, allowed_origin: origin }, null, 2));
  await fs.writeFile(manifestFile, JSON.stringify({ name: hostName, description: 'DocSync temporary acceptance-test host', path: path.join(hostDirectory, 'docsync-host.exe'), type: 'stdio', allowed_origins: [origin] }, null, 2));
  const added = registry('add', registryKey, '/ve', '/t', 'REG_SZ', '/d', manifestFile);
  assert.equal(added.status, 0, `Temporary native registration failed: ${added.stderr}`);
  registered = true;
  await startDaemon();
  const beforeBrowser = await status();
  assert.equal(beforeBrowser.counts.indexed, 0);
  assert.equal(beforeBrowser.browser_connected, false);
  // Install fixture routes before any acquisition can dispatch. Extension
  // startup can poll immediately, before launchPersistentContext returns.
  await action('pause');
  browser = await launchBrowser();
  const initialWorker = browser.serviceWorkers()[0];
  const handshake = await initialWorker.evaluate(host => new Promise(resolve => chrome.runtime.sendNativeMessage(host, {v:1,id:'qa-startup-heartbeat',type:'heartbeat',client_id:'qa-startup-diagnostic'}, response => resolve({response,error:chrome.runtime.lastError?.message}))), hostName);
  assert.equal(handshake.response?.type, 'ack', `Native startup heartbeat failed: ${JSON.stringify(handshake)}`);
  assert.equal(handshake.response?.id, 'qa-startup-heartbeat');
  step('actual browser-native startup heartbeat while paused');
  const coldPopup=await browser.newPage();
  await coldPopup.goto(`chrome-extension://${extensionId}/popup.html`);
  await coldPopup.locator('button[data-origin="https://source.android.com"]').waitFor();
  const coldPermissions=await coldPopup.evaluate(()=>chrome.permissions.getAll());
  observedLocale={popup:await coldPopup.evaluate(()=>navigator.language),worker:await initialWorker.evaluate(()=>navigator.language)};
  if(focusedLocaleCheck) assert.equal(observedLocale.popup.toLowerCase(),locale.toLowerCase(),'Isolated popup must use the selected browser locale');
  assert.deepEqual(coldPermissions.origins || [],[],'Shipped manifest must not grant any documentation site automatically');
  await action('resume');
  await delay(6500);
  const ungranted=await status();
  assert.equal(ungranted.counts.indexed,0);
  assert.ok(ungranted.jobs.every(job=>job.attempts===0),'Ungrantable source must not consume an acquisition attempt');
  assert.equal(sourceRequests.length,0,'Ungranted source made a network request');
  assert.equal(sourceNavigation.length,0,'Ungranted source received a public response');
  await coldPopup.screenshot({path:path.join(run,'ungranted-popup.png'),fullPage:true});
  step('cold production manifest shows permission control and leaves ungranted work pending');
  await action('pause');
  await browser.close();browser=undefined;
  // Native approval dialogs are a manual release check. The positive transport
  // test uses byte-identical built JS with only explicit fixture grants in a
  // fresh isolated profile; the production manifest above is tested unchanged.
  const fixtureOrigins=publicWorkflow?['https://source.android.com/*','https://docs.example.org/*']:['https://source.android.com/*'];
  await fs.writeFile(path.join(extension,'manifest.json'),JSON.stringify({...JSON.parse(productionManifest),host_permissions:fixtureOrigins}));
  profile=path.join(run,'granted-test-profile');
  browser=await launchBrowser();
  const positivePopup=await browser.newPage();
  await positivePopup.goto(`chrome-extension://${extensionId}/popup.html`);
  const positivePermissions=await positivePopup.evaluate(()=>chrome.permissions.getAll());
  assert.deepEqual([...(positivePermissions.origins || [])].sort(),[...fixtureOrigins].sort());
  await positivePopup.close();
  step('positive integration uses only exact test-manifest grants','Production JavaScript unchanged; native Allow dialog not automated');
  if(localeFixture){
    requestPhase='legacy-locale-control';
    const controlWorker=browser.serviceWorkers()[0];
    const redirected=await controlWorker.evaluate(async target=>{
      const response=await fetch(target,{credentials:'omit',redirect:'manual',cache:'no-store',referrerPolicy:'no-referrer',targetAddressSpace:'public',headers:{'Accept-Language':'zh-CN,zh;q=0.9'}});
      await response.body?.cancel();
      return {status:response.status,type:response.type};
    },compatibilityURL);
    assert.ok(redirected.status===302 || redirected.type==='opaqueredirect','Chinese-language fixture control must reproduce the legacy locale redirect');
    step('deterministic Chinese-language control reproduces the locale redirect');
  }
  requestPhase='acquisition';
  await action('resume');
  let s = await synced();
  step('real Native Messaging vertical slice', `${s.counts.indexed} documents persisted and exported`);
  assert.ok(browser.pages().every(page=>!page.url().includes('/snapshot.html')&&!page.url().startsWith('https://source.android.com/')&&!page.url().startsWith(publicOrigin+'/')),'Acquisition must not open a publisher or parser tab');
  step('public acquisition uses offscreen parsing without publisher navigation');
  for (const document of s.documents) {
    const markdown = await fs.readFile(path.join(home, 'library', document.filename), 'utf8');
    assert.ok(markdown.startsWith('---\n'));
    assert.ok(markdown.includes('license_url: https://source.android.com/license'));
    assert.ok(markdown.length > 1000);
    assert.equal(document.revision, 1);
    if (live && document.url === downloadURL) {
      assert.match(markdown,/^`{3,}/m,'Setup instructions must retain fenced technical commands');
      assert.match(markdown,/\brepo\s+(?:init|sync)\b/,'Setup instructions must retain Repo commands');
      assert.match(markdown,/\b(?:Note|Warning|Caution|Important)\s*:/i,'Setup instructions must retain an admonition marker');
      step('live setup instructions retain command fences and notes');
    }
    if (!live) {
      for (const marker of ['System interfaces', 'Stable interface', 'int main()', 'return 1;', 'Keep the implementation compatible', 'Architecture layer diagram', 'Static technical metadata']) {
        assert.ok(markdown.includes(marker), `Export missing fixture marker: ${marker}`);
      }
      assert.ok(document.diagnostics.some(d => d.includes('remote_assets')));
    }
  }
  step('export fidelity and provenance');
  if(focusedLocaleCheck){
    assert.equal(s.documents.length,1);
    assert.equal(s.documents[0].url,compatibilityURL);
    const requests=sourceRequests.filter(request=>request.phase==='acquisition');
    assert.ok(requests.length>0);
    assert.ok(requests[0].url===compatibilityURL&&!requests[0].has_query,'Initial request must use the configured bare URL');
    if(localeFixture)assert.ok(requests.some(request=>request.url===compatibilityURL&&request.has_query),'Publisher-selected locale must be followed without changing the stored URL');
    assert.ok(requests.every(request=>!request.cookie_present&&!request.authorization_present));
    step('publisher language negotiation preserves configured identity', 'browser locale '+locale);
  }
  const dashboard = await browser.newPage();
  dashboard.on('console', message => dashboardEvents.push({kind:'console',level:message.type(),message:message.text().slice(0,500)}));
  dashboard.on('pageerror', error => dashboardEvents.push({kind:'pageerror',message:error.message.slice(0,500)}));
  await dashboard.goto(`http://${address}/#token=${encodeURIComponent(token)}`);
  await dashboard.waitForSelector('body[data-dashboard]', { timeout: 15000 });
  await dashboard.screenshot({ path: path.join(run, 'dashboard.png'), fullPage: true });
  assert.equal(await dashboard.locator('form[action="/action"]').count() > 0, true);
  assert.equal(new URL(dashboard.url()).hash, '');
  step('dashboard browser login and screenshot');
  assert.equal((await fetch(`http://${address}/api/status`)).status, 401);
  assert.equal((await fetch(`http://${address}/api/status`, {headers:{Authorization:`Bearer ${token}`,Origin:'https://example.org'}})).status, 403);
  assert.equal((await fetch(`http://${address}/action`, {method:'POST',headers:{Authorization:`Bearer ${token}`},body:'action=pause'})).status, 403);
  step('dashboard unauthenticated and cross-origin requests rejected');
  const worker = browser.serviceWorkers()[0];
  const malformed = await worker.evaluate(host => new Promise(resolve => chrome.runtime.sendNativeMessage(host, {v:99,id:'qa-invalid',type:'poll',client_id:'qa-invalid'}, response => resolve({ response, error: chrome.runtime.lastError?.message }))), hostName);
  assert.equal(malformed.response?.type, 'error');
  step('actual native protocol version rejection');
  if(localeFixture){
    const original=s.documents[0];
    const completed=s.jobs.filter(job=>job.state==='succeeded').length;
    await action('sync');s=await synced(completed);
    assert.equal(s.documents[0].id,original.id);
    assert.equal(s.documents[0].url,compatibilityURL);
    assert.equal(s.documents[0].revision,1);
    step('locale fix retains identity and avoids a redundant revision');
  }
  if(redirectFixture) await verifyRedirectWorkflow(s);
  if (!live && !localeFixture && !redirectFixture) {
    let completed = s.jobs.filter(j => j.state === 'succeeded').length;
    await action('sync'); s = await synced(completed);
    assert.equal(s.documents[0].revision, 1);
    step('unchanged acquisition creates no redundant revision');
    completed = s.jobs.filter(j => j.state === 'succeeded').length;
    version = 2; await action('sync'); s = await synced(completed);
    assert.equal(s.documents[0].revision, 2);
    step('changed public snapshot creates revision two');
    // A status restriction remains a restriction even when its HTML resembles
    // a healthy article. DOM title heuristics alone cannot satisfy this case.
    version = -2; await action('sync');
    s = await eventually(async () => { const state = await status(); return /Rate limited/i.test(state.source_blocked) ? state : false; }, 'HTTP 429 source cooldown despite normal-looking article body');
    assert.equal(s.documents[0].revision, 2);
    step('HTTP 429 preserves content and defers source');
    await action('cancel');
    await action('resume');
    version = -1; await action('sync');
    s = await eventually(async () => { const state = await status(); return state.counts.failed === 1 ? state : false; }, 'invalid document failure');
    assert.equal(s.documents[0].revision, 2);
    assert.ok(s.documents[0].error);
    step('invalid/access-denied document preserves last good revision');
    version = 2; await action('resume');
    await dashboard.getByRole('button', {name:'Pause', exact:true}).click();
    await dashboard.screenshot({path:path.join(run,'after-pause.png'),fullPage:true});
    await eventually(async () => (await status()).paused, 'dashboard Pause form control');
    await action('sync');
    await delay(1500);
    assert.equal((await status()).counts.running, 0);
    assert.equal((await status()).paused, true);
    step('pause prevents new dispatch');
    await browser.close(); browser = undefined;
    await stopDaemon();
    await startDaemon();
    s = await status();
    assert.equal(s.paused, true);
    assert.equal(s.counts.pending, 1);
    assert.equal(s.browser_connected, false);
    step('pending jobs and pause survive application restart without browser');
    browser = await launchBrowser();
    await action('resume');
    s = await synced();
    assert.equal(s.documents[0].revision, 2);
    step('browser reconnect completes durable pending work');
    const filename = path.join(home, 'library', s.documents[0].filename);
    await fs.unlink(filename);
    await action('reconcile');
    assert.ok((await fs.readFile(filename, 'utf8')).includes('return 2;'), 'Regenerated export must contain revision two code');
    step('repository regeneration from authoritative SQLite');
    await workerRecovery();
    if(publicWorkflow) await verifyPublicWorkflow();
    assert.ok(sourceRequests.length>0);
    assert.ok(sourceRequests.every(request=>[url,publicURL].includes(request.url)),'Snapshot must not load image, script or unconfigured linked targets');
    assert.ok(sourceRequests.every(request=>!request.cookie_present&&!request.authorization_present),'Public acquisition sent browser cookies or authorization');
    step('anonymous snapshots omit credentials and never load publisher subresources');
  }
  await fs.writeFile(path.join(run, 'status.json'), JSON.stringify(await status(), null, 2));
} catch (error) {
  results.push({ name: 'FAIL', detail: error.stack });
  process.exitCode = 1;
  console.error(error.stack);
  if (address && token) {
    try {
      const failureState = await status();
      await fs.writeFile(path.join(run, 'status.json'), JSON.stringify(failureState, null, 2));
      console.error(JSON.stringify({counts:failureState.counts,source_blocked:failureState.source_blocked,failures:failureState.documents.filter(d=>d.error).map(d=>({url:d.url,error:d.error}))}));
    } catch { /* A failed daemon is already recorded by the primary error. */ }
  }
} finally {
  await cleanup();
}
