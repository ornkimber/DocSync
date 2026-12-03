import {describe,it,expect} from 'vitest';
import {privateSafeRenderedDocument,safeRenderedReference} from './rendered-privacy';
import {extractDocument} from './extract';
const url='https://docs.example.org/manual/article';
describe('rendered document privacy',()=>{
  it.each(['?access_token=canary','?token=canary','?X-Amz-Signature=canary','#access_token=canary','https://user:canary@docs.example.org/manual/'])('rejects credential-bearing references %s',reference=>expect(safeRenderedReference(reference,url)).toBe(false));
  it('retains ordinary reference anchors and public page selectors',()=>{expect(safeRenderedReference('other#heading',url)).toBe(true);expect(safeRenderedReference('wiki?title=Guide',url)).toBe(true);});
  it('removes secret references and hidden/form values before Markdown and metadata',()=>{
    const secret='private-canary-'+Math.random().toString(36).slice(2);const paragraph='This rendered documentation explains a stable interface and its documented behavior, initialization requirements, and expected outcomes. '.repeat(5);
    const doc=new DOMParser().parseFromString(`<html><head><title>Public API guide</title></head><body><article><h1>Public API guide</h1><p>${paragraph}</p><a href="download?token=${secret}">Reference download</a><img src="image.svg?signature=${secret}" alt="Reference image"><form><input type="hidden" value="${secret}"><textarea>${secret}</textarea></form><div hidden>${secret}</div><p>Additional documented behavior remains readable.</p></article></body></html>`,'text/html');
    const clean=privateSafeRenderedDocument(doc,url);expect(clean.documentElement.outerHTML).not.toContain(secret);
    const result=extractDocument(clean,url,'section');expect(result.ok,JSON.stringify({error:result.error})).toBe(true);expect(JSON.stringify(result)).not.toContain(secret);expect(result.markdown).toContain('Reference download');
  });
});
