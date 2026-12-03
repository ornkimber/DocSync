import {extractDocument,waitForDocument,failure} from '../src/extract';

export default defineUnlistedScript(()=>{
  chrome.runtime.onMessage.addListener((message,sender,respond)=>{
    if(sender.id!==chrome.runtime.id || message?.type!=='docsync:extract' || typeof message.url!=='string') return;
    (async()=>{
      const ready=await waitForDocument(document,15000);
      const result=extractDocument(document,message.url);
      respond(!ready && result.ok ? failure(message.url,'incomplete','Article did not reach a stable rendered state.') : result);
    })().catch(()=>respond(failure(message.url,'extraction_failed','Unexpected extraction failure.')));
    return true;
  });
});
