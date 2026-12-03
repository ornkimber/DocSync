export interface Job { id: string; lease_token: string; url: string; timeout_ms: number; section?:{root:string;discover:boolean} }
export interface Metrics { text_chars: number; headings: number; code_blocks: number; tables: number; images: number }
export interface ExtractionResult {
  ok: boolean; url: string; title?: string; markdown?: string; extracted_at?: string;
  error_code?: string; error?: string; diagnostics?: string[];
  links?: { url: string; text: string }[];
  assets?: { url: string; alt: string; kind: string }[];
  metrics?: Metrics;
  discovered_urls?:string[];
}
export interface Response { v: number; id: string; type: 'idle' | 'job' | 'ack' | 'error' | 'sources'; error?: string; retry_after_ms?: number; job?: Job; origins?:string[]; supports_aosp_locales?:boolean;supports_sections?:boolean }
export const NATIVE_HOST = 'com.docsync.bridge';
export const MAX_MARKDOWN = 4 * 1024 * 1024;

const reservedSuffixes=new Set(['localhost','local','localdomain','internal','intranet','home','lan','corp','private','test','invalid','example','onion']);

export function publicOrigin(input:string):string {
  if(input.length>300 || !/^https:\/\/[a-z0-9.-]+$/.test(input)) throw new Error('unsupported_url');
  const host=input.slice(8);const labels=host.split('.');
  const blockedHosts=['home.arpa'];
  if(host.length>253 || labels.length<2 || labels.some(label=>!label || label.length>63 || !/^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?$/.test(label)) || !/[a-z]/.test(labels.at(-1) || '') || /^0x[0-9a-f]*$/.test(labels.at(-1) || '') || reservedSuffixes.has(labels.at(-1) || '') || blockedHosts.some(blocked=>host===blocked || host.endsWith('.'+blocked))) throw new Error('unsupported_url');
  const parsed=new URL(input);
  if(parsed.origin!==input || parsed.hostname!==host) throw new Error('unsupported_url');
  return input;
}

export class DocumentURLPolicyError extends Error {
  constructor(readonly rule: 'syntax'|'authority'|'path'|'fragment'|'query'){
    super('unsupported_url');
  }
}

// Validate the original string before URL can normalize away traversal or a port.
export function canonicalURL(input: string): string {
  if (input.length>2048 || !input.startsWith('https://') || /[\\\s\x00-\x1f\x7f]/.test(input)) throw new DocumentURLPolicyError('syntax');
  const withoutFragment=input.split('#')[0] || '';
  const authority=withoutFragment.match(/^https:\/\/([^/?]+)(.*)$/);
  if(!authority) throw new DocumentURLPolicyError('authority');
  try{publicOrigin('https://'+authority[1]?.toLowerCase());}catch{throw new DocumentURLPolicyError('authority');}
  const suffix=authority[2] || '/';const queryIndex=suffix.indexOf('?');
  const originalPath=(queryIndex<0?suffix:suffix.slice(0,queryIndex)) || '/';
  const query=queryIndex<0?'':suffix.slice(queryIndex+1);
  const fragment=input.includes('#')?input.slice(input.indexOf('#')+1):'';
  let decodedFragment:string;try{decodedFragment=decodeURIComponent(fragment);}catch{throw new DocumentURLPolicyError('fragment');}
  if(/^[\/!]/.test(decodedFragment)) throw new DocumentURLPolicyError('fragment');
  if(/[%\u0080-\uffff]/.test(originalPath) || originalPath.includes('//') || originalPath.split('/').some(part=>part==='.' || part==='..')) throw new DocumentURLPolicyError('path');
  if(queryIndex>=0){
    const seen=new Set<string>();
    for(const selector of query.split('&')){const match=selector.match(/^(title|id|page|topic|version|lang|hl)=([A-Za-z0-9][A-Za-z0-9._:-]{0,199})$/);if(!match || seen.has(match[1]!)) throw new DocumentURLPolicyError('query');seen.add(match[1]!);}
  }
  const url = new URL(input);
  if (url.protocol !== 'https:' || url.port || url.username || url.password) throw new DocumentURLPolicyError('authority');
  return url.origin+url.pathname+url.search;
}

// A publisher-selected language/canonical URL is unexpected content, not
// evidence that authentication is required. A redirect remains rejected even
// when its destination would be a valid separately configured document URL.
export function redirectErrorCode(actual:string):'unexpected_document'|'auth_required'{
  try {
    if(/\/(?:login|log-in|signin|sign-in|servicelogin)\/?$/i.test(new URL(actual).pathname)) return 'auth_required';
  } catch {}
  return 'unexpected_document';
}

export function validResponse(value: unknown): value is Response {
  if (!value || typeof value !== 'object') return false;
  const r = value as Response;
  if (r.v !== 1 || typeof r.id !== 'string' || r.id.length<1 || r.id.length > 128 || !['idle','job','ack','error','sources'].includes(r.type)) return false;
  if(r.type==='sources') return (r.supports_sections===undefined || typeof r.supports_sections==='boolean') && (r.supports_aosp_locales===undefined || typeof r.supports_aosp_locales==='boolean') && Array.isArray(r.origins) && r.origins.length<=256 && r.origins.every(origin=>{try{return typeof origin==='string' && publicOrigin(origin)===origin;}catch{return false;}});
  if (r.type !== 'job') return true;
  return !!r.job && typeof r.job.id === 'string' && r.job.id.length>0 && r.job.id.length <= 128 && typeof r.job.lease_token === 'string' && r.job.lease_token.length>0 && r.job.lease_token.length <= 128 && typeof r.job.url === 'string' && r.job.url.length<=2048 && Number.isFinite(r.job.timeout_ms) && r.job.timeout_ms>0 && (r.job.section===undefined || (!!r.job.section && typeof r.job.section.root==='string' && r.job.section.root.length<=2048 && typeof r.job.section.discover==='boolean'));
}
