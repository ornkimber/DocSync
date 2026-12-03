import {describe,it,expect} from 'vitest';
import {redirectTarget,RedirectPolicyError,redirectErrorMessage} from './redirect-policy';
const source='https://source.android.com/docs/compatibility/overview';
describe('publisher redirect authorization',()=>{
  it('accepts the observed setup-page language redirect',()=>{
    const setup='https://source.android.com/docs/setup';
    expect(redirectTarget(setup,setup,setup+'?hl=zh-cn')).toBe(setup+'?hl=zh-cn');
  });
  it.each([
    ['/docs/setup?token=fixture-secret','redirect_query'],
    ['/docs/%73etup','redirect_path'],
    ['/docs/setup#/chapter','redirect_fragment'],
    ['https://source.android.com:443/docs/setup','redirect_authority'],
    ['http://source.android.com/docs/setup','redirect_syntax'],
  ])('classifies a rejected destination without including it', (location,reason)=>{
    try{
      redirectTarget(source,source,location);
      throw new Error('Expected rejection');
    }catch(error){
      expect(error).toMatchObject({reason});
      expect(redirectErrorMessage(reason)).not.toContain(location);
    }
  });
  it('resolves relative relocation while preserving the wire slash',()=>expect(redirectTarget(source,source,'./final/')).toBe('https://source.android.com/docs/compatibility/final/'));
  it('allows a bare AOSP document to select its own localized edition',()=>expect(redirectTarget(source,source,'?hl=zh-cn')).toBe(source+'?hl=zh-cn'));
  it('preserves explicitly selected languages exactly across relocation',()=>expect(redirectTarget(source+'?hl=zh-CN',source+'?hl=zh-CN','./final/?hl=zh-CN')).toBe('https://source.android.com/docs/compatibility/final/?hl=zh-CN'));
  it.each(['https://docs.example.org/guide/','https://127.0.0.1/','https://source.android.com:443/docs/a','HTTPS://source.android.com:443/docs/a','https://name:secret@source.android.com/docs/a','//source.android.com:443/docs/a','http://source.android.com/docs/a','javascript:alert(1)','/docs/%61','/docs/a?token=secret','/docs/a?hl=en&hl=zh','/docs/login','/docs/challenge','/docs/a\n','/docs/a,/docs/b',''])('refuses %s',location=>expect(()=>redirectTarget(source,source,location)).toThrow());
  it.each(['?hl=en','./final/'])('never changes or removes an explicit locale: %s',location=>expect(()=>redirectTarget(source+'?hl=zh-CN',source+'?hl=zh-CN',location)).toThrow());
  it('permits AOSP locale case normalization without changing the configured identity',()=>expect(redirectTarget(source+'?hl=zh-CN',source+'?hl=zh-CN','?hl=zh-cn')).toBe(source+'?hl=zh-cn'));
  it.each(['/docs/x/%2e%2e/y','./%2e%2e/y','/docs/%2Fsecret'])('rejects encoded paths before URL normalization: %s',location=>expect(()=>redirectTarget(source,source,location)).toThrow());
  it('allows a publisher to relocate and select a language using the same rules on any origin',()=>expect(redirectTarget(source,source,'/docs/security?hl=zh-cn')).toBe('https://source.android.com/docs/security?hl=zh-cn'));
  it('does not change an established publisher-selected locale on a later hop',()=>expect(()=>redirectTarget(source,source+'?hl=zh-cn','?hl=en')).toThrow());
  it('preserves generic explicitly selected language',()=>expect(()=>redirectTarget('https://docs.example.org/guide?lang=fr','https://docs.example.org/guide?lang=fr','./guide/?lang=en')).toThrow());
  it.each(['/docs/authentication/overview','/docs/oauth2/reference','/docs/verify/overview'])('allows public documentation under an authentication topic: %s',location=>expect(redirectTarget(source,source,location)).toBe('https://source.android.com'+location));
  it('classifies a known sign-in provider without retaining its private continue selector',()=>{
    try{redirectTarget(source,source,'https://accounts.google.com/ServiceLogin?continue=https%3A%2F%2Fsource.android.com%2Fdocs%2Fa');throw new Error('Expected rejection');}
    catch(error){expect(error).toBeInstanceOf(RedirectPolicyError);const rejected=error as RedirectPolicyError;expect(rejected.code).toBe('auth_required');expect(rejected.reason).toBe('authentication_route');expect(redirectErrorMessage(rejected.reason)).not.toContain('continue');}
  });
});
