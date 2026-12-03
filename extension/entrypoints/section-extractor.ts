import {extractDocument,failure} from '../src/extract';
import {sectionURL,withinSection,collectSectionLinks,navigationRegion} from '../src/section-policy';
import {privateSafeRenderedDocument} from '../src/rendered-privacy';

export default defineUnlistedScript(()=>{
  chrome.runtime.onMessage.addListener((message,sender,respond)=>{
    if(sender.id!==chrome.runtime.id || message?.type!=='docsync:extract-section' || typeof message.url!=='string' || typeof message.root!=='string') return;
    (async()=>{
      const start=Date.now();let previous='';let stable=0;let ready=false;
      const selector=typeof message.selector==='string' && message.selector.length<=2000?message.selector:undefined;
      const expectedFinal=sectionURL(typeof message.final_url==='string'?message.final_url:message.url);
      while(Date.now()-start<15000){
        if(!withinSection(message.root,location.href) || sectionURL(location.href)!==expectedFinal) return respond(failure(message.url,'unexpected_document','Rendered page changed after navigation was validated.'));
        const body=document.querySelector('article,main,[role="main"]') || document.body;
        const text=(body?.textContent || '').replace(/\s+/g,' ').trim();
        const title=(document.querySelector('h1')?.textContent || document.title).trim();
        const restricted=/^(?:sign in|log in|authentication required|403|access denied|forbidden|just a moment|checking your browser|verify .*human|captcha)/i.test(title) || !!document.querySelector('input[type="password"]');
        let signature=text;let meaningful=text.length>=200;
        if(message.discover && !restricted){
          try{const {region}=navigationRegion(document,message.root,location.href,selector);signature=collectSectionLinks(region,message.root,location.href).join('\n');meaningful=!!signature;}
          catch(error){signature=error instanceof Error?error.message:'';if(signature.includes('1000')) return respond(failure(message.url,'incomplete',signature));meaningful=signature.startsWith('Several navigation regions') || signature.startsWith('Selected navigation region is article content');}
        }
        if(document.readyState!=='loading' && (meaningful || restricted) && signature===previous){if(!stable) stable=Date.now();if(Date.now()-stable>=1000 && (restricted || Date.now()-start>=2500)){ready=true;break;}}else{previous=signature;stable=0;}
        await new Promise(resolve=>setTimeout(resolve,200));
      }
      if(!ready) return respond(failure(message.url,'incomplete','Rendered document did not become stable.'));
      const final=sectionURL(location.href);
      const title=(document.querySelector('h1')?.textContent || document.title).trim();
      if(document.querySelector('input[type="password"]') || /^(?:sign in|log in|authentication required)/i.test(title)) return respond(failure(message.url,'auth_required','Sign in manually before capturing this section.'));
      if(/^(?:403|access denied|forbidden|just a moment|checking your browser|verify .*human|captcha)/i.test(title)) return respond(failure(message.url,'access_denied','Section is inaccessible or requires a verification challenge.'));
      if(message.discover){
        let selection:ReturnType<typeof navigationRegion>;try{selection=navigationRegion(document,message.root,final,selector);}catch(error){return respond(failure(message.url,'incomplete',error instanceof Error?error.message:'Choose a navigation region.'));}
        const {region,method}=selection;
        const urls=collectSectionLinks(region,message.root,location.href);
        if(!urls.length) return respond(failure(message.url,'incomplete','Selected navigation region contains no permitted documents within this section.'));
        return respond({ok:true,url:message.url,discovered_urls:urls,diagnostics:['discovery:'+method+'_navigation_region','account identity not read']});
      }
      const result=extractDocument(privateSafeRenderedDocument(document,location.href),final,'section');result.url=message.url;
      result.diagnostics=[...(result.diagnostics || []),'acquisition:authorized_rendered_section; Chrome-owned session; account identity not read','privacy: signed/session references, form controls and hidden authentication markup omitted'];respond(result);
    })().catch(()=>respond(failure(message.url,'extraction_failed','Rendered section extraction failed.')));return true;
  });
});
