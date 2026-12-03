import {test,expect} from '@playwright/test';
import {readFile,writeFile} from 'node:fs/promises';
import {launchExtension} from './helpers';

test('production snapshot page blocks publisher execution and every remote subresource',async()=>{
  const {context,worker,id}=await launchExtension({rendered:false});
  try{
    const manifest=await worker.evaluate(()=>chrome.runtime.getManifest());
    expect(manifest.name).toBe('DocSync');
    expect(manifest.host_permissions || []).toEqual([]);
    expect(manifest.permissions).toContain('scripting');expect(manifest.permissions).toContain('declarativeNetRequest');expect(manifest.permissions).toContain('webRequest');expect(manifest.permissions).not.toContain('webRequestBlocking');expect(manifest.permissions).not.toContain('cookies');
    const addressSpaceCapability=await worker.evaluate(()=>{
      const probe=(value:string)=>{try{const request=new Request('https://docs.example.org/',{targetAddressSpace:value} as RequestInit & {targetAddressSpace:string});return {accepted:true,exposed:(request as Request & {targetAddressSpace?:string}).targetAddressSpace ?? null};}catch{return {accepted:false,exposed:null};}};
      return {public:probe('public'),private:probe('private'),local:probe('local'),invalid:probe('not-an-address-space')};
    });
    await writeFile('test-results/browser-capabilities.json',JSON.stringify(addressSpaceCapability,null,2));
    console.log('Request.targetAddressSpace constructor capability:',JSON.stringify(addressSpaceCapability));
    const remoteRequests:string[]=[];
    await context.route('https://**/*',route=>{remoteRequests.push(route.request().url());return route.abort();});
    const nonce='snapshot-browser-test';const page=await context.newPage();await page.goto(`chrome-extension://${id}/snapshot.html#${nonce}`);
    const url='https://docs.example.org/guide/';
    const html=(await readFile('tests/fixtures/article.html','utf8')).replace('https://source.android.com/docs/core/architecture',url).replace('class="devsite-article-body"','class="content"')+`<script>globalThis.publisherExecuted=true;fetch('https://docs.example.org/exfiltrate')</script><img src="https://docs.example.org/remote.png" onerror="globalThis.publisherExecuted=true"><iframe src="https://docs.example.org/frame"></iframe><link rel="stylesheet" href="https://docs.example.org/remote.css">`;
    const result=await worker.evaluate(async message=>await chrome.runtime.sendMessage(message),{type:'docsync:parse-snapshot',nonce,url,html});
    expect(result.ok,JSON.stringify({error:result.error})).toBe(true);expect(result.markdown).toContain('return 42;');
    expect(result.diagnostics).toContain('acquisition:anonymous_static_snapshot; credentials omitted; publisher scripts and remote subresources not executed');
    await page.waitForLoadState('networkidle');
    expect(remoteRequests).toEqual([]);
    expect(await page.evaluate(()=>('publisherExecuted' in globalThis))).toBe(false);
    expect(await page.locator('iframe,img,article').count()).toBe(0);
  }finally{await context.close();}
});
