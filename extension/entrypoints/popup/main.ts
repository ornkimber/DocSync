import './style.css';
import {publicOrigin} from '../../src/protocol';
import {sectionRoot} from '../../src/section-policy';
document.querySelector('h1')!.textContent=`DocSync ${chrome.runtime.getManifest().version}`;
async function refresh(){
  const status=await chrome.runtime.sendMessage({type:'docsync:status'}).catch(()=>null);
  document.querySelector('#status')!.textContent=status ? status.message : 'Extension worker unavailable';
  document.querySelector('#url')!.textContent=status?.url || '';
}
async function refreshSources(){
  const response=await chrome.runtime.sendMessage({type:'docsync:sources'}).catch(()=>null);
  const list=document.querySelector('#sources')!;list.replaceChildren();
  document.querySelector('#source-status')!.textContent=response?.error || (response?.sources?.length?'':'No sources configured in the paired application.');
  for(const source of response?.sources || []){
    let origin:string;try{origin=publicOrigin(source.origin);}catch{continue;}
    const row=document.createElement('div');row.className='source';
    const label=document.createElement('span');label.textContent=origin;row.append(label);
    const button=document.createElement('button');button.dataset.origin=origin;button.textContent=source.granted?'Allowed':'Allow source';button.disabled=source.granted;
    button.addEventListener('click',async()=>{
      // Request exactly this validated named origin directly in the user
      // gesture handler. Never request the optional wildcard declaration.
      try{
        const granted=await chrome.permissions.request({origins:[origin+'/*']});
        document.querySelector('#source-status')!.textContent=granted?'Source access allowed.':'Source access was not granted; its work stays pending.';
        await chrome.runtime.sendMessage({type:'docsync:permissions-changed'});await refreshSources();await refresh();
      }catch{document.querySelector('#source-status')!.textContent='Chrome could not grant source access. Try again from the extension popup.';}
    });
    row.append(button);list.append(row);
  }
}
document.querySelector('#reconnect')!.addEventListener('click',async()=>{
  const response=await chrome.runtime.sendMessage({type:'docsync:reconnect'}).catch(()=>null);
  document.querySelector('#status')!.textContent=response?.ok?'Connecting to the DocSync desktop app…':response?.error || 'Could not reconnect. Close and reopen the DocSync popup.';
  if(response?.ok) await refreshSources();
});
void refresh();void refreshSources();setInterval(()=>void refresh(),2000);
const rootInput=document.querySelector<HTMLInputElement>('#section-root')!;
const sectionStatus=document.querySelector('#section-status')!;let sectionEnabled=false;
const sectionButton=document.querySelector<HTMLButtonElement>('#enable-sections')!;
const sectionFeedback=document.querySelector('#section-feedback')!;
let updatingSection=false;
function showSectionSetting(enabled:boolean){
  sectionEnabled=enabled;
  sectionButton.textContent=enabled?'Disable rendered section capture':'Enable rendered section capture';
  sectionButton.setAttribute('aria-pressed',String(enabled));
}
async function refreshSections(){
  const settings=await chrome.runtime.sendMessage({type:'docsync:section-settings',root:rootInput.value}).catch(()=>null);
  if(!settings?.ok){
    sectionFeedback.textContent=settings?.error || 'Close and reopen DocSync in Chrome, then try again.';
    return;
  }
  if(!updatingSection) showSectionSetting(settings.enabled===true);
  document.querySelector('#browser-id')!.textContent='Browser ID: …'+settings.browser_id.slice(-8);
  sectionStatus.textContent=settings?.selection?.label?'Selected: '+settings.selection.label:'Navigation: automatic when unambiguous.';
}
sectionButton.addEventListener('click',async()=>{
  if(updatingSection) return;
  updatingSection=true;
  sectionButton.disabled=true;
  sectionFeedback.textContent='Saving…';
  try{
    const reply=await chrome.runtime.sendMessage({type:'docsync:enable-sections',enabled:!sectionEnabled});
    if(!reply?.ok) throw new Error(reply?.error || 'Chrome could not change the setting. Reopen the DocSync popup and try again.');
    showSectionSetting(reply.enabled===true);
    sectionFeedback.textContent=sectionEnabled?'Section capture is on. Return to the dashboard to preview a section.':'Section capture is off for this Chrome profile.';
  }catch(error){
    sectionFeedback.textContent=error instanceof Error?error.message:'Chrome could not change the setting.';
  }finally{
    updatingSection=false;
    sectionButton.disabled=false;
  }
});
rootInput.addEventListener('change',()=>void refreshSections());
document.querySelector('#choose-navigation')!.addEventListener('click',async()=>{
  try{const root=sectionRoot(rootInput.value);const result=await chrome.runtime.sendMessage({type:'docsync:choose-navigation',root});sectionStatus.textContent=result?.ok?'Click the navigation region on the section page.':result?.error || 'Selection could not start.';if(result?.ok && !document.hasFocus()) window.close();}
  catch{sectionStatus.textContent='Enter a query-free HTTPS section root.';}
});
document.querySelector('#forget-navigation')!.addEventListener('click',async()=>{await chrome.runtime.sendMessage({type:'docsync:forget-section',root:rootInput.value});await refreshSections();});
void (async()=>{const active=(await chrome.tabs.query({active:true,currentWindow:true}))[0];try{if(active?.url) rootInput.value=sectionRoot(active.url);}catch{}await refreshSections();})();
chrome.storage.onChanged.addListener((changes,area)=>{if(area==='local' && Object.keys(changes).some(key=>key.startsWith('section-selection:'))) void refreshSections();});
