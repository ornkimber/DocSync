import {test,expect} from '@playwright/test';
import {readFile} from 'node:fs/promises';
import {launchExtension,extractInExtension,fixtureURL} from './helpers';

test('actual MV3 extension preserves technical article structures and readiness',async()=>{
  const {context,worker,id}=await launchExtension();
  try {
    expect(await worker.evaluate(()=>chrome.runtime.getManifest().host_permissions)).toEqual(['https://source.android.com/*']);
    const html=await readFile('tests/fixtures/article.html','utf8');
    await context.route('https://source.android.com/**',route=>route.request().resourceType()==='document' ? route.fulfill({status:200,contentType:'text/html',body:html}) : route.abort());
    const popup=await context.newPage();await popup.goto(`chrome-extension://${id}/popup.html`);
    const version=await worker.evaluate(()=>chrome.runtime.getManifest().version);
    await expect(popup.locator('h1')).toHaveText('DocSync '+version);
    await expect(popup.getByRole('button',{name:'Reconnect'})).toBeVisible();
    await popup.getByRole('button',{name:'Enable rendered section capture'}).click();
    await expect(popup.locator('#section-feedback')).toContainText('Section capture is on');
    await expect(popup.getByRole('button',{name:'Disable rendered section capture'})).toHaveAttribute('aria-pressed','true');
    await popup.reload();
    await expect(popup.getByRole('button',{name:'Disable rendered section capture'})).toBeEnabled();
    await popup.getByRole('button',{name:'Disable rendered section capture'}).click();
    await expect(popup.locator('#section-feedback')).toContainText('Section capture is off');
    const result=await extractInExtension(context,worker,fixtureURL);
    expect(result.ok,JSON.stringify({error_code:result.error_code,error:result.error,diagnostics:result.diagnostics})).toBe(true);
    expect(result.title).toBe('DocSync architecture fixture');
    expect(result.markdown).toContain('## Architecture layers');
    expect(result.markdown).toContain('Nested interface requirement');
    expect(result.markdown).toContain('Initialize the platform');
    expect(result.markdown).toContain('Native messaging');
    expect(result.markdown).toContain('return 42;');
    expect(result.markdown).toContain('```');
    expect(result.markdown).toContain('important technical annotation');
    expect(result.markdown).toContain('Never replace an existing document');
    expect(result.markdown).toContain('Dynamic rendering completed');
    expect(result.markdown).toContain('https://source.android.com/docs/security#overview');
    expect(result.markdown).toContain('Android architecture diagram');
    expect(result.diagnostics?.some(d=>d.startsWith('remote_assets:'))).toBe(true);
    expect(result.markdown).not.toContain('Navigation outside the article');
    await popup.screenshot({path:'test-results/extension-status.png'});
  } finally {await context.close();}
});

test('error pages, source mismatch and missing article never report success',async()=>{
  const {context,worker}=await launchExtension();let html='';
  try {
    await context.route('https://source.android.com/**',route=>route.fulfill({status:200,contentType:'text/html',body:html}));
    for(const [title,code] of [['Access denied','access_denied'],['Sign in','auth_required'],['Too many requests','rate_limited'],['404 Not Found','unexpected_document']]){
      html=`<html><head><title>${title}</title></head><body><h1>${title}</h1></body></html>`;
      expect((await extractInExtension(context,worker,fixtureURL)).error_code).toBe(code);
    }
    const fixture=await readFile('tests/fixtures/article.html','utf8');
    html=fixture.replace('rel="canonical" href="https://source.android.com/docs/core/architecture"','rel="canonical" href="https://source.android.com/docs/security"');
    expect((await extractInExtension(context,worker,fixtureURL)).error_code).toBe('unexpected_document');
    html='<html><head><title>Documentation</title></head><body><h1>Documentation</h1><main>Loading documentation</main></body></html>';
    expect((await extractInExtension(context,worker,fixtureURL)).ok).toBe(false);
  } finally {await context.close();}
});
