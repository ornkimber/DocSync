import {type Job,type ExtractionResult} from './protocol';
import {sectionRoot,sectionURL,sectionRules,withinSection,blockedSectionTarget,SECTION_RULE_IDS} from './section-policy';

const RULE_IDS=[903,...SECTION_RULE_IDS];
export const selectionKey=(root:string)=>'section-selection:'+sectionRoot(root);
export async function cleanupSectionTab():Promise<void>{
  const stored=await chrome.storage.session.get('docsyncSectionTab');
  if(typeof stored.docsyncSectionTab==='number') await chrome.tabs.remove(stored.docsyncSectionTab).catch(()=>{});
  await chrome.storage.session.remove('docsyncSectionTab');
  await chrome.declarativeNetRequest.updateSessionRules({removeRuleIds:RULE_IDS}).catch(()=>{});
}
export async function acquireSection(job:Job,signal:AbortSignal):Promise<ExtractionResult>{
  const fail=(code:string,error:string):ExtractionResult=>({ok:false,url:job.url,error_code:code,error});
  const section=job.section;if(!section || !withinSection(section.root,job.url)) return fail('unsupported_url','Document is outside the selected section.');
  const root=sectionRoot(section.root);const expected=sectionURL(job.url);const origin=new URL(root).origin;
  if(!await chrome.permissions.contains({origins:[origin+'/*']})) return fail('unsupported_url','Allow this section site in the DocSync popup.');
  const selected=(await chrome.storage.local.get(selectionKey(root)))[selectionKey(root)] as {selector?:string}|undefined;
  let tabID:number|undefined;let status:number|undefined;let responseURL='';let networkError=false;let blockedReason:string|undefined;let failureDetail='';
  const headers=(details:chrome.webRequest.OnHeadersReceivedDetails):undefined=>{
    if(details.tabId!==tabID || details.type!=='main_frame') return;
    status=details.statusCode;responseURL=details.url;
    if(status>=300 && status<400){
      const location=details.responseHeaders?.find(header=>header.name.toLowerCase()==='location')?.value;
      if(location){try{
        const target=new URL(location,details.url).href;blockedReason=blockedSectionTarget(target);
        if(!blockedReason){
          if(location.split(/[?#]/)[0]?.includes('%')) throw new Error('Encoded redirect');
          if(/^[A-Za-z][A-Za-z0-9+.-]*:/.test(location)) sectionURL(location);else if(location.startsWith('//')) sectionURL('https:'+location);
          const allowed=sectionRules(tabID!,root,expected).find(rule=>rule.id===902)?.condition.regexFilter;
          if(!withinSection(root,target) || !allowed || !new RegExp(allowed).test(target)) blockedReason='unexpected_document';
        }
        if(blockedReason){networkError=true;failureDetail='redirect_outside_policy';}
      }catch{blockedReason='unexpected_document';networkError=true;failureDetail='invalid_redirect';}}
    }
  };
  const failed=(details:chrome.webRequest.OnErrorOccurredDetails)=>{
    if(details.tabId!==tabID || details.type!=='main_frame' || details.error==='net::ERR_ABORTED') return;
    networkError=true;
    blockedReason=blockedReason || blockedSectionTarget(details.url);
    rememberNetworkError(details.error);
  };
  const rememberNetworkError=(error:string)=>{if(!failureDetail && /^net::ERR_[A-Z_0-9]+$/.test(error)) failureDetail=error;};
  // webRequest requires site grants. A blocked off-site redirect can instead
  // be reported by Chrome's navigation event for this acquisition tab.
  const navigationFailed=(details:chrome.webNavigation.WebNavigationFramedErrorCallbackDetails)=>{
    if(details.tabId!==tabID || details.frameId!==0 || details.url==='about:blank' || details.error==='net::ERR_ABORTED') return;
    networkError=true;
    rememberNetworkError(details.error);
    blockedReason=blockedReason || blockedSectionTarget(details.url);
  };
  const abort=()=>{if(tabID!==undefined) void chrome.tabs.remove(tabID).catch(()=>{});};
  signal.addEventListener('abort',abort,{once:true});
  try{
    await cleanupSectionTab();
    const tab=await chrome.tabs.create({url:'about:blank',active:false});tabID=tab.id;if(tabID===undefined) return fail('navigation_failed','Chrome did not create the section acquisition tab.');
    await chrome.storage.session.set({docsyncSectionTab:tabID});
    try{await chrome.declarativeNetRequest.updateSessionRules({removeRuleIds:RULE_IDS,addRules:sectionRules(tabID,root,expected)});}catch(error){return {...fail('unsupported_browser','Chrome could not install the section navigation boundary. No section request was sent.'),diagnostics:['navigation_boundary_error:'+(error instanceof Error?error.message.slice(0,300):'Chrome rejected the scoped rules')]};}
    chrome.webRequest.onHeadersReceived.addListener(headers,{urls:[origin+'/*'],types:['main_frame']},['responseHeaders']);
    chrome.webRequest.onErrorOccurred.addListener(failed,{urls:['<all_urls>'],types:['main_frame']});
    chrome.webNavigation.onErrorOccurred.addListener(navigationFailed);
    if(signal.aborted) return fail('timeout','Section acquisition was cancelled.');
    await chrome.tabs.update(tabID,{url:expected});
    const deadline=Date.now()+Math.min(45000,Math.max(5000,job.timeout_ms));let final='';
    while(Date.now()<deadline && !signal.aborted){
      const current=await chrome.tabs.get(tabID);
      if(status===401) return fail('auth_required','Section requires sign-in. Sign in manually before retrying.');
      if(status===403) return fail('access_denied','Publisher denied access to this section.');
      if(status===429) return fail('rate_limited','Publisher rate-limited this section.');
      if(networkError){
        if(blockedReason==='auth_required') return fail(blockedReason,'Section redirected to sign-in. Sign in manually in this Chrome profile before retrying.');
        if(blockedReason==='access_denied') return fail(blockedReason,'Section redirected to an access or verification page.');
        if(blockedReason) return fail(blockedReason,'Section redirected to a destination outside the approved document scope.');
        if(failureDetail==='net::ERR_BLOCKED_BY_CLIENT' || failureDetail==='net::ERR_BLOCKED_BY_ADMINISTRATOR' || failureDetail==='net::ERR_BLOCKED_BY_RESPONSE'){
          return fail('unexpected_document','Chrome blocked this page before extraction ('+failureDetail+').');
        }
        return fail('navigation_failed',failureDetail?'Chrome could not load this page ('+failureDetail+').':'Chrome could not load this page before extraction.');
      }
      if(current.status==='complete' && (!current.url || current.url==='about:blank') && status!==undefined) return fail('unexpected_document','Chrome blocked the destination or concealed its navigation details. Review the section root and sign in manually if needed.');
      if(current.status==='complete' && current.url && current.url!=='about:blank'){
        if(!withinSection(root,current.url)) return fail('unexpected_document','Chrome did not remain within the selected section.');
        final=sectionURL(current.url);break;
      }
      await new Promise(resolve=>setTimeout(resolve,100));
    }
    if(!final) return fail('timeout','Rendered section navigation timed out or was cancelled.');
    const navigation=(await chrome.scripting.executeScript({target:{tabId:tabID},func:()=>({url:location.href,status:(performance.getEntriesByType('navigation')[0] as PerformanceNavigationTiming & {responseStatus?:number})?.responseStatus})}))[0]?.result;
    if(!navigation || !withinSection(root,navigation.url) || sectionURL(navigation.url)!==final) return fail('unexpected_document','Rendered section changed before extraction.');
    if(responseURL!==navigation.url) status=undefined;
    const actual=status ?? navigation.status;
    if(actual===401) return fail('auth_required','Section requires sign-in. Sign in manually in this Chrome profile before retrying.');
    if(actual===403) return fail('access_denied','Publisher denied access to this section.');
    if(actual===429) return fail('rate_limited','Publisher rate-limited this section.');
    if(actual!==200 && actual!==304) return fail('unexpected_document','Rendered section did not return a verifiable successful response.');
    await chrome.scripting.executeScript({target:{tabId:tabID},files:['section-extractor.js']});
    const result=await chrome.tabs.sendMessage(tabID,{type:'docsync:extract-section',url:job.url,final_url:final,root,discover:section.discover,selector:selected?.selector}) as ExtractionResult;
    const after=(await chrome.scripting.executeScript({target:{tabId:tabID},func:()=>location.href}))[0]?.result;
    if(typeof after!=='string' || !withinSection(root,after) || sectionURL(after)!==final) return fail('unexpected_document','Rendered page changed during extraction.');
    return {...result,diagnostics:[`navigation_http_status:${actual}`,'navigation_boundary:tab_scoped_section',...(result.diagnostics || [])]};
  }catch{return fail(signal.aborted?'timeout':'navigation_failed',signal.aborted?'Section acquisition was cancelled.':'Chrome could not complete the rendered section capture.');}
  finally{signal.removeEventListener('abort',abort);chrome.webRequest.onHeadersReceived.removeListener(headers);chrome.webRequest.onErrorOccurred.removeListener(failed);chrome.webNavigation.onErrorOccurred.removeListener(navigationFailed);await cleanupSectionTab();}
}
