// @vitest-environment node
import {describe,it,expect,vi,beforeEach} from 'vitest';
import {fetchPublicHTML,MAX_HTML_BYTES} from './public-fetch';
import {supportsPublicNetworkRequests} from './public-network';
import type {RedirectHeaders} from './redirect-observer';
vi.mock('./public-network',()=>({supportsPublicNetworkRequests:vi.fn(()=>true)}));
const url='https://docs.example.org/guide/';
const signal=()=>new AbortController().signal;
describe('anonymous public acquisition',()=>{
  beforeEach(()=>vi.mocked(supportsPublicNetworkRequests).mockReturnValue(true));
  it('omits credentials/referrer/cache and never follows redirects',async()=>{
    const fetcher=vi.fn<typeof fetch>(async()=>new Response('<html><body>Public docs</body></html>',{headers:{'content-type':'text/html'}}));
    expect(await fetchPublicHTML(url,signal(),fetcher)).toMatchObject({ok:true,url,status:200});
    expect(fetcher).toHaveBeenCalledWith(url,expect.objectContaining({credentials:'omit',redirect:'manual',referrerPolicy:'no-referrer',cache:'no-store',targetAddressSpace:'public'}));
    const options=fetcher.mock.calls[0]?.[1] as RequestInit|undefined;expect(options?.headers).toEqual({Accept:'text/html, application/xhtml+xml;q=0.9'});
  });
  it.each([[301,'unexpected_document'],[401,'auth_required'],[403,'access_denied'],[429,'rate_limited'],[206,'unexpected_document']])('rejects HTTP%s',async(status,code)=>{
    const fetcher=vi.fn(async()=>new Response('normal-looking article',{status:Number(status),headers:{'content-type':'text/html'}}));
    expect(await fetchPublicHTML(url,signal(),fetcher)).toMatchObject({ok:false,error_code:code});expect(fetcher).toHaveBeenCalledTimes(1);
  });
  it('rejects JSON despite a200 response',async()=>expect(await fetchPublicHTML(url,signal(),async()=>new Response('{}',{headers:{'content-type':'application/json'}}))).toMatchObject({ok:false,error_code:'unexpected_document'}));
  it('rejects stated oversized documents without consuming them',async()=>expect(await fetchPublicHTML(url,signal(),async()=>new Response('x',{headers:{'content-type':'text/html','content-length':String(MAX_HTML_BYTES+1)}}))).toMatchObject({ok:false,error_code:'incomplete'}));
  it('never fetches private-looking or restricted URLs',async()=>{const fetcher=vi.fn();expect(await fetchPublicHTML('https://127.0.0.1/',signal(),fetcher)).toMatchObject({ok:false,error_code:'unsupported_url'});expect(fetcher).not.toHaveBeenCalled();});
  it('fails with an actionable unsupported-browser error before any network request',async()=>{vi.mocked(supportsPublicNetworkRequests).mockReturnValue(false);const fetcher=vi.fn();expect(await fetchPublicHTML(url,signal(),fetcher)).toMatchObject({ok:false,error_code:'unsupported_browser'});expect(fetcher).not.toHaveBeenCalled();});
  it.each([['https://source.android.com/docs/core/architecture','en'],['https://source.android.com/docs/core/architecture?hl=zh-Hant-TW','zh-Hant-TW']])('does not override the browser language for%s',async(source)=>{
    const fetcher=vi.fn<typeof fetch>(async()=>new Response('<html></html>',{headers:{'content-type':'text/html'}}));
    expect(await fetchPublicHTML(source,signal(),fetcher)).toMatchObject({ok:true,url:source});
    expect(fetcher).toHaveBeenCalledWith(source,expect.objectContaining({headers:{Accept:'text/html, application/xhtml+xml;q=0.9'},credentials:'omit',redirect:'manual'}));
  });
  it('follows a validated same-origin chain manually and preserves configured identity',async()=>{
    const first='https://docs.example.org/guide';const final=first+'/';
    const fetcher=vi.fn<typeof fetch>(async input=>new Response(input===first?'':'<html>article</html>',{status:input===first?302:200,headers:{'content-type':'text/html'}}));
    const close=vi.fn();const observe=(current:string)=>({read:()=>current===first?{status:302,locations:['./guide/'],ambiguous:false}:undefined,close});
    const result=await fetchPublicHTML(first,signal(),fetcher,observe);
    expect(result).toMatchObject({ok:true,url:first,final_url:final,diagnostics:expect.arrayContaining(['redirect_hops:1'])});
    expect(fetcher.mock.calls.map(call=>call[0])).toEqual([first,final]);expect(close).toHaveBeenCalledTimes(2);
    for(const call of fetcher.mock.calls) expect(call[1]).toMatchObject({credentials:'omit',redirect:'manual',targetAddressSpace:'public',referrerPolicy:'no-referrer',cache:'no-store'});
  });
  it.each(['https://other.example.org/article','/login','/challenge','https://127.0.0.1/','/article?token=secret'])('never sends a rejected destination request: %s',async location=>{
    const fetcher=vi.fn<typeof fetch>(async()=>new Response('',{status:302}));
    const result=await fetchPublicHTML(url,signal(),fetcher,()=>({read:()=>({status:302,locations:[location],ambiguous:false}),close:()=>{}}));
    expect(result.ok).toBe(false);expect(fetcher).toHaveBeenCalledTimes(1);expect(JSON.stringify(result)).not.toContain(location);
  });
  it('stops loops before repeating a request',async()=>{
    const fetcher=vi.fn<typeof fetch>(async()=>new Response('',{status:302}));
    expect(await fetchPublicHTML(url,signal(),fetcher,()=>({read:()=>({status:302,locations:[url],ambiguous:false}),close:()=>{}}))).toMatchObject({ok:false,diagnostics:expect.arrayContaining(['redirect_rejected:loop'])});expect(fetcher).toHaveBeenCalledTimes(1);
  });
  it('limits chains to three followed redirects',async()=>{
    let count=0;const fetcher=vi.fn<typeof fetch>(async()=>{count++;return new Response('',{status:302});});
    const result=await fetchPublicHTML(url,signal(),fetcher,()=>({read:()=>({status:302,locations:['/hop'+count],ambiguous:false}),close:()=>{}}));
    expect(result).toMatchObject({ok:false,diagnostics:expect.arrayContaining(['redirect_hops:3','redirect_rejected:hop_limit'])});expect(fetcher).toHaveBeenCalledTimes(4);
  });
  it.each([undefined,{status:302,locations:[],ambiguous:false},{status:302,locations:['/a','/b'],ambiguous:true},{status:304,locations:['/a'],ambiguous:false}] satisfies (RedirectHeaders|undefined)[])('fails closed without a single supported redirect observation',async observed=>{
    const fetcher=vi.fn<typeof fetch>(async()=>new Response('',{status:302}));expect(await fetchPublicHTML(url,signal(),fetcher,()=>({read:()=>observed,close:()=>{}}))).toMatchObject({ok:false,error_code:'unexpected_document'});expect(fetcher).toHaveBeenCalledTimes(1);
  });
});
