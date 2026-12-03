import {collectSectionLinks,explicitSectionMenu,isSectionNavigationRegion} from '../src/section-policy';

export default defineUnlistedScript(()=>{
  chrome.runtime.onMessage.addListener((message,sender,respond)=>{
    if(sender.id!==chrome.runtime.id || message?.type!=='docsync:start-picker' || typeof message.root!=='string' || typeof message.nonce!=='string') return;
    const existing=document.querySelector('[data-docsync-picker]');existing?.remove();
    const banner=document.createElement('div');banner.dataset.docsyncPicker='true';banner.textContent='DocSync: click the sidebar or table of contents. Escape cancels.';
    Object.assign(banner.style,{position:'fixed',top:'0',left:'0',right:'0',zIndex:'2147483647',padding:'12px',background:'#142c45',color:'white',font:'14px sans-serif',pointerEvents:'none'});document.documentElement.append(banner);
    let highlighted:HTMLElement|undefined;let oldOutline='';
    const restore=()=>{if(highlighted) highlighted.style.outline=oldOutline;highlighted=undefined;};
    const candidate=(target:EventTarget|null)=>{
      if(!(target instanceof Element)) return undefined;
      const semantic=target.closest(explicitSectionMenu);if(semantic instanceof HTMLElement && semantic.querySelector('a[href]')) return semantic;
      let current:Element|null=target;while(current && !current.matches('main,article,[role="main"],body,html')){if(current instanceof HTMLElement && isSectionNavigationRegion(current) && current.querySelectorAll('a[href]').length>=2) return current;current=current.parentElement;}
      return undefined;
    };
    const move=(event:MouseEvent)=>{const next=candidate(event.target);if(next===highlighted) return;restore();if(next){highlighted=next;oldOutline=next.style.outline;next.style.outline='3px solid #188ad6';}};
    const cleanup=()=>{restore();banner.remove();document.removeEventListener('mousemove',move,true);document.removeEventListener('click',click,true);document.removeEventListener('keydown',key,true);};
    const pathFor=(element:Element)=>{
      if(element.id && document.querySelectorAll('#'+CSS.escape(element.id)).length===1) return '#'+CSS.escape(element.id);
      const parts:string[]=[];let current:Element|null=element;
      while(current && current!==document.documentElement){const siblings=current.parentElement?Array.from(current.parentElement.children).filter(child=>child.tagName===current!.tagName):[current];parts.unshift(current.tagName.toLowerCase()+':nth-of-type('+(siblings.indexOf(current)+1)+')');current=current.parentElement;}
      return 'html > '+parts.join(' > ');
    };
    const click=(event:MouseEvent)=>{
      event.preventDefault();event.stopImmediatePropagation();const chosen=candidate(event.target);
      if(!chosen){banner.textContent='Choose the sidebar or table of contents. Escape cancels.';return;}
      let linkCount:number;
      try{linkCount=collectSectionLinks(chosen,message.root,location.href).length;}
      catch(error){banner.textContent=error instanceof Error?error.message:'This region cannot be selected.';return;}
      if(!linkCount){banner.textContent='This region has no links inside the section. Choose another menu.';return;}
      const selector=pathFor(chosen);cleanup();
      void chrome.runtime.sendMessage({type:'docsync:section-picked',nonce:message.nonce,root:message.root,selector,label:`${chosen.tagName.toLowerCase()} navigation (${linkCount} links)`,url:location.href});
    };
    const key=(event:KeyboardEvent)=>{if(event.key==='Escape'){event.preventDefault();cleanup();}};
    document.addEventListener('mousemove',move,true);document.addEventListener('click',click,true);document.addEventListener('keydown',key,true);respond({ok:true});
  });
});
