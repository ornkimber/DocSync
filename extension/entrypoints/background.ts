import {canonicalURL,publicOrigin,NATIVE_HOST,validResponse,type Job,type Response,type ExtractionResult} from '../src/protocol';
import {fetchPublicHTML} from '../src/public-fetch';
import {acquireSection,cleanupSectionTab,selectionKey} from '../src/section-client';
import {sectionRoot,sectionURL,withinSection} from '../src/section-policy';

export default defineBackground(()=>{
  const clientID=crypto.randomUUID();
  let port:chrome.runtime.Port|null=null;
  let busy=false;let connecting=false;let initialized=false;
  let timer:ReturnType<typeof setTimeout>|undefined;let retryMS=1000;
  let activeRequest:AbortController|undefined;
  let settingsReady:Promise<void>;
  let rendererReady:{nonce:string;resolve:()=>void;reject:(error:Error)=>void}|undefined;
  let sourceOrigins:string[]=[];let sourcesChecked=0;let supportsAOSPLocales=false;let supportsSections=false;let browserID='';let sectionsEnabled=false;
  let status={connected:false,busy:false,message:'Waiting for native application',url:''};
  const pending=new Map<string,{resolve:(r:Response)=>void;reject:(e:Error)=>void;timer:ReturnType<typeof setTimeout>}>();
  const schedule=(ms:number)=>{if(timer) clearTimeout(timer);timer=setTimeout(()=>void tick(),ms);};
  const closeRenderer=async()=>{rendererReady?.reject(new Error('Renderer closed'));rendererReady=undefined;if(await chrome.offscreen.hasDocument()) await chrome.offscreen.closeDocument().catch(()=>{});};
  const disconnected=(connection:chrome.runtime.Port)=>{
    if(port!==connection) return;
    port=null;sourcesChecked=0;supportsAOSPLocales=false;supportsSections=false;status.connected=false;status.message='Native app disconnected; waiting to reconnect';activeRequest?.abort();
    for(const item of pending.values()){clearTimeout(item.timer);item.reject(new Error('Native connection lost'));}pending.clear();
    void closeRenderer();schedule(retryMS);retryMS=Math.min(60000,retryMS*2);
  };
  const request=(type:string,extra:Record<string,unknown>={}):Promise<Response>=>new Promise((resolve,reject)=>{
    if(!port) return reject(new Error('Native application unavailable'));
    const id=crypto.randomUUID();
    const timeout=setTimeout(()=>{pending.delete(id);reject(new Error('Native response timed out'));if(port){const connection=port;connection.disconnect();disconnected(connection);}},15000);
    pending.set(id,{resolve,reject,timer:timeout});
    try{const message={v:1,id,type,client_id:clientID,...(supportsSections && browserID?{browser_id:browserID}:{}),...extra};if(new TextEncoder().encode(JSON.stringify(message)).length>8*1024*1024) throw new Error('Native payload exceeds limit');port.postMessage(message);}
    catch{clearTimeout(timeout);pending.delete(id);reject(new Error('Native request could not be sent'));if(port){const connection=port;connection.disconnect();disconnected(connection);}}
  });
  const connect=()=>{
    if(port || connecting) return;connecting=true;
    try{
      const connection=chrome.runtime.connectNative(NATIVE_HOST);port=connection;
      connection.onMessage.addListener(value=>{
        if(!validResponse(value)){connection.disconnect();disconnected(connection);status.message='Invalid native protocol response';return;}
        const awaiting=pending.get(value.id);if(!awaiting) return;clearTimeout(awaiting.timer);pending.delete(value.id);awaiting.resolve(value);
      });
      connection.onDisconnect.addListener(()=>{
        const error=chrome.runtime.lastError?.message || '';
        disconnected(connection);
        if(/native messaging host.*(?:not found|forbidden)|access.*native messaging/i.test(error)){
          status.message='In the DocSync dashboard, open Set up Chrome and click Connect extension.';
        }
      });
    }catch{status.message='Native host unavailable; install and run DocSync';schedule(retryMS);retryMS=Math.min(60000,retryMS*2);}
    finally{connecting=false;}
  };
  async function sources(force=false){
    if(force || Date.now()-sourcesChecked>30000){
      if(!port) connect();
      const response=await request('sources');
      if(response.type!=='sources') throw new Error(response.error || 'Configured sources are unavailable');
      sourceOrigins=[...new Set(response.origins || [])].filter(origin=>{try{return publicOrigin(origin)===origin;}catch{return false;}});
      supportsAOSPLocales=response.supports_aosp_locales===true;
      supportsSections=response.supports_sections===true;
      sourcesChecked=Date.now();
    }
    return await Promise.all(sourceOrigins.map(async origin=>({origin,granted:await chrome.permissions.contains({origins:[origin+'/*']})})));
  }
  const acquire=async(job:Job):Promise<ExtractionResult>=>{
    if(job.section){
      if(!sectionsEnabled || !supportsSections) return {ok:false,url:job.url,error_code:'unsupported_browser',error:'Enable rendered section capture in this Chrome profile using the DocSync popup.'};
      const controller=new AbortController();activeRequest=controller;const timeout=setTimeout(()=>controller.abort(),Math.min(45000,Math.max(5000,job.timeout_ms)));
      try{return await acquireSection(job,controller.signal);}finally{clearTimeout(timeout);activeRequest=undefined;}
    }
    let expected:string;
    try{expected=canonicalURL(job.url);}catch{return {ok:false,url:job.url,error_code:'unsupported_url',error:'Job URL is not permitted public documentation.'};}
    const origin=new URL(expected).origin;
    if(!await chrome.permissions.contains({origins:[origin+'/*']})) return {ok:false,url:expected,error_code:'unsupported_url',error:'This source has not been granted Chrome access. Open the DocSync popup to allow this named origin.'};
    const deadline=Date.now()+Math.max(5000,Math.min(45000,job.timeout_ms));
    const controller=new AbortController();activeRequest=controller;
    const timeout=setTimeout(()=>controller.abort(),Math.max(1,deadline-Date.now()));
    try{
      const fetched=await fetchPublicHTML(expected,controller.signal);
      if(!fetched.ok || !('html' in fetched)) return fetched;
      if(!await chrome.permissions.contains({origins:[origin+'/*']})) return {ok:false,url:expected,error_code:'unsupported_url',error:'Chrome access to this source was revoked during acquisition.'};
      await closeRenderer();
      const nonce=crypto.randomUUID();
      let readyTimeout:ReturnType<typeof setTimeout>|undefined;
      const ready=new Promise<void>((resolve,reject)=>{
        rendererReady={nonce,resolve,reject};
        readyTimeout=setTimeout(()=>reject(new Error('Snapshot renderer did not become ready')),Math.min(5000,Math.max(1,deadline-Date.now())));
      });
      // Attach a rejection handler immediately, including while createDocument
      // is pending, so disconnect/shutdown cannot cause an unhandled promise.
      void ready.catch(()=>{});
      try{
        await chrome.offscreen.createDocument({url:'snapshot.html#'+nonce,reasons:[chrome.offscreen.Reason.DOM_PARSER],justification:'Parse an anonymous public HTML snapshot locally without executing publisher scripts or loading remote resources.'});
        await ready;
      }finally{if(readyTimeout) clearTimeout(readyTimeout);rendererReady=undefined;}
      if(controller.signal.aborted || Date.now()>=deadline) return {ok:false,url:expected,error_code:'timeout',error:'Anonymous snapshot processing timed out.'};
      let responseTimer:ReturnType<typeof setTimeout>|undefined;
      try{
        const result=await Promise.race([
          chrome.runtime.sendMessage({type:'docsync:parse-snapshot',nonce,url:expected,final_url:fetched.final_url,html:fetched.html}) as Promise<ExtractionResult>,
          new Promise<ExtractionResult>(resolve=>{responseTimer=setTimeout(()=>resolve({ok:false,url:expected,error_code:'timeout',error:'Anonymous snapshot parsing timed out.'}),Math.max(1,deadline-Date.now()));}),
        ]);
        return {...result,diagnostics:[...fetched.diagnostics,...(result.diagnostics || [])]};
      }finally{if(responseTimer) clearTimeout(responseTimer);}
    }catch{return {ok:false,url:expected,error_code:'extraction_failed',error:'Local anonymous snapshot renderer failed; no publisher script or credential fallback was attempted.'};}
    finally{clearTimeout(timeout);activeRequest=undefined;await closeRenderer();}
  };
  async function tick(){
    if(busy || !initialized) return;
    if(!port) connect();if(!port) return;busy=true;
    try{
      const configured=await sources();
      const origins=configured.filter(source=>source.granted).map(source=>source.origin);
      // Old strict hosts must not receive an unknown capability field.
      const response=await request('poll',{origins,...(supportsAOSPLocales?{supports_aosp_locales:true}:{}),...(supportsSections && sectionsEnabled?{supports_sections:true}:{})});status.connected=response.type!=='error';retryMS=1000;
      if(response.type==='job' && response.job){
        status={connected:true,busy:true,message:response.job.section?'Capturing authorized rendered section':'Acquiring anonymous public snapshot',url:response.job.url};
        const heartbeat=setInterval(()=>{void request('heartbeat').catch(()=>{});},10000);
        try{
          let result=await acquire(response.job);
          if(new TextEncoder().encode(JSON.stringify(result)).length>7*1024*1024) result={ok:false,url:response.job.url,error_code:'incomplete',error:'Encoded extraction exceeds the Native Messaging payload limit.'};
          const ack=await request('result',{job_id:response.job.id,lease_token:response.job.lease_token,result});
          status.message=ack.type==='error'?ack.error || 'Result rejected':result.ok?'Anonymous document delivered to local application':result.error || 'Extraction failed';
        }finally{clearInterval(heartbeat);status.busy=false;status.url='';}
      }else status.message=response.type==='error'?response.error || 'Native application error':origins.length?'Connected; waiting for configured public work':'Connected; allow a configured source in this popup to start';
    }catch{status.connected=false;if(port) status.message='Open the DocSync desktop app, then click Reconnect.';}
    finally{busy=false;schedule(port?5000:retryMS);}
  }
  chrome.runtime.onMessage.addListener((message,sender,respond)=>{
    if(sender.id!==chrome.runtime.id) return;
    const senderPage=sender.url?.split('#')[0];
    if(message?.type==='docsync:section-picked' && sender.tab?.id!==undefined){
      void (async()=>{const pending=(await chrome.storage.session.get('docsyncSectionPicker')).docsyncSectionPicker as {tabID:number;root:string;nonce:string}|undefined;
        if(!pending || pending.tabID!==sender.tab!.id || pending.nonce!==message.nonce || pending.root!==message.root || !withinSection(pending.root,sender.url || '') || typeof message.selector!=='string' || message.selector.length>2000) return;
        await chrome.storage.local.set({[selectionKey(pending.root)]:{selector:message.selector,label:typeof message.label==='string'?message.label.slice(0,100):'Selected navigation'}});await chrome.storage.session.remove('docsyncSectionPicker');respond({ok:true});
      })().catch(()=>respond({ok:false}));return true;
    }
    if(message?.type==='docsync:snapshot-ready' && senderPage===chrome.runtime.getURL('snapshot.html') && message.nonce===rendererReady?.nonce){rendererReady?.resolve();respond({ok:true});return;}
    // The popup may be displayed as the browser action or opened explicitly
    // in an extension tab. Publisher content scripts are never controllers.
    if(senderPage!==chrome.runtime.getURL('popup.html')) return;
    if(message?.type==='docsync:section-settings'){
      void settingsReady.then(async()=>{
        let selection:unknown;
        try{const key=selectionKey(message.root);selection=(await chrome.storage.local.get(key))[key];}catch{}
        respond({ok:true,browser_id:browserID,enabled:sectionsEnabled,selection});
      }).catch(()=>respond({ok:false,error:'Chrome could not read the DocSync settings.'}));
      return true;
    }
    if(message?.type==='docsync:enable-sections'){
      void settingsReady.then(async()=>{
        const enabled=message.enabled===true;
        await chrome.storage.local.set({docsyncSectionsEnabled:enabled});
        sectionsEnabled=enabled;
        sourcesChecked=0;
        schedule(0);
        respond({ok:true,enabled});
      }).catch(()=>respond({ok:false,error:'Chrome could not save the section capture setting.'}));
      return true;
    }
    if(message?.type==='docsync:forget-section'){void (async()=>{await chrome.storage.local.remove(selectionKey(message.root));respond({ok:true});})().catch(()=>respond({ok:false,error:'Enter a valid section root.'}));return true;}
    if(message?.type==='docsync:choose-navigation'){
      void (async()=>{
        const root=sectionRoot(message.root);const origin=new URL(root).origin;
        if(!sectionsEnabled) throw new Error('Enable rendered section capture first.');
        if(!await chrome.permissions.contains({origins:[origin+'/*']})) throw new Error('Allow this site under Site access first.');
        const active=(await chrome.tabs.query({active:true,currentWindow:true}))[0];
        let selected=active?.url && withinSection(root,active.url)?active:undefined;
        if(!selected){const matches=(await chrome.tabs.query({url:origin+'/*'})).filter(tab=>tab.url && sectionURL(tab.url)===root);if(matches.length===1) selected=matches[0];}
        if(selected?.id===undefined) throw new Error('Open the selected section root in Chrome, then choose its navigation region.');
        const nonce=crypto.randomUUID();await chrome.storage.session.set({docsyncSectionPicker:{tabID:selected.id,root,nonce}});
        await chrome.scripting.executeScript({target:{tabId:selected.id},files:['section-picker.js']});
        await chrome.tabs.sendMessage(selected.id,{type:'docsync:start-picker',root,nonce});await chrome.tabs.update(selected.id,{active:true});respond({ok:true});
      })().catch(error=>respond({ok:false,error:error instanceof Error?error.message:'Navigation selection failed.'}));return true;
    }
    if(message?.type==='docsync:status'){respond(status);return;}
    if(message?.type==='docsync:reconnect'){
      if(status.busy){respond({ok:false,error:'Wait until this capture finishes, then click Reconnect.'});return;}
      const current=port;
      if(current){current.disconnect();disconnected(current);}
      sourcesChecked=0;
      schedule(0);
      respond({ok:true});
      return;
    }
    if(message?.type==='docsync:sources'){void sources(true).then(value=>respond({sources:value})).catch(()=>respond({sources:[],error:'Run the paired DocSync application to see configured sources.'}));return true;}
    if(message?.type==='docsync:permissions-changed'){sourcesChecked=0;schedule(0);respond({ok:true});}
  });
  chrome.permissions.onAdded.addListener(()=>{sourcesChecked=0;schedule(0);});
  chrome.permissions.onRemoved.addListener(()=>{sourcesChecked=0;schedule(0);});
  chrome.alarms.onAlarm.addListener(alarm=>{if(alarm.name==='docsync-reconnect') void tick();});
  chrome.runtime.onStartup.addListener(()=>void tick());chrome.runtime.onInstalled.addListener(()=>void tick());
  void chrome.alarms.create('docsync-reconnect',{periodInMinutes:0.5});
  settingsReady=(async()=>{
    const settings=await chrome.storage.local.get(['docsyncBrowserID','docsyncSectionsEnabled']);
    browserID=typeof settings.docsyncBrowserID==='string'?settings.docsyncBrowserID:crypto.randomUUID();
    sectionsEnabled=settings.docsyncSectionsEnabled===true;
    await chrome.storage.local.set({docsyncBrowserID:browserID});
  })();
  void settingsReady.then(async()=>{
    await cleanupSectionTab();
    await closeRenderer();
    initialized=true;
    await tick();
  }).catch(()=>{status.message='Chrome could not initialize DocSync. Reload it in Manage extensions.';});
});
