import {extractDocument,failure} from './extract';
import {canonicalURL,type ExtractionResult} from './protocol';
import {MAX_HTML_BYTES} from './public-fetch';

// Only call in the dedicated extension page: its CSP prohibits every remote
// subresource and all inline script. The parsed publisher DOM is never attached
// to the live extension document. This is not a publisher rendering context.
export function extractSnapshot(html:string,url:string,finalURL=url):ExtractionResult {
  try{
    canonicalURL(url);canonicalURL(finalURL);
    const original=new URL(url);const final=new URL(finalURL);
    const languageChanged=['hl','lang'].some(key=>{
      const selected=original.searchParams.get(key);
      return selected!==null && selected.toLowerCase()!==final.searchParams.get(key)?.toLowerCase();
    });
    if(original.origin!==final.origin || languageChanged) return failure(url,'unexpected_document','Resolved document differs from the permitted source or selected language.');
  }catch{return failure(url,'unsupported_url','Source URL is not permitted public HTTPS documentation.');}
  if(new TextEncoder().encode(html).length>MAX_HTML_BYTES) return failure(url,'incomplete','HTML exceeds the 8 MiB snapshot limit.');
  const doc=new DOMParser().parseFromString(html,'text/html');
  const omitted=doc.querySelectorAll('script,iframe,object,embed,canvas').length;
  doc.querySelectorAll('script,style,iframe,object,embed,base,meta[http-equiv],link[rel="stylesheet"]').forEach(element=>element.remove());
  for(const element of doc.querySelectorAll('*')){
    for(const attribute of Array.from(element.attributes)){
      const name=attribute.name.toLowerCase();
      if(name.startsWith('on') || ['srcdoc','srcset','style','action','formaction','ping'].includes(name)){element.removeAttribute(attribute.name);continue;}
      if(['href','src','poster','xlink:href'].includes(name)){
        try{const target=new URL(attribute.value,finalURL);if(!['https:','http:'].includes(target.protocol) || target.username || target.password) element.removeAttribute(attribute.name);}catch{element.removeAttribute(attribute.name);}
      }
    }
  }
  const result={...extractDocument(doc,finalURL,'snapshot'),url};
  result.diagnostics=[...(result.diagnostics || []),'acquisition:anonymous_static_snapshot; credentials omitted; publisher scripts and remote subresources not executed'];
  if(omitted) result.diagnostics.push('snapshot_limitations: publisher scripts or interactive embedded content were omitted; JavaScript-dependent content may be unavailable.');
  return result;
}
