// Actual isolated browser form regression. No extension, registry or live site.
// Requires the packaged desktop build and extension/node_modules/playwright.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import fs from 'node:fs/promises';
import path from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const require = createRequire(path.join(root, 'extension', 'package.json'));
const { chromium } = require('playwright');
const run = path.join(root, '.runtime', `qa-dashboard-${Date.now()}`);
const home = path.join(run, 'home');
const events = [];
const delay = ms => new Promise(resolve => setTimeout(resolve, ms));
let browser, daemon, page, address, token, daemonLog = '', passed = false;
async function eventually(fn, name, timeout = 15000) {
  const end = Date.now() + timeout;
  while (Date.now() < end) { try { const r = await fn(); if (r) return r; } catch {} await delay(100); }
  throw new Error(`Timed out: ${name}`);
}
async function status() {
  const response = await fetch(`http://${address}/api/status`, {headers:{Authorization:`Bearer ${token}`}});
  assert.equal(response.status, 200);
  return response.json();
}
try {
  await fs.mkdir(run, {recursive:true});
  const config = path.join(run, 'config.yaml');
  await fs.writeFile(config, 'dashboard_address: 127.0.0.1:0\npace_seconds: 10\ncollections:\n  - id: aosp\n    interval: 24h\n    documents:\n      - https://source.android.com/docs/core/architecture\n');
  daemon = spawn(path.join(root,'bin','DocSync Desktop.exe'), ['--home',home,'--config',config,'--headless'], {cwd:root,windowsHide:true,stdio:['ignore','pipe','pipe']});
  daemon.stdout.on('data',data=>{daemonLog+=data;}); daemon.stderr.on('data',data=>{daemonLog+=data;});
  await eventually(async()=>{
    address=(await fs.readFile(path.join(home,'data','dashboard-address'),'utf8')).trim();
    token=(await fs.readFile(path.join(home,'data','dashboard-token'),'utf8')).trim();
    return (await status()).paused === false;
  },'daemon ready');
  browser = await chromium.launchPersistentContext(path.join(run,'isolated-profile'), {channel:'chromium',headless:true,executablePath:process.env.DOCSYNC_CHROMIUM_EXECUTABLE || undefined});
  page = await browser.newPage();
  page.on('console',message=>events.push({kind:'console',level:message.type(),text:message.text().slice(0,500)}));
  page.on('pageerror',error=>events.push({kind:'pageerror',message:error.message.slice(0,500)}));
  page.on('request',async request=>{
    const target=new URL(request.url());
    if (!['/login','/action'].includes(target.pathname)) return;
    const headers=await request.allHeaders();
    // Never record cookies, bearer/session tokens, CSRF values or login bodies.
    events.push({kind:'request',path:target.pathname,method:request.method(),action:target.pathname==='/action'?new URLSearchParams(request.postData()||'').get('action'):null,
      headers:Object.fromEntries(['origin','referer','sec-fetch-site','sec-fetch-mode','content-type'].map(name=>[name,headers[name]??null]))});
  });
  page.on('response',async response=>{
    const target=new URL(response.url());
    if (!['/login','/action'].includes(target.pathname)) return;
    const headers=await response.allHeaders();
    events.push({kind:'response',path:target.pathname,status:response.status(),location:headers.location??null});
  });
  await page.goto(`http://${address}/#token=${encodeURIComponent(token)}`);
  await page.waitForSelector('body[data-dashboard]');
  assert.equal(new URL(page.url()).hash,'');
  const origin = 'http://' + address;
  assert.equal((await fetch(origin + '/setup')).status, 401);
  await page.getByRole('link', {name: 'Set up Chrome'}).click();
  assert.equal(await page.getByRole('heading', {name:'Set up Chrome'}).isVisible(), true);
  assert.equal(await page.getByRole('button', {name:'Connect extension'}).isVisible(), true);
  assert.equal(await page.getByRole('heading', {name:'Load DocSync in your Chrome'}).isVisible(), true);
  const bundle = path.join(root, 'bin', 'DocSync Extension');
  assert.equal(await page.locator('#folder').inputValue(), bundle);
  const manifest = JSON.parse(await fs.readFile(path.join(bundle, 'manifest.json'), 'utf8'));
  assert.equal(manifest.manifest_version, 3);
  await browser.grantPermissions(['clipboard-read', 'clipboard-write'], {origin});
  await page.getByRole('button', {name: 'Copy folder'}).click();
  await page.getByText('Folder copied.', {exact: true}).waitFor();
  assert.equal(await page.evaluate(() => navigator.clipboard.readText()), bundle);
  await page.screenshot({path:path.join(run,'chrome-setup.png'),fullPage:true});
  const denied = await page.evaluate(async () => (await fetch('/setup', {
    method: 'POST', body: new URLSearchParams({csrf:'invalid'})
  })).status);
  assert.equal(denied, 403);
  console.log('PASS authenticated Chrome setup page, bundled folder clipboard and request protection');
  await page.getByRole('link', {name:'Return to the dashboard'}).click();
  await page.getByRole('heading', {name:'Add a documentation section'}).waitFor();
  assert.equal(await page.getByRole('button', {name:'Preview section'}).isDisabled(), true);
  assert.equal(await page.getByText('Enable rendered section capture', {exact:true}).isVisible(), true);
  await page.getByText('Add one public page', {exact:true}).click();
  const article = 'https://docs.example.org/wiki?title=Getting_Started';
  await page.getByLabel('Public document URL').fill(article);
  await page.getByRole('button', {name:'Add document'}).click();
  const addedRow = page.getByRole('row').filter({has:page.getByRole('link', {name:article, exact:true})});
  await addedRow.waitFor();
  assert.equal((await status()).documents.some(d=>d.url===article),true);
  await addedRow.getByRole('button', {name:'Stop syncing'}).click();
  await addedRow.waitFor({state:'detached'});
  assert.equal((await status()).documents.some(d=>d.url===article),false);
  console.log('PASS add and stop a public wiki document through the dashboard');
  await page.screenshot({path:path.join(run,'before-pause.png'),fullPage:true});
  await page.getByRole('button',{name:'Pause',exact:true}).click();
  await page.screenshot({path:path.join(run,'after-pause.png'),fullPage:true});
  await eventually(async()=> (await status()).paused,'Pause HTML form changes daemon state',3000);
  console.log('PASS actual Pause HTML form');
  await page.getByRole('button',{name:'Resume',exact:true}).click();
  await eventually(async()=> !(await status()).paused,'Resume HTML form changes daemon state',3000);
  console.log('PASS actual Resume HTML form');
  const draft = 'https://docs.example.org/manual/';
  await page.getByLabel('Documentation home URL').fill(draft);
  const refresh = page.waitForResponse(response=>response.url()===origin+'/'&&response.request().resourceType()==='fetch');
  await refresh;
  assert.equal(await page.getByLabel('Documentation home URL').inputValue(),draft);
  await page.setViewportSize({width:390,height:844});
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth),true);
  assert.ok((await page.getByLabel('Documentation home URL').boundingBox())?.height < 60);
  await page.screenshot({path:path.join(run,'dashboard-mobile.png'),fullPage:true});
  await page.setViewportSize({width:1280,height:800});
  console.log('PASS status polling preserves an unfinished section URL and mobile layout fits');
  const pauseForm = page.locator('form').filter({has:page.getByRole('button',{name:'Pause',exact:true})});
  await pauseForm.locator('input[name="csrf"]').evaluate(input=>{input.value='invalid-csrf';});
  await page.getByRole('button',{name:'Pause',exact:true}).click();
  await eventually(()=>events.some(event=>event.kind==='response'&&event.path==='/action'&&event.status===403),'invalid CSRF response');
  assert.equal((await status()).paused,false);
  console.log('PASS invalid CSRF on real HTML form rejected');
  passed=true;
} catch(error) {
  process.exitCode=1; console.error(error.stack);
  if(page) await page.screenshot({path:path.join(run,'failure.png'),fullPage:true}).catch(()=>{});
} finally {
  if(address&&token) await status().then(state=>fs.writeFile(path.join(run,'status.json'),JSON.stringify(state,null,2))).catch(()=>{});
  console.log(JSON.stringify(events.filter(event=>event.kind==='request'||event.kind==='response')));
  await fs.writeFile(path.join(run,'events.json'),JSON.stringify({passed,browser:browser?.browser()?.version(),playwright:require('playwright/package.json').version,events},null,2));
  await browser?.close().catch(()=>{});
  if(daemon&&daemon.exitCode===null){daemon.kill();await Promise.race([once(daemon,'exit'),delay(5000)]);}
  await fs.writeFile(path.join(run,'daemon.log'),daemonLog);
  console.log(`Artifacts: ${run}`);
}
