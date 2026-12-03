import Defuddle, { createMarkdownContent } from 'defuddle/full';
import { canonicalURL, MAX_MARKDOWN, type ExtractionResult, type Metrics } from './protocol';
const articleSelector='article,main,[role="main"]';
const pageChromeSelector='nav,[role="navigation"],[role="banner"],[role="contentinfo"],.nocontent';
const nestedHeadings='h2,h3,h4,h5,h6';
const calloutSelector='.note,.warning,.caution,[data-callout]';
function documentTitle(doc:Document):string{
  const heading=doc.querySelector('h1')?.cloneNode(true) as HTMLElement|undefined;
  heading?.querySelectorAll('button,[role="button"],[hidden],[aria-hidden="true"],[data-nosnippet]').forEach(node=>node.remove());
  const text=Array.from(heading?.childNodes || []).filter(node=>node.nodeType!==1 || !(node as Element).localName.includes('-')).map(node=>node.textContent).join('');
  return normalizedText(text || doc.title);
}
function comparableArticleURL(raw:string):string{
  const url=new URL(raw);
  url.pathname=url.pathname.replace(/\/$/,'') || '/';
  return url.href;
}
function publisherCanonicalMatches(expected:string,actual:string):boolean{
  if(comparableArticleURL(expected)===comparableArticleURL(actual)) return true;
  const requested=new URL(expected);
  requested.searchParams.delete('hl');
  requested.searchParams.delete('lang');
  return comparableArticleURL(requested.href)===comparableArticleURL(actual);
}

export function failure(url: string, error_code: string, error: string): ExtractionResult { return {ok:false,url,error_code,error}; }
function normalizedText(value: string) { return value.replace(/\s+/g, ' ').trim(); }
function safeLink(value: string, base: string): string | null {
  if(!value.trim()) return null;
  try { const url=new URL(value,base); return ['https:','http:'].includes(url.protocol) && !url.username && !url.password ? url.href : null; } catch { return null; }
}

// Some table-of-contents widgets use plain lists with no navigation role.
// A list of heading jumps is page navigation. Preserve lists with prose,
// external links or links to other documents.
function removeHeadingIndexes(article: Element, base: string): void {
  const page=new URL(base);
  page.hash='';
  const pageURL=comparableArticleURL(page.href);
  const headingTargets=new Set([...article.querySelectorAll('h1[id],h2[id],h3[id],h4[id],h5[id],h6[id]')].map(heading=>heading.id));
  const fragmentTarget=(anchor:Element):string|null=>{
    const href=safeLink(anchor.getAttribute('href') || '',base);
    if(!href) return null;
    const target=new URL(href);
    const hash=target.hash;
    target.hash='';
    if(comparableArticleURL(target.href)!==pageURL || !hash) return null;
    try{return decodeURIComponent(hash.slice(1));}
    catch{return null;}
  };
  for(const widget of article.querySelectorAll('*')){
    if(!widget.localName.endsWith('-toc') && !widget.matches('.toc,.table-of-contents,[data-toc]')) continue;
    const jumps=[...widget.querySelectorAll('a[href]')].map(fragmentTarget);
    if(jumps.some(target=>target!==null && headingTargets.has(target)) &&
      jumps.every(target=>target!==null) && !widget.querySelector('p,pre,table,figure')) widget.remove();
  }
  for(const list of article.querySelectorAll('ol,ul')){
    const items=[...list.querySelectorAll('li')];
    if(items.length<2) continue;
    let headingLinks=0;
    const isHeadingIndex=items.every(item=>{
      const itemCopy=item.cloneNode(true) as HTMLElement;
      itemCopy.querySelectorAll('ol,ul').forEach(child=>child.remove());
      const anchor=itemCopy.querySelector<HTMLAnchorElement>('a[href]');
      if(!anchor) return false;
      if(normalizedText(anchor.textContent || '')!==normalizedText(itemCopy.textContent || '')) return false;
      const target=fragmentTarget(anchor);
      const headingJump=target!==null && headingTargets.has(target);
      if(headingJump) headingLinks++;
      return headingJump;
    });
    if(isHeadingIndex && headingLinks>=2) list.remove();
  }
}

function textFingerprint(value:string):string {
  return value.normalize('NFC').replace(/[\s\u200b\u00ad]+/gu,'');
}

function preservesItems(source:Element,output:Element,selector:string,text:(item:Element)=>string):boolean {
  const counts=new Map<string,number>();
  for(const item of output.querySelectorAll(selector)){
    const key=text(item);
    counts.set(key,(counts.get(key) || 0)+1);
  }
  for(const item of source.querySelectorAll(selector)){
    const key=text(item);
    if(!key) continue;
    const remaining=counts.get(key) || 0;
    if(!remaining) return false;
    counts.set(key,remaining-1);
  }
  return true;
}

function listItemText(item:Element):string {
  const copy=item.cloneNode(true) as Element;
  copy.querySelectorAll('ol,ul,'+calloutSelector).forEach(child=>child.remove());
  return textFingerprint(copy.textContent || '');
}

function fidelityLoss(source:Element,output:Element,metrics:Metrics):string[] {
  const lost:string[]=[];
  const outputText=textFingerprint(output.textContent || '');
  if(normalizedText(output.textContent || '').length<200 ||
    outputText.length<textFingerprint(source.textContent || '').length*0.6) lost.push('article text');
  if(output.querySelectorAll('pre').length<metrics.code_blocks) lost.push('code blocks');
  if(output.querySelectorAll('table').length<metrics.tables) lost.push('tables');
  if(output.querySelectorAll('img').length<metrics.images) lost.push('images');
  if(!preservesItems(source,output,nestedHeadings,heading=>textFingerprint(heading.textContent || ''))) lost.push('nested headings');
  if(!preservesItems(source,output,'li',listItemText)) lost.push('list items');
  if([...source.querySelectorAll(calloutSelector)].some(note=>{
    const text=textFingerprint((note.textContent || '').trim().replace(/^(?:note|warning|caution|important|tip)\s*:\s*/i,''));
    return text && !outputText.includes(text);
  })) lost.push('notes or warnings');
  return lost;
}

function restoreHeadingLinks(original: Element, converted: Document, base: string): void {
  const headingSelector='h1,h2,h3,h4,h5,h6';
  const links=new Map<string, string | null>();
  const page=new URL(base);
  page.hash='';
  for(const heading of original.querySelectorAll(headingSelector)){
    const anchor=heading.querySelector('a[href]');
    const label=normalizedText(heading.textContent || '');
    if(!anchor || normalizedText(anchor.textContent || '')!==label) continue;
    const href=safeLink(anchor.getAttribute('href') || '',base);
    if(!href) continue;
    const target=new URL(href);
    target.hash='';
    if(target.href===page.href) continue;
    links.set(label,links.has(label)?null:href);
  }
  for(const heading of converted.querySelectorAll(headingSelector)){
    const href=links.get(normalizedText(heading.textContent || ''));
    if(!href || heading.querySelector('a')) continue;
    const anchor=converted.createElement('a');
    anchor.href=href;
    anchor.append(...heading.childNodes);
    heading.append(anchor);
  }
}

export function extractDocument(doc: Document, expected: string,mode:'rendered'|'snapshot'|'section'='rendered'): ExtractionResult {
  let url: string;
  try { url=canonicalURL(mode==='snapshot'?expected:(doc.location?.href || expected)); if (url!==canonicalURL(expected)) return failure(expected,'unexpected_document','Navigation changed the configured document URL.'); }
  catch { return failure(expected,'unsupported_url','Document is outside the public HTTPS boundary.'); }
  const resourceURL=mode==='snapshot'?new URL(expected).href:(doc.location?.href || expected);
  const title=documentTitle(doc);
  if (/^(?:403|access denied|forbidden|permission denied)/i.test(title)) return failure(url,'access_denied','Publisher denied access.');
  if (/^(?:sign in|log in|authentication required)/i.test(title)) return failure(url,'auth_required','Authentication is required; acquisition stopped.');
  if (/^(?:429|too many requests|rate limit)/i.test(title)) return failure(url,'rate_limited','Publisher rate limit encountered.');
  if (/^(?:404|500|502|503|page not found|not found|service unavailable)/i.test(title)) return failure(url,'unexpected_document','Publisher returned an error document.');
  if(/^(?:just a moment|checking your browser|verify (?:that )?you are human|security verification|captcha challenge)/i.test(title)) return failure(url,'access_denied','Publisher returned a verification challenge; acquisition stopped.');
  const canonical=doc.querySelector('link[rel="canonical"]')?.getAttribute('href');
  if(canonical){try {const actual=canonicalURL(new URL(canonical,resourceURL).href);if(!publisherCanonicalMatches(url,actual)) return failure(url,'unexpected_document','Publisher canonical URL differs from the resolved document.');} catch{return failure(url,'unexpected_document','Publisher canonical URL is outside the authorized source.');}}
  // Apply the same article boundary to Defuddle and to the fidelity baseline.
  // Otherwise navigation inside an article inflates the original counts.
  const articleDocument=doc.defaultView ? doc.cloneNode(true) as Document : doc;
  const landmark=articleDocument.querySelector<HTMLElement>('article') || articleDocument.querySelector<HTMLElement>('main,[role="main"]');
  const body=landmark || articleDocument.body;
  body?.querySelectorAll(pageChromeSelector).forEach(element=>element.remove());
  if(body) removeHeadingIndexes(body,resourceURL);
  if (!body || !title || normalizedText(body.textContent || '').length<200) return failure(url,'incomplete','Expected article content or title is missing or too short; JavaScript-only documents are not supported in anonymous snapshot mode.');
  if(!landmark && (!body.querySelector('h1,h2,h3') || body.querySelectorAll('p,pre,table').length<2)) return failure(url,'incomplete','Unstructured page does not contain enough titled technical content for reliable extraction.');
  const originalText=normalizedText(body.textContent || '');
  if (body.querySelector('input[type=password]')) return failure(url,'auth_required','Article contains an authentication form.');
  const extensionVersion=globalThis.chrome?.runtime?.getManifest?.().version;
  const diagnostics: string[]=['extractor:defuddle@0.19.13'+(extensionVersion?'; docsync@'+extensionVersion:'')];
  if (body.querySelector('iframe,canvas,svg,video,audio,object,embed')) diagnostics.push('unsupported_embedded_content: interactive or inline media needs review; see the original source.');
  if (body.querySelector('[role=tablist]')) diagnostics.push('tabbed_content: only rendered tab content is guaranteed; see the original source.');
  const allLinks = Array.from(body.querySelectorAll('a[href]')).map(a=>({url:safeLink(a.getAttribute('href') || '',resourceURL),text:normalizedText(a.textContent || '').slice(0,500)})).filter((x): x is {url:string;text:string} => !!x.url);
  const allAssets = Array.from(body.querySelectorAll('img')).map(img=>({url:safeLink(img.getAttribute('src') || img.getAttribute('data-src') || '',resourceURL),alt:img.getAttribute('alt') || '',kind:'image'})).filter((x): x is {url:string;alt:string;kind:string}=>!!x.url);
  if(allLinks.length>2000 || allAssets.length>500) diagnostics.push('metadata_truncated: link or image metadata exceeded limits; Markdown still contains converted content.');
  const links=allLinks.slice(0,2000);const assets=allAssets.slice(0,500);
  if (assets.length) diagnostics.push('remote_assets: image URLs and alt text are preserved; images require network access and are not downloaded.');
  if (links.some(link=>/\.(pdf|zip|tar|gz)(?:[?#]|$)/i.test(link.url))) diagnostics.push('remote_attachments: linked attachments are not downloaded.');
  const metrics:Metrics={text_chars:originalText.length,headings:body.querySelectorAll('h1,h2,h3,h4,h5,h6').length,code_blocks:body.querySelectorAll('pre').length,tables:body.querySelectorAll('table').length,images:assets.length};
  try {
    const genericSelector=landmark?(landmark.localName==='article'?'article':landmark.localName==='main'?'main':'[role="main"]'):undefined;
    // An explicit article can contain real content with UI-like class names
    // or high link density, such as a grid of documentation cards.
    const options={...(genericSelector?{contentSelector:genericSelector,removePartialSelectors:false,removeLowScoring:false,removeContentPatterns:false}:{}),removeExactSelectors:false,removeSmallImages:false};
    const parse=(standardize:boolean)=>{
      const parsed=new Defuddle(articleDocument.cloneNode(true) as Document,{url:resourceURL,debug:false,useAsync:false,...options,standardize,...(mode==='snapshot'?{removeHiddenElements:false}:{})}).parse();
      return new DOMParser().parseFromString(parsed.content,'text/html');
    };
    let html=parse(true);
    let lost=fidelityLoss(body,html.body,metrics);
    if(lost.length && landmark){
      // Keep Defuddle's extraction and Markdown conversion, but retry without
      // rewriting the article's structure. Both results face the same checks.
      html=parse(false);
      lost=fidelityLoss(body,html.body,metrics);
      if(!lost.length) diagnostics.push('extraction: used conservative formatting to preserve article content.');
    }
    if(lost.length) return failure(url,'incomplete',`Extraction lost article content: ${lost.join(', ')}.`);
    restoreHeadingLinks(body,html,resourceURL);
    const markdown=createMarkdownContent(html.body.innerHTML,resourceURL).replace(/\r\n?/g,'\n').trim()+'\n';
    if(new TextEncoder().encode(markdown).length>MAX_MARKDOWN) return failure(url,'incomplete','Document exceeds the 4 MiB Markdown limit.');
    return {ok:true,url,title,markdown,extracted_at:new Date().toISOString(),diagnostics,links,assets,metrics};
  } catch { return failure(url,'extraction_failed','Defuddle could not extract this document.'); }
}

export async function waitForDocument(doc:Document,timeoutMS=15000):Promise<boolean> {
  const started=Date.now(); let previous=''; let stableSince=0;
  while(Date.now()-started<timeoutMS) {
    const title=documentTitle(doc);
    if(doc.readyState!=='loading' && /^(?:403|404|429|500|502|503|access denied|forbidden|permission denied|sign in|log in|authentication required|too many requests|rate limit|page not found|not found|service unavailable)/i.test(title)) return true;
    const body=doc.querySelector(articleSelector) || doc.body;
    const text=normalizedText(body?.textContent || '');
    const signature=text+'|'+(body?.querySelectorAll('img,pre,table').length || 0);
    if(doc.readyState!=='loading' && text.length>=200 && signature===previous) {
      if(!stableSince) stableSince=Date.now();
      if(Date.now()-stableSince>=1200) return true;
    } else { previous=signature; stableSince=0; }
    await new Promise(resolve=>setTimeout(resolve,250));
  }
  return false;
}
