import {canonicalURL,redirectErrorCode} from './protocol';

export interface NavigationSnapshot {url:string;response_status:unknown}
export interface NavigationAssessment {
  ok:boolean;
  status:number|undefined;
  source:'web_request'|'navigation_timing'|'unobserved';
  error_code?:string;
  error?:string;
  diagnostics:string[];
}

// webRequest does not expose every response supplied by a publisher service
// worker. Navigation Timing reports the delivered response status without
// fetching again or disabling that worker. Existing observations always win.
export function assessNavigationResponse(expected:string,observed:number|undefined,snapshot?:NavigationSnapshot):NavigationAssessment {
  let status=observed;
  let source:NavigationAssessment['source']=observed===undefined?'unobserved':'web_request';
  let error_code:string|undefined;
  let error:string|undefined;
  if(observed===undefined && snapshot){
    try {
      if(canonicalURL(snapshot.url)!==expected) throw new Error('Changed document');
      if(typeof snapshot.response_status==='number' && Number.isInteger(snapshot.response_status) && snapshot.response_status>=100 && snapshot.response_status<=599){status=snapshot.response_status;source='navigation_timing';}
    } catch {
      error_code=redirectErrorCode(snapshot.url);
      error='Navigation changed the configured public URL before response status verification.';
    }
  }
  const diagnostics=[`navigation_http_status:${status ?? 'not observed'}`,`navigation_status_source:${source}`];
  if(error_code) return {ok:false,status,source,error_code,error,diagnostics};
  if(status===200 || status===304) return {ok:true,status,source,diagnostics};
  if(status===401){error_code='auth_required';error='Publisher returned HTTP 401; acquisition stopped.';}
  else if(status===403){error_code='access_denied';error='Publisher returned HTTP 403; acquisition stopped.';}
  else if(status===429){error_code='rate_limited';error='Publisher returned HTTP 429; defer acquisition.';}
  else {error_code='unexpected_document';error=`Document did not return a complete successful public HTTP response (HTTP status: ${status ?? 'not observed'}).`;}
  return {ok:false,status,source,error_code,error,diagnostics};
}
