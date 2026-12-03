import {describe,it,expect} from 'vitest';
import {canonicalURL,publicOrigin,redirectErrorCode,validResponse} from './protocol';
describe('authorization boundary',()=>{
  it('removes fragments while preserving the trailing slash',()=>expect(canonicalURL('https://source.android.com/docs/core/architecture/#intro')).toBe('https://source.android.com/docs/core/architecture/'));
  it.each(['https://evil.example/docs/a','https://source.android.com.evil.test/docs/a','https://source.android.com:443/docs/a','https://user@source.android.com/docs/a','https://source.android.com/docs/../docs/a','https://source.android.com/docs/%61','https://source.android.com/docs/a?authuser=0','http://source.android.com/docs/a','https://source.android.com/docs/a\\b','https://source.android.com/docs//core/a','https://127.0.0.1/a','https://localhost/a','https://docs.local/a','https://docs.example.org/a?','https://docs.example.org/%61','https://docs.example.org/#/article','https://docs.example.org/#%21article'])('rejects %s',url=>expect(()=>canonicalURL(url)).toThrow());
  it('permits named public-looking DNS sources and preserves generic trailing slash',()=>{expect(canonicalURL('https://docs.example.org/guide/#heading')).toBe('https://docs.example.org/guide/');expect(canonicalURL('https://docs.example.org')).toBe('https://docs.example.org/');expect(publicOrigin('https://docs.example.org')).toBe('https://docs.example.org');});
  it('preserves bounded public wiki page selectors',()=>expect(canonicalURL('https://docs.example.org/wiki?title=Namespace:Page&version=v2#intro')).toBe('https://docs.example.org/wiki?title=Namespace:Page&version=v2'));
  it.each(['https://docs.example.org/wiki?token=secret','https://docs.example.org/wiki?id=a&id=b','https://docs.example.org/wiki?title=a%20b','https://docs.example.org/wiki?page=../secret','https://docs.example.org/wiki?lang=','https://home.arpa/docs','https://a.home.arpa/docs','https://0x7f.0x0.0x0.0x1/docs'])('rejects unsafe selectors/network names%s',url=>expect(()=>canonicalURL(url)).toThrow());
  it('accepts only bounded named source-origin responses',()=>{expect(validResponse({v:1,id:'a',type:'sources',origins:['https://docs.example.org']})).toBe(true);expect(validResponse({v:1,id:'a',type:'sources',origins:['https://*']})).toBe(false);});
  it('accepts an optional explicitly typed locale capability from new servers',()=>{
    for(const capability of [undefined,false,true]) expect(validResponse({v:1,id:'a',type:'sources',origins:['https://source.android.com'],supports_aosp_locales:capability})).toBe(true);
    for(const capability of ['true',1,null]) expect(validResponse({v:1,id:'a',type:'sources',origins:['https://source.android.com'],supports_aosp_locales:capability})).toBe(false);
  });
  it('rejects malformed replies and versions',()=>{expect(validResponse({v:2,id:'a',type:'idle'})).toBe(false);expect(validResponse({v:1,id:'a',type:'job'})).toBe(false);});
  it('rejects localized redirects without falsely reporting authentication',()=>{
    const localized='https://source.android.com/docs/core/architecture?hl=zh-cn';
    expect(canonicalURL(localized)).toBe(localized);
    expect(redirectErrorCode(localized)).toBe('unexpected_document');
  });
  it('preserves explicit AOSP locale case as a distinct document identity',()=>expect(canonicalURL('https://source.android.com/docs/core/architecture/?hl=zh-Hant-TW#intro')).toBe('https://source.android.com/docs/core/architecture/?hl=zh-Hant-TW'));
  it.each(['hl=zh-%43N','HL=zh-cn','hl=zh-cn&hl=en','hl=zh-cn&authuser=0','hl='])('rejects malformed or unsafe selectors%s',query=>expect(()=>canonicalURL('https://source.android.com/docs/core/architecture?'+query)).toThrow());
  it('still stops redirects outside the public source',()=>expect(redirectErrorCode('https://identity.example.org/ServiceLogin')).toBe('auth_required'));
});
