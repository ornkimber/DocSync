import {beforeEach,describe,it,expect} from 'vitest';
import {extractDocument} from './extract';
import {readFileSync} from 'node:fs';
const url='https://source.android.com/docs/core/architecture';
function load(title:string,body:string){document.documentElement.innerHTML=`<head><title>${title}</title></head><body><h1>${title}</h1>${body}</body>`;}
describe('document identity and failure classification',()=>{
  beforeEach(()=>load('Architecture',''));
  it.each([['Access denied','access_denied'],['Sign in','auth_required'],['429 Too many requests','rate_limited'],['404 Not Found','unexpected_document']])('rejects %s before content checks',(title,code)=>{load(title,'');expect(extractDocument(document,url).error_code).toBe(code);});
  it('accepts a standard HTML article without a publisher-specific class',()=>{load('Architecture',`<main><article>${'Substantive text '.repeat(100)}</article></main>`);expect(extractDocument(document,url).ok).toBe(true);});
  it('rejects publisher canonical relocation',()=>{document.head.innerHTML+='<link rel="canonical" href="https://source.android.com/docs/security">';expect(extractDocument(document,url).error_code).toBe('unexpected_document');});
  it('rejects an empty document',()=>expect(extractDocument(document,url).ok).toBe(false));
  it('compares fidelity against the article rather than surrounding menus and preserves linked headings',()=>{
    const noise='Menu-only navigation text '.repeat(150);
    const prose='A substantive description of the installation workflow and platform requirements. '.repeat(6);
    load('Installation',`<article>
      <div class="nocontent">${noise}</div>
      <div role="navigation"><h2>Menu heading</h2><ul><li>Menu item</li></ul></div>
      <docs-toc><div><ul><li>Contents menu</li><li><a href="#requirements">Requirements</a></li></ul></div></docs-toc>
      <section class="related"><h2 id="build"><a href="/docs/setup/build">Build the project</a></h2><p>${prose}</p>
      <h3 id="requirements">Requirements</h3>
      <ul><li>Preserve this article item</li></ul></section></article>`);
    const result=extractDocument(document,url);
    expect(result.ok,result.error).toBe(true);
    expect(result.markdown).toContain('[Build the project](https://source.android.com/docs/setup/build)');
    expect(result.markdown).toContain('Preserve this article item');
    expect(result.markdown).not.toContain('Menu item');
    expect(result.markdown).not.toContain('Menu-only navigation text');
    expect(result.markdown).not.toContain('Contents menu');
  });
  it('preserves authored link lists, nested steps, and callouts inside an article',()=>{
    load('Release workflow', '<article><h1>Release workflow</h1><p>'+
      'Use this procedure to validate a release and record its compatibility with the supported runtime. '.repeat(4)+
      '</p><h2>See also</h2><ul><li><a href="/testing">Test matrix</a></li>'+
      '<li><a href="/releases">Release archive</a></li></ul><h2>Verification</h2>'+
      '<ol><li>Stage the build<ul><li>Pin the runtime version</li></ul></li>'+
      '<li>Publish after verification</li></ol>'+
      '<aside class="warning"><strong>Warning:</strong><p>Keep the previous bundle available for rollback.</p>'+
      '<p>Verify signatures before switching traffic.</p></aside></article>');
    const result=extractDocument(document,'https://docs.example.org/workflow','snapshot');
    expect(result.ok,result.error).toBe(true);
    expect(result.markdown).toMatch(/^## See also$/m);
    expect(result.markdown).toContain('[Test matrix](https://docs.example.org/testing)');
    expect(result.markdown).toContain('[Release archive](https://docs.example.org/releases)');
    expect(result.markdown).toMatch(/^1\.\s+Stage the build\n[ \t]+[-*]\s+Pin the runtime version/m);
    expect(result.markdown).toContain('Keep the previous bundle available for rollback.');
    expect(result.markdown).toContain('Verify signatures before switching traffic.');
  });
  it('preserves technical fixture content through real Defuddle',()=>{
    document.open();document.write(readFileSync('tests/fixtures/article.html','utf8'));document.close();
    const result=extractDocument(document,url);
    expect(result.ok,JSON.stringify({error:result.error,diagnostics:result.diagnostics})).toBe(true);
    expect(result.title).toBe('DocSync architecture fixture');
    for(const marker of ['Architecture layers','Nested interface requirement','important technical annotation','Never replace an existing document','Native messaging','return 42;','Android architecture diagram']) expect(result.markdown).toContain(marker);
    expect(result.markdown).not.toContain('setTimeout');
  });
});
