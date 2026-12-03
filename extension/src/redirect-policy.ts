import {canonicalURL,DocumentURLPolicyError} from './protocol';

export const MAX_REDIRECTS=3;
export const REDIRECT_STATUSES=new Set([301,302,303,307,308]);
export class RedirectPolicyError extends Error {
  constructor(readonly reason:string,readonly code='unexpected_document'){super(reason);}
}
export function redirectErrorMessage(reason:string):string {
  const messages:Record<string,string>={
    cross_origin:'Publisher moved the document to another site. Review and configure that public document separately.',
    authentication_route:'Publisher redirected to a sign-in or authentication route. Acquisition stopped; review source access.',
    challenge_route:'Publisher redirected to a verification or access-restriction route. Acquisition stopped; review source access.',
    language_changed:'Publisher attempted to change or remove the selected language edition. Configure that edition separately if intended.',
    malformed_location:'Publisher supplied a malformed or ambiguous redirect destination. Review or configure the exact public document URL.',
    redirect_syntax:'The publisher’s redirect had invalid URL syntax or did not use HTTPS.',
    redirect_authority:'The redirect used an unsupported host, credentials, or an explicit port.',
    redirect_path:'The redirect path used encoded characters or ambiguous path segments.',
    redirect_fragment:'The redirect used a page route in the URL fragment that DocSync could not use.',
    redirect_query:'The redirect included unsupported, duplicated, or malformed URL query parameters.',
    unsupported_target:'Publisher supplied a redirect outside the permitted public HTTPS document rules. Review or configure a supported public URL.',
  };
  return messages[reason] || messages.unsupported_target!;
}

// Preserve the wire path (notably a terminal slash) while separately applying
// the same source/selector rules used for configured document identities.
export function redirectTarget(configured:string,current:string,location:string):string {
  if(!location || location.length>2048 || /[,\\\s\x00-\x1f\x7f\u0080-\uffff]/.test(location)) throw new RedirectPolicyError('malformed_location');
  if(location.split(/[?#]/)[0]?.includes('%')) throw new RedirectPolicyError('redirect_path');
  try{
    const candidate=new URL(location,current);
    const endpoint=candidate.pathname.replace(/\/$/,'').split('/').at(-1) || '';
    if(/^(?:login|log-in|log_in|signin|sign-in|sign_in|signon|servicelogin)$/i.test(endpoint)) throw new RedirectPolicyError('authentication_route','auth_required');
    // Reject credentials/explicit ports before URL normalizes their spelling.
    if(/^[A-Za-z][A-Za-z0-9+.-]*:/.test(location)) canonicalURL(location);
    else if(location.startsWith('//')) canonicalURL('https:'+location);
    // Resolve ordinary relative paths first; the resulting public URL still
    // must pass all source rules. Encoded path segments never pass validation.
    const target=candidate;canonicalURL(target.href);
    const original=new URL(configured);const previous=new URL(current);
    if(/^(?:captcha|challenge|challenges|verify|verification|consent|access-denied|forbidden)$/i.test(endpoint)) throw new RedirectPolicyError('challenge_route','access_denied');
    if(target.origin!==original.origin) throw new RedirectPolicyError('cross_origin');
    for(const key of ['hl','lang']){
      const selected=original.searchParams.get(key) ?? previous.searchParams.get(key);
      if(selected!==null && selected.toLowerCase()!==target.searchParams.get(key)?.toLowerCase()) throw new RedirectPolicyError('language_changed');
    }
    target.hash='';return target.href;
  }catch(error){
    if(error instanceof RedirectPolicyError) throw error;
    if(error instanceof DocumentURLPolicyError) throw new RedirectPolicyError('redirect_'+error.rule);
    throw new RedirectPolicyError('unsupported_target');
  }
}
