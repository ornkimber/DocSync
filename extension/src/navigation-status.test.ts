import {describe,it,expect} from 'vitest';
import {assessNavigationResponse} from './navigation-status';

const url='https://source.android.com/docs/core/architecture';
describe('publisher service-worker response status evidence',()=>{
  it('accepts explicit200 from Navigation Timing only when webRequest did not observe a response',()=>{
    expect(assessNavigationResponse(url,undefined,{url,response_status:200})).toMatchObject({ok:true,status:200,source:'navigation_timing'});
  });
  it('rejects429 from a service-worker delivered response even with an ordinary article body',()=>{
    expect(assessNavigationResponse(url,undefined,{url,response_status:429})).toMatchObject({ok:false,status:429,error_code:'rate_limited',source:'navigation_timing'});
  });
  it.each([401,403,429])('never overrides observed restriction status%s with a fallback200',status=>{
    expect(assessNavigationResponse(url,status,{url,response_status:200})).toMatchObject({ok:false,status,source:'web_request'});
  });
  it.each([0,undefined,NaN,'200',206,500])('fails closed for absent, invalid or incomplete response status%s',response_status=>{
    expect(assessNavigationResponse(url,undefined,{url,response_status}).ok).toBe(false);
  });
  it.each([url+'?hl=en','https://source.android.com/docs/security/overview','https://example.org/docs/core/architecture'])('rejects fallback evidence from changedURL%s',actual=>{
    expect(assessNavigationResponse(url,undefined,{url:actual,response_status:200}).ok).toBe(false);
  });
});
