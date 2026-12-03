import {canonicalURL,type ExtractionResult} from './protocol';
import {supportsPublicNetworkRequests,type PublicRequestInit} from './public-network';
import {observeRedirect,type RedirectObservation} from './redirect-observer';
import {MAX_REDIRECTS,REDIRECT_STATUSES,RedirectPolicyError,redirectTarget,redirectErrorMessage} from './redirect-policy';

export const MAX_HTML_BYTES=8*1024*1024;
export interface PublicHTML {ok:true;url:string;final_url:string;html:string;status:number;diagnostics:string[]}
export type FetchOutcome=PublicHTML|ExtractionResult;

export async function fetchPublicHTML(input:string,signal:AbortSignal,fetcher:typeof fetch=fetch,observe:(url:string)=>RedirectObservation=observeRedirect):Promise<FetchOutcome>{
  let url:string;
  try{url=canonicalURL(input);}catch{return {ok:false,url:input,error_code:'unsupported_url',error:'Source is not permitted public HTTPS documentation.'};}
  if(!supportsPublicNetworkRequests(url)) return {ok:false,url,error_code:'unsupported_browser',error:'This Chrome version does not support verified public-address-space requests. Update Chrome before synchronizing public sources; no request was sent.'};
  let current=url;let hops=0;const visited=new Set([current]);
  try{
    while(true){
      const headers:Record<string,string>={Accept:'text/html, application/xhtml+xml;q=0.9'};
      const options:PublicRequestInit={method:'GET',credentials:'omit',redirect:'manual',referrerPolicy:'no-referrer',cache:'no-store',targetAddressSpace:'public',signal,headers};
      const observer=observe(current);
      let response: Response;
      let isRedirect: boolean;
      let observed: Awaited<ReturnType<RedirectObservation['read']>>;
      try {
        response = await fetcher(current, options);
        isRedirect = response.type === 'opaqueredirect' || (response.status >= 300 && response.status < 400);
        if (isRedirect) observed = await observer.read(signal);
      } finally {
        observer.close();
      }
      const diagnostics=[`navigation_http_status:${response.status}`,`navigation_status_source:anonymous_fetch`,`redirect_hops:${hops}`];
      const reject=(error_code:string,error:string):ExtractionResult=>({ok:false,url,error_code,error,diagnostics});
      if(isRedirect) {
        await response.body?.cancel();
        if(!observed || observed.ambiguous || observed.locations.length!==1 || !REDIRECT_STATUSES.has(observed.status)){
          diagnostics.push('redirect_rejected:unavailable_or_ambiguous_headers');
          return reject('unexpected_document','Publisher returned an unreadable or ambiguous redirect. The previous copy is preserved; review or configure the exact final public document URL.');
        }
        diagnostics[0]=`navigation_http_status:${observed.status}`;
        if(hops>=MAX_REDIRECTS){diagnostics.push('redirect_rejected:hop_limit');return reject('unexpected_document','Publisher exceeded the three-redirect limit. Configure the exact final public document URL.');}
        let next:string;
        try{next=redirectTarget(url,current,observed.locations[0]!);}catch(error){
          const rejected=error instanceof RedirectPolicyError?error:new RedirectPolicyError('unsupported_target');
          diagnostics.push(`redirect_rejected:${rejected.reason}`);
          return reject(rejected.code,redirectErrorMessage(rejected.reason));
        }
        if(visited.has(next)){diagnostics.push('redirect_rejected:loop');return reject('unexpected_document','Publisher returned a redirect loop. Review or configure the exact final public document URL.');}
        visited.add(next);current=next;hops++;continue;
      }
      if(response.status===401) {await response.body?.cancel();return reject('auth_required','Publisher requires authentication; anonymous acquisition stopped.');}
      if(response.status===403) {await response.body?.cancel();return reject('access_denied','Publisher denied anonymous access; acquisition stopped.');}
      if(response.status===429) {await response.body?.cancel();return reject('rate_limited','Publisher returned HTTP 429; defer acquisition.');}
      if(response.status!==200){await response.body?.cancel();return reject('unexpected_document',`Anonymous document response was HTTP ${response.status}; a complete HTTP 200 document is required.`);}
      if(response.url && response.url!==current){await response.body?.cancel();return reject('unexpected_document','Anonymous response URL differs from the validated document request.');}
      const contentType=response.headers.get('content-type') || '';
      if(!/^(?:text\/html|application\/xhtml\+xml)(?:\s*;|\s*$)/i.test(contentType)){await response.body?.cancel();return reject('unexpected_document','Publisher did not return an HTML document.');}
      const statedLength=Number(response.headers.get('content-length') || '0');
      if(statedLength>MAX_HTML_BYTES){await response.body?.cancel();return reject('incomplete','HTML exceeds the 8 MiB snapshot limit.');}
      if(!response.body) return reject('incomplete','Publisher returned an empty document body.');
      const reader=response.body.getReader();const chunks:Uint8Array[]=[];let bytes=0;
      try{
        while(true){const part=await reader.read();if(part.done) break;bytes+=part.value.byteLength;if(bytes>MAX_HTML_BYTES){await reader.cancel();return reject('incomplete','HTML exceeds the 8 MiB snapshot limit.');}chunks.push(part.value);}
      } finally {reader.releaseLock();}
      const content=new Uint8Array(bytes);let offset=0;for(const chunk of chunks){content.set(chunk,offset);offset+=chunk.length;}
      const encoding=contentType.match(/charset\s*=\s*["']?([a-z0-9_-]+)/i)?.[1] || 'utf-8';
      let html:string;try{html=new TextDecoder(encoding,{fatal:true}).decode(content);}catch{return reject('incomplete','Document character encoding is unsupported or invalid.');}
      const params=new URL(current).searchParams;
      const locale=params.get('hl') ?? params.get('lang');
      if(locale) diagnostics.push(`effective_language:${locale}`);
      return {ok:true,url,final_url:current,html,status:response.status,diagnostics};
    }
  }catch{
    return {ok:false,url,error_code:signal.aborted?'timeout':'navigation_failed',error:signal.aborted?'Anonymous acquisition timed out or was cancelled.':'Anonymous request failed; no credentials or redirect fallback was attempted.'};
  }
}
