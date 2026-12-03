const secretKey=/^(?:access_?token|id_?token|refresh_?token|token|auth|authuser|authorization|api_?key|key|session(?:id)?|sid|code|state|signature|sig|credential|expires|policy|security-token|jwt|bearer|samlresponse|ticket|x-amz-.+|x-goog-.+)$/i;
export function safeRenderedReference(raw:string,base:string):boolean {
  try{
    const url=new URL(raw,base);if(!['http:','https:'].includes(url.protocol) || url.username || url.password) return false;
    if([...url.searchParams.keys()].some(key=>secretKey.test(key))) return false;
    const fragment=decodeURIComponent(url.hash.slice(1));
    if(fragment.length>128 || /(?:^|[?&#;])(?:access_?token|id_?token|token|session|key|code|state|signature|auth)=/i.test(fragment)) return false;
    return true;
  }catch{return false;}
}
export function privateSafeRenderedDocument(doc:Document,base:string):Document {
  const copy=doc.cloneNode(true) as Document;
  copy.querySelectorAll('script,style,noscript,iframe,object,embed,input,textarea,select,button,form,[hidden],[aria-hidden="true"]').forEach(node=>node.remove());
  for(const element of copy.querySelectorAll('*')){
    if(/(?:display\s*:\s*none|visibility\s*:\s*hidden)/i.test(element.getAttribute('style') || '')){element.remove();continue;}
    for(const attr of [...element.attributes]){
      if(attr.name.startsWith('on') || ['srcset','action','formaction','value','data-token','data-session'].includes(attr.name)){element.removeAttribute(attr.name);continue;}
      if(['href','src','data-src','poster','xlink:href'].includes(attr.name) && !safeRenderedReference(attr.value,base)) element.removeAttribute(attr.name);
    }
  }
  return copy;
}
