import {describe,it,expect} from 'vitest';
import {readFileSync} from 'node:fs';
import {extractSnapshot} from './snapshot';
const url='https://docs.example.org/guide/';
function genericFixture(){return readFileSync('tests/fixtures/article.html','utf8').replace('https://source.android.com/docs/core/architecture',url).replace('class="devsite-article-body"','class="content"');}
describe('inert public snapshots',()=>{
  it('extracts generic documentation while removing executable publisher markup',()=>{
    const result=extractSnapshot(genericFixture()+'<script>globalThis.docsyncPublisherScriptExecuted=true</script>',url);
    expect(result.ok,JSON.stringify({error:result.error})).toBe(true);expect(result.markdown).toContain('return 42;');expect(result.markdown).not.toContain('docsyncPublisherScriptExecuted');expect((globalThis as Record<string,unknown>).docsyncPublisherScriptExecuted).toBeUndefined();
    expect(result.markdown).toContain('https://docs.example.org/static/docs/core/architecture/images/architecture.svg');
    expect(result.markdown).toContain('https://docs.example.org/docs/security#overview');
  });
  it('fails visibly for JavaScript-only shells',()=>expect(extractSnapshot('<html><head><title>Public documentation</title></head><body><main id="app"></main><script>renderDocs()</script></body></html>',url)).toMatchObject({ok:false,error_code:'incomplete'}));
  it('supports substantial plainHTML documentation without article/main landmarks',()=>{
    const text='The public interface accepts a stable identifier and returns a documented result. Callers must initialize the component before using it and preserve the technical contract between versions. ';
    const result=extractSnapshot(`<html><head><title>Legacy API reference</title></head><body><h1>Legacy API reference</h1><p>${text.repeat(3)}</p><h2>Return value</h2><p>${text.repeat(3)}</p><pre><code>return 42;</code></pre></body></html>`,url);
    expect(result.ok,JSON.stringify({error:result.error})).toBe(true);expect(result.markdown).toContain('return 42;');
  });
  it('rejects an authentication form rather than preserving a login page',()=>expect(extractSnapshot(`<html><head><title>Account</title></head><body><main>${'Sign in to continue. '.repeat(30)}<input type="password"></main></body></html>`,url)).toMatchObject({ok:false,error_code:'auth_required'}));
  it('accepts localized AOSP canonical metadata only for the same article and requested language',()=>{
    const base='https://source.android.com/docs/core/architecture';const localized=base+'?hl=zh-CN';
    const fixture=readFileSync('tests/fixtures/article.html','utf8');
    expect(extractSnapshot(fixture,localized).ok).toBe(true);
    expect(extractSnapshot(fixture.replace(`href="${base}"`,`href="${localized}"`),localized).ok).toBe(true);
    for(const canonical of [base+'?hl=en',base+'?hl=zh-cn','https://source.android.com/docs/security/overview']) expect(extractSnapshot(fixture.replace(`href="${base}"`,`href="${canonical}"`),localized)).toMatchObject({ok:false,error_code:'unexpected_document'});
    expect(extractSnapshot(fixture.replace(`href="${base}"`,`href="${localized}"`),base)).toMatchObject({ok:false,error_code:'unexpected_document'});
  });
  it('uses the final wire address for canonical checks and relative links while preserving configured identity',()=>{
    const original='https://source.android.com/docs/compatibility/overview';const final='https://source.android.com/docs/compatibility/final/';
    const html=readFileSync('tests/fixtures/article.html','utf8').replace('https://source.android.com/docs/core/architecture',final).replace('/docs/security#overview','child#overview');
    const result=extractSnapshot(html,original,final);expect(result.ok,JSON.stringify({error:result.error})).toBe(true);
    expect(result.url).toBe(original);expect(result.markdown).toContain(final+'child#overview');expect(result.links?.some(link=>link.url===final+'child#overview')).toBe(true);
    expect(extractSnapshot(html,original,'https://other.example.org/final/')).toMatchObject({ok:false,error_code:'unexpected_document'});
  });
  it('allows a verified AOSP locale case redirect while retaining the original configured case',()=>{
    const base='https://source.android.com/docs/core/architecture';const original=base+'?hl=zh-CN';const final=base+'?hl=zh-cn';
    const html=readFileSync('tests/fixtures/article.html','utf8').replace(`href="${base}"`,`href="${final}"`);
    expect(extractSnapshot(html,original,final)).toMatchObject({ok:true,url:original});
    expect(extractSnapshot(html,original,base+'?hl=en')).toMatchObject({ok:false,error_code:'unexpected_document'});
  });
});
