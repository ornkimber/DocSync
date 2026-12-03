import {test,expect,type BrowserContext} from '@playwright/test';
import {createServer} from 'node:http';
import {once} from 'node:events';
import type {AddressInfo} from 'node:net';
import {writeFile} from 'node:fs/promises';
import {launchExtension} from './helpers';

test('public address-space requests cannot reach a newly owned loopback fixture',async()=>{
  const requests:string[]=[];
  const server=createServer((request,response)=>{requests.push(request.url || '');response.writeHead(200,{'content-type':'text/plain','access-control-allow-origin':'*'});response.end('owned-loopback-fixture');});
  server.listen(0,'127.0.0.1');await once(server,'listening');
  const address=server.address() as AddressInfo;
  // This test-only copy grants only our loopback fixture so the negative
  // control tests address-space enforcement independently of source/grant
  // validation. Production never grants or accepts loopback origins.
  let context:BrowserContext|undefined;
  try{
    const launched=await launchExtension({rendered:false,testOrigins:['http://127.0.0.1/*'],testConnectSources:[`http://127.0.0.1:${address.port}`]});context=launched.context;const worker=launched.worker;
    const baseline=await worker.evaluate(async url=>{
      try{const response=await fetch(url,{credentials:'omit',cache:'no-store',signal:AbortSignal.timeout(5000)});return {received:true,status:response.status,text:await response.text()};}
      catch(error){return {received:false,error:error instanceof Error?error.name:'unknown'};}
    },`http://127.0.0.1:${address.port}/baseline`);
    await writeFile('test-results/public-network-boundary.json',JSON.stringify({baseline,requests},null,2));
    expect(baseline,'Baseline must reach the owned fixture to isolate address-space enforcement.').toEqual({received:true,status:200,text:'owned-loopback-fixture'});
    const restricted=await worker.evaluate(async url=>{
      try{const response=await fetch(url,{credentials:'omit',cache:'no-store',signal:AbortSignal.timeout(5000),targetAddressSpace:'public'} as RequestInit & {targetAddressSpace:'public'});return {received:true,status:response.status};}
      catch(error){return {received:false,error:error instanceof Error?error.name:'unknown'};}
    },`http://127.0.0.1:${address.port}/public-only`);
    await writeFile('test-results/public-network-boundary.json',JSON.stringify({baseline,restricted,requests},null,2));
    expect(restricted.received).toBe(false);
    expect(requests.filter(path=>path==='/public-only')).toEqual([]);
    expect(requests).toContain('/baseline');
  }finally{await context?.close();server.closeAllConnections();await new Promise<void>(resolve=>server.close(()=>resolve()));}
});
