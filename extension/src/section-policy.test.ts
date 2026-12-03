import {describe,it,expect} from 'vitest';
import {sectionURL,sectionRoot,withinSection,collectSectionLinks,navigationRegion,sectionRules} from './section-policy';
import {canonicalURL} from './protocol';
const root='https://docs.example.org/manual/';
describe('explicit rendered section boundaries',()=>{
  it('applies the same root syntax to every domain',()=>{expect(sectionURL('https://partner.android.com/')).toBe('https://partner.android.com/');expect(canonicalURL('https://partner.android.com/')).toBe('https://partner.android.com/');expect(canonicalURL('https://source.android.com/')).toBe('https://source.android.com/');});
  it.each(['https://127.0.0.1/manual/','https://docs.internal/manual/','https://user:pass@docs.example.org/manual/','https://docs.example.org:443/manual/','https://docs.example.org/manual/%2e%2e/x','https://docs.example.org/manual/../x'])('rejects unsafe section URL %s',url=>expect(()=>sectionURL(url)).toThrow());
  it('keeps roots query and fragment-free and path-boundary scoped',()=>{expect(()=>sectionRoot(root+'?id=1')).toThrow();expect(()=>sectionRoot(root+'#intro')).toThrow();expect(withinSection(root,root+'chapter')).toBe(true);expect(withinSection(root,'https://docs.example.org/manual2/chapter')).toBe(false);expect(withinSection(root,'https://other.example.org/manual/chapter')).toBe(false);});
  it('uses the parent directory of conventional index roots',()=>{expect(withinSection(root+'index.html',root+'chapter')).toBe(true);expect(withinSection(root+'INDEX.HTM',root+'chapter')).toBe(true);expect(withinSection(root+'index.html','https://docs.example.org/manual2/chapter')).toBe(false);});
  it('automatically chooses one navigation region and excludes assets/account actions',()=>{
    const doc=new DOMParser().parseFromString(`<nav id="docs"><a href="one">One</a><a href="two">Two</a><a href="reference.pdf">PDF</a><a href="logout">Logout</a><a href="download" download>Download</a><a href="/elsewhere">Other section</a><a href="https://elsewhere.example.org/manual/">Other site</a></nav><aside><a href="unselected">Unselected</a></aside>`,'text/html');
    const {region}=navigationRegion(doc,root,root);expect(region.id).toBe('docs');expect(collectSectionLinks(region,root,root)).toEqual([root+'one',root+'two']);
  });
  it('requires manual selection when two navigation regions are plausible',()=>{const doc=new DOMParser().parseFromString('<nav id="one"><a href="a">A</a><a href="b">B</a></nav><nav id="two"><a href="c">C</a><a href="d">D</a></nav>','text/html');expect(()=>navigationRegion(doc,root,root)).toThrow();expect(navigationRegion(doc,root,root,'#two').region.id).toBe('two');});
  it('prefers a unique nested sidebar, preserves explicit menus, and rejects a saved article card region',()=>{
    const doc=new DOMParser().parseFromString(`
      <nav id="tabs"><a href="parent">Parent</a></nav>
      <nav id="sidebar"><ul><li><a href="parent">Parent</a>
        <ul hidden><li><a href="parent/child">Child</a></li><li><a href="/outside">Outside</a></li></ul>
      </li></ul></nav>
      <article><div id="cards"><a href="parent">Parent</a><a href="intro">Intro</a></div></article>`,'text/html');
    const chosen=navigationRegion(doc,root,root);
    expect(chosen.method).toBe('structured');
    expect(chosen.region.id).toBe('sidebar');
    expect(collectSectionLinks(chosen.region,root,root)).toEqual([root+'parent',root+'parent/child']);
    expect(navigationRegion(doc,root,root,'#tabs').method).toBe('selected');
    expect(()=>navigationRegion(doc,root,root,'#cards')).toThrow('Forget navigation region');
  });
  it('bounds navigation discovery without silently truncating it',()=>{const doc=new DOMParser().parseFromString('<nav>'+Array.from({length:1001},(_,i)=>`<a href="doc${i}">${i}</a>`).join('')+'</nav>','text/html');expect(()=>collectSectionLinks(doc.querySelector('nav')!,root,root)).toThrow();});
  it('builds tab-scoped pre-contact rules for same-boundary documents only',()=>{const rules=sectionRules(123,root+'index.html',root+'index.html');const allow=rules.find(rule=>rule.id===902)!;const pattern=new RegExp(allow.condition.regexFilter!);expect(pattern.test(root+'chapter')).toBe(true);for(const url of ['https://other.example.org/manual/chapter','https://docs.example.org/manual2/chapter',root+'chapter?token=secret',root+'%61'])expect(pattern.test(url)).toBe(false);expect(rules.every(rule=>rule.condition.tabIds?.[0]===123)).toBe(true);});
});
