export interface PublicRequestInit extends RequestInit {targetAddressSpace:'public'}

// Browsers can silently ignore unknown RequestInit fields. Require the native
// Request API to expose the recognized public address space before any fetch.
export function supportsPublicNetworkRequests(url:string):boolean {
  try{
    const request=new Request(url,{targetAddressSpace:'public'} as PublicRequestInit);
    return (request as Request & {targetAddressSpace?:string}).targetAddressSpace==='public';
  }catch{return false;}
}
