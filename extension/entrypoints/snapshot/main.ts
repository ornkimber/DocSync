import {extractSnapshot} from '../../src/snapshot';

const nonce=location.hash.slice(1);
chrome.runtime.onMessage.addListener((message,sender,respond)=>{
  if(sender.id!==chrome.runtime.id || sender.tab || message?.type!=='docsync:parse-snapshot' || message.nonce!==nonce) return;
  if(typeof message.html!=='string' || typeof message.url!=='string' || (message.final_url!==undefined && typeof message.final_url!=='string')) return;
  try{respond(extractSnapshot(message.html,message.url,message.final_url));}catch{respond({ok:false,url:message.url,error_code:'extraction_failed',error:'Anonymous snapshot could not be parsed.'});}
});
void chrome.runtime.sendMessage({type:'docsync:snapshot-ready',nonce}).catch(()=>{});
