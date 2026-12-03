// Actual executable/IPC smoke test. This does not claim browser Native Messaging.
// No registry or external network access. Requires bin/docsync*.exe.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import fs from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const run = path.join(root, '.runtime', `qa-bridge-${Date.now()}`);
const home = path.join(run, 'home');
const hostPath = path.join(run, 'docsync-host.exe');
const origin = `chrome-extension://${'a'.repeat(32)}/`;
const url = 'https://source.android.com/docs/core/architecture';
const delay = ms => new Promise(resolve => setTimeout(resolve, ms));
let daemon, host;
let daemonLog = '';

async function eventually(fn, label) {
  const end = Date.now() + 15000;
  while (Date.now() < end) { try { const value = await fn(); if (value) return value; } catch {} await delay(100); }
  throw new Error(`Timed out: ${label}`);
}
function frame(value) {
  const body = Buffer.from(JSON.stringify(value));
  const header = Buffer.alloc(4); header.writeUInt32LE(body.length);
  return Buffer.concat([header, body]);
}
function connect() {
  const process = spawn(hostPath, [origin], { cwd: run, windowsHide: true, stdio: ['pipe', 'pipe', 'pipe'] });
  let buffered = Buffer.alloc(0), pending;
  process.stdout.on('data', data => {
    buffered = Buffer.concat([buffered, data]);
    if (buffered.length >= 4) {
      const size = buffered.readUInt32LE();
      assert.ok(size > 0 && size <= 256 * 1024, 'Host emitted non-protocol stdout or oversized response');
      if (buffered.length >= 4 + size) {
        const reply = JSON.parse(buffered.subarray(4, 4 + size).toString('utf8'));
        buffered = buffered.subarray(4 + size);
        const resolve = pending; pending = undefined; resolve?.(reply);
      }
    }
  });
  return { process, request(value) { return new Promise((resolve, reject) => {
    assert.equal(pending, undefined);
    const timer = setTimeout(() => { pending = undefined; reject(new Error('Native response timeout')); }, 15000);
    pending = reply => { clearTimeout(timer); resolve(reply); };
    process.stdin.write(frame(value));
  }); } };
}

try {
  await fs.mkdir(run, { recursive: true });
  await fs.copyFile(path.join(root, 'bin', 'docsync-host.exe'), hostPath);
  await fs.writeFile(path.join(run, 'docsync-host.json'), JSON.stringify({home,allowed_origin:origin}));
  const config = path.join(run, 'config.yaml');
  await fs.writeFile(config, `dashboard_address: 127.0.0.1:0\npace_seconds: 10\ncollections:\n  - id: aosp\n    interval: 24h\n    documents:\n      - ${url}\n`);
  daemon = spawn(path.join(root, 'bin', 'docsync.exe'), ['--home',home,'--config',config,'--headless'], {cwd:root,windowsHide:true,stdio:['ignore','pipe','pipe']});
  daemon.stdout.on('data', data => { daemonLog += data; });
  daemon.stderr.on('data', data => { daemonLog += data; });
  const address = await eventually(async () => (await fs.readFile(path.join(home,'data','dashboard-address'),'utf8')).trim(), 'daemon startup');
  const token = (await fs.readFile(path.join(home,'data','dashboard-token'),'utf8')).trim();
  host = connect();
  const job = await eventually(async () => {
    const reply = await host.request({v:1,id:'poll',type:'poll',client_id:'qa-process'});
    if (reply.type === 'error') throw new Error(reply.error);
    return reply.type === 'job' && reply;
  }, 'initial durable job lease');
  const markdown = '# Architecture overview\n\n' + 'The Android platform documents stable component interfaces and testable technical contracts. '.repeat(30) + '\n';
  const result = {v:1,id:'result',type:'result',client_id:'qa-process',job_id:job.job.id,lease_token:job.job.lease_token,result:{ok:true,url,title:'Architecture overview',markdown,extracted_at:new Date().toISOString(),metrics:{text_chars:markdown.length,headings:1}}};
  assert.equal((await host.request(result)).type,'ack');
  assert.equal((await host.request(result)).type,'ack');
  const response = await fetch(`http://${address}/api/status`,{headers:{Authorization:`Bearer ${token}`}});
  assert.equal(response.status,200);
  const state = await response.json();
  assert.equal(state.counts.indexed,1); assert.equal(state.documents[0].revision,1);
  const exported = await fs.readFile(path.join(home,'library',state.documents[0].filename),'utf8');
  assert.ok(exported.includes('document_id:'));
  assert.equal((await host.request({v:99,id:'bad',type:'poll',client_id:'qa-process'})).type,'error');
  host.process.stdin.end();
  await once(host.process,'exit'); host = undefined;
  const unauthorized = spawn(hostPath,[`chrome-extension://${'b'.repeat(32)}/`],{cwd:run,windowsHide:true,stdio:['pipe','pipe','pipe']});
  const [unauthorizedCode] = await once(unauthorized,'exit'); assert.equal(unauthorizedCode,1);
  const oversized = spawn(hostPath,[origin],{cwd:run,windowsHide:true,stdio:['pipe','pipe','pipe']});
  const invalidHeader = Buffer.alloc(4); invalidHeader.writeUInt32LE(8 * 1024 * 1024 + 1); oversized.stdin.end(invalidHeader);
  const [oversizedCode] = await once(oversized,'exit'); assert.equal(oversizedCode,1);
  console.log('PASS real bridge executable -> named pipe -> Go -> SQLite -> Markdown; replay, invalid version, unauthorized origin, oversized frame');
} catch (error) {
  process.exitCode = 1; console.error(error.stack);
} finally {
  host?.process.kill();
  if (daemon && daemon.exitCode === null) { daemon.kill(); await Promise.race([once(daemon,'exit'),delay(5000)]); }
  await fs.writeFile(path.join(run,'daemon.log'),daemonLog).catch(()=>{});
  console.log(`Artifacts: ${run}`);
}
