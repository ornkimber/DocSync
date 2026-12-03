import assert from 'node:assert/strict';
import {spawn} from 'node:child_process';
import {createHash} from 'node:crypto';
import fs from 'node:fs/promises';
import path from 'node:path';
import {createRequire} from 'node:module';
import {setTimeout as delay} from 'node:timers/promises';
import {fileURLToPath} from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const require = createRequire(path.join(root, 'extension', 'package.json'));
const {chromium} = require('playwright');
const {expect} = require('@playwright/test');
const runtime = path.join(root, '.runtime');
await fs.mkdir(runtime, {recursive: true});
const run = await fs.mkdtemp(path.join(runtime, 'dashboard-ui-'));
const home = path.join(run, 'home');
const config = path.join(run, 'config.yaml');
await fs.writeFile(config, 'dashboard_address: 127.0.0.1:0\ncollections:\n  - id: docs\n    name: Fixture documentation\n  - id: retained\n    name: Retained collection\n');
const bin = process.env.DOCSYNC_BIN_DIR || path.join(root, 'bin');
const daemon = spawn(path.join(bin, process.platform === 'win32' ? 'docsync.exe' : 'docsync'),
  ['-headless', '-home', home, '-config', config], {windowsHide: true});
let daemonError = '';
let launchError;
daemon.on('error', error => { launchError = error; });
daemon.stderr.on('data', chunk => { daemonError += chunk; });
let browser;

async function readRuntimeFile(name) {
  const file = path.join(home, 'data', name);
  for (let attempt = 0; attempt < 100; attempt++) {
    if (launchError || daemon.exitCode !== null) throw launchError || new Error(daemonError);
    try { return (await fs.readFile(file, 'utf8')).trim(); } catch (error) {
      if (error.code !== 'ENOENT') throw error;
    }
    await delay(100);
  }
  throw new Error('Daemon did not create ' + name);
}

try {
  const base = 'http://' + await readRuntimeFile('dashboard-address');
  const token = await readRuntimeFile('dashboard-token');
  const csrf = createHash('sha256').update('docsync-csrf-v1:' + token).digest('hex');
  const action = async (action, fields = {}) => {
    const response = await fetch(base + '/action', {
      method: 'POST', redirect: 'manual',
      headers: {'Authorization': 'Bearer ' + token, 'Content-Type': 'application/x-www-form-urlencoded'},
      body: new URLSearchParams({action, csrf, ...fields}),
    });
    assert.equal(response.status, 303);
    assert.ok(!new URL(response.headers.get('location'), base).searchParams.get('notice').includes('failed'));
  };
  for (let index = 1; index <= 42; index++) {
    await action('add-document', {collection: 'docs', url: 'https://docs.example.org/guide/page-' + String(index).padStart(2, '0')});
  }
  await action('cancel');
  await action('sync', {collection: 'docs'});

  browser = await chromium.launch({headless: true, ...(process.env.DOCSYNC_CHROMIUM_EXECUTABLE ? {executablePath: process.env.DOCSYNC_CHROMIUM_EXECUTABLE} : {})});
  const page = await browser.newPage({viewport: {width: 1360, height: 900}});
  await page.goto(base + '/#token=' + encodeURIComponent(token));
  const nav = page.getByRole('navigation', {name: 'Dashboard', exact: true});
  await nav.getByRole('link', {name: 'Library'}).click();
  await page.locator('form.filters select[name="collection"]').selectOption('docs');
  await page.locator('form.filters select[name="status"]').selectOption('pending');
  await page.getByRole('button', {name: 'Apply filters'}).click();
  await page.getByRole('link', {name: 'Next', exact: true}).click();
  await expect(page.getByText('Page 2 of 3')).toBeVisible();
  await expect(page.locator('#library-status tbody tr')).toHaveCount(20);
  await expect(page.locator('form.filters select[name="status"]')).toHaveValue('pending');
  const poll = await page.waitForResponse(response => response.request().resourceType() === 'fetch' && response.url().includes('page=2'), {timeout: 20000});
  assert.ok(poll.url().includes('status=pending'));
  await expect(page.getByText('Page 2 of 3')).toBeVisible();
  await page.screenshot({path: path.join(run, 'library.png')});

  await nav.getByRole('link', {name: 'Activity'}).click();
  await expect(page.getByText('Page 1 of 3')).toBeVisible();
  const manualRun = page.getByRole('row').filter({has: page.getByRole('cell', {name: 'Manual', exact: true})});
  await manualRun.getByRole('link', {name: 'Fixture documentation'}).click();
  await expect(page.getByText('0 of 42 jobs finished')).toBeVisible();
  await page.getByRole('link', {name: 'Next', exact: true}).click();
  await expect(page.getByText('Page 2 of 3')).toBeVisible();
  await page.screenshot({path: path.join(run, 'run.png')});
  await page.getByRole('link', {name: 'Back to runs'}).click();
  await expect(page.getByText('Page 1 of 3')).toBeVisible();

  await nav.getByRole('link', {name: 'Control panel'}).click();
  await page.getByRole('button', {name: 'Pause scheduler'}).click();
  await expect(page.getByRole('button', {name: 'Resume scheduler'})).toBeVisible();
  await page.getByRole('button', {name: 'Resume scheduler'}).click();
  await expect(page.getByRole('button', {name: 'Pause scheduler'})).toBeVisible();
  await page.screenshot({path: path.join(run, 'controls.png')});

  await page.setViewportSize({width: 390, height: 844});
  await nav.getByRole('link', {name: 'Library'}).click();
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), 390, 'mobile document overflows its viewport');
  await page.screenshot({path: path.join(run, 'mobile.png')});

  await page.setViewportSize({width: 1360, height: 900});
  await nav.getByRole('link', {name: 'Collections'}).click();
  const collection = page.getByRole('row').filter({hasText: 'Fixture documentation'});
  await expect(collection.getByRole('link', {name: 'Sync history'})).toBeVisible();
  await page.screenshot({path: path.join(run, 'collections.png')});
  await collection.getByRole('link', {name: 'Delete history…'}).click();
  await expect(page.getByRole('heading', {name: 'Delete sync history for Fixture documentation'})).toBeVisible();
  await page.screenshot({path: path.join(run, 'delete-history.png')});
  await page.getByRole('button', {name: 'Delete completed sync history'}).click();
  await expect(page.getByRole('heading', {name: 'Delete sync history for Fixture documentation'})).toBeVisible();
  await page.getByRole('checkbox').check();
  await page.getByRole('button', {name: 'Delete completed sync history'}).click();
  await expect(page.getByRole('status')).toHaveText('Deleted 42 completed sync runs and their job logs.');
  await collection.getByRole('link', {name: 'Sync history'}).click();
  await expect(page.locator('#activity-results tbody tr')).toHaveCount(1);
  await expect(page.getByRole('cell', {name: '0 / 42'})).toBeVisible();
  await nav.getByRole('link', {name: 'Collections'}).click();
  await collection.getByRole('link', {name: 'Delete collection…'}).click();
  const confirmCollection = page.getByLabel('Type Fixture documentation to confirm.');
  await expect(confirmCollection).toBeVisible();
  await page.screenshot({path: path.join(run, 'delete-collection.png')});
  await confirmCollection.fill('Retained collection');
  const deleteCollection = page.getByRole('button', {name: 'Permanently delete collection'});
  await deleteCollection.click();
  await expect(page.getByRole('status')).toContainText('enter the exact collection name');
  await confirmCollection.fill('Fixture documentation');
  await deleteCollection.click();
  await expect(page.getByRole('status')).toHaveText('Collection deleted.');
  await expect(collection).toHaveCount(0);
  await expect(page.getByRole('row', {name: /Retained collection/})).toBeVisible();
  const status = await fetch(base + '/api/status', {headers: {Authorization: 'Bearer ' + token}}).then(response => response.json());
  assert.equal(status.counts.total, 0);
  assert.equal(status.jobs.length, 0);
  assert.equal(status.runs.length, 0);
  console.log('PASS dashboard, history deletion, name-confirmed collection deletion, and preservation of the other collection');
  console.log('Artifacts: ' + run);
} finally {
  await browser?.close();
  daemon.kill();
}
