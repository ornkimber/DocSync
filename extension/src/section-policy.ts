import {canonicalURL,publicOrigin} from './protocol';

export const MAX_SECTION_LINKS=1000;
export const SECTION_RULE_IDS=[901,902,904,905,...Array.from({length:80},(_,i)=>1000+i)];
export function blockedSectionTarget(input:string):'auth_required'|'access_denied'|'unexpected_document'|undefined {
  try{
    const url=new URL(input);const endpoint=url.pathname.replace(/\/$/,'').split('/').at(-1) || '';
    if(/^(?:login|log-in|signin|sign-in|servicelogin)$/i.test(endpoint)) return 'auth_required';
    if(/^(?:captcha|challenge|verify|verification|consent|access-denied|forbidden)$/i.test(endpoint)) return 'access_denied';
    if(/^(?:logout|log-out|signout|sign-out)$/i.test(endpoint) || /\.(?:pdf|zip|gz|tar|rar|7z|png|jpe?g|gif|svg|webp|ico|mp[34]|webm|woff2?|ttf|css|js|json|xml)$/i.test(endpoint)) return 'unexpected_document';
  }catch{return 'unexpected_document';}
}
export function sectionURL(input:string):string{const url=canonicalURL(input);if(blockedSectionTarget(url)) throw new Error('Not a documentation destination');return url;}
export function sectionRoot(input:string):string {
  if(input.includes('?') || input.includes('#')) throw new Error('Section roots must not contain a query or fragment');
  return sectionURL(input);
}
export function withinSection(root:string,input:string):boolean {
  try{const base=new URL(sectionRoot(root));const target=new URL(sectionURL(input));const prefix=scopePath(base.pathname);return base.origin===target.origin && (prefix==='' || target.pathname===prefix || target.pathname.startsWith(prefix+'/'));}catch{return false;}
}
const scopePath=(pathname:string)=>pathname.replace(/\/index\.html?$/i,'/').replace(/\/$/,'');
export function collectSectionLinks(region:Element,root:string,base:string):string[] {
  const urls=new Set<string>();
  for(const link of region.querySelectorAll('a[href]')){
    if(link.hasAttribute('download')) continue;
    const href=link.getAttribute('href');if(!href) continue;
    try{
      if(href.split(/[?#]/)[0]?.includes('%')) continue;
      if(/^[A-Za-z][A-Za-z0-9+.-]*:/.test(href)) sectionURL(href);else if(href.startsWith('//')) sectionURL('https:'+href);
      const url=sectionURL(new URL(href,base).href);if(withinSection(root,url)) urls.add(url);
    }catch{}
    if(urls.size>MAX_SECTION_LINKS) throw new Error('Navigation contains more than 1000 permitted documents');
  }
  return [...urls];
}
const navigationLandmarks='nav,[role="navigation"],[role="tree"]';
const contentsLandmarks='.toc,.table-of-contents,#toc,[data-toc]';
const articleLandmarks='main,article,[role="main"]';
export const explicitSectionMenu=navigationLandmarks+','+contentsLandmarks+',aside,[role="complementary"]';

export function isSectionNavigationRegion(region:Element):boolean {
  if(region.matches('body,html')) return false;
  if(region.matches(explicitSectionMenu)) return true;
  // An unlabelled sidebar is a valid visual choice. Article cards are not.
  return !region.querySelector(articleLandmarks) &&
    (!region.closest(articleLandmarks) || region.matches('ul,ol'));
}

export function navigationRegion(doc:Document,root:string,base:string,selector?:string):{
  region:Element; method:'selected'|'structured'|'unambiguous';
} {
  if(selector){
    const matches=doc.querySelectorAll(selector);
    if(matches.length!==1) throw new Error('Selected navigation region is missing or ambiguous. Choose it again in the DocSync popup.');
    if(!isSectionNavigationRegion(matches[0]!)) throw new Error('Selected navigation region is article content. In the DocSync popup choose the sidebar or click Forget navigation region, then retry the preview.');
    return {region:matches[0]!,method:'selected'};
  }
  for(const candidates of [navigationLandmarks,contentsLandmarks]){
    const found=[...doc.querySelectorAll(candidates)].filter(region=>collectSectionLinks(region,root,base).some(url=>url!==sectionURL(base)));
    const innermost=found.filter(region=>!found.some(other=>other!==region && region.contains(other)));
    if(innermost.length===1) return {region:innermost[0]!,method:'unambiguous'};
    const trees=innermost.filter(region=>region.matches('[role="tree"]') ||
      [...region.querySelectorAll('li ul,li ol,[role="treeitem"] [role="group"]')]
        .some(branch=>collectSectionLinks(branch,root,base).some(url=>url!==sectionURL(base))));
    if(trees.length===1) return {region:trees[0]!,method:'structured'};
    if(innermost.length>1) throw new Error('Several navigation regions contain section documents. Choose one visually in the DocSync popup, then preview again.');
  }
  throw new Error('No unambiguous section navigation was found. Choose its navigation region visually in the DocSync popup, then preview again.');
}
const escape=(value:string)=>value.replace(/[.*+?^${}()|[\]\\]/g,'\\$&');
export function sectionRules(tabID:number,root:string,jobURL:string):chrome.declarativeNetRequest.Rule[] {
  if(!withinSection(root,jobURL)) throw new Error('Job is outside the approved section');
  const base=new URL(sectionRoot(root));publicOrigin(base.origin);
  const path=scopePath(base.pathname);const query=new URL(jobURL).search;
  // Chrome compiles repeated character ranges into its small DNR regex
  // budget. Match only the known language selector here. Full locale syntax
  // is checked by sectionURL before discovery or persistence.
  const tail=query?escape(query):'(?:\\?(?:hl|lang)=[A-Za-z0-9][A-Za-z0-9._:-]*)?';
  const pattern='^'+escape(base.origin+path)+(path?'(?:/[-A-Za-z0-9._~!$&\x27()*+,;=:@/]*)?':'/[-A-Za-z0-9._~!$&\x27()*+,;=:@/]*')+tail+'$';
  const frames:chrome.declarativeNetRequest.ResourceType[]=['main_frame','sub_frame'] as chrome.declarativeNetRequest.ResourceType[];
  const block='block' as chrome.declarativeNetRequest.RuleActionType;const allow='allow' as chrome.declarativeNetRequest.RuleActionType;
  // Separate short RE2 rules avoid Chrome's 2 KB compiled-regex memory limit.
  const endpoints=['login','log-in','signin','sign-in','servicelogin','logout','log-out','signout','sign-out','captcha','challenge','verify','verification','consent','access-denied','forbidden'];
  const extensions=['pdf','zip','gz','tar','rar','7z','png','jpe?g','gif','svg','webp','ico','mp[34]','webm','woff2?','ttf','css','js','json','xml'];
  const denied=[...endpoints.map(endpoint=>'/'+endpoint+'/?(?:\\?|$)'),...extensions.map(extension=>'\\.'+extension+'(?:\\?|$)')];
  return [
    {id:901,priority:1,action:{type:block},condition:{tabIds:[tabID],resourceTypes:frames,urlFilter:'*'}},
    {id:902,priority:2,action:{type:allow},condition:{tabIds:[tabID],resourceTypes:['main_frame' as chrome.declarativeNetRequest.ResourceType],regexFilter:pattern,isUrlFilterCaseSensitive:true}},
    ...denied.map((pattern,index)=>({id:1000+index,priority:3,action:{type:block},condition:{tabIds:[tabID],resourceTypes:frames,regexFilter:pattern,isUrlFilterCaseSensitive:false}})),
    // These header rules stop redirects before URL normalization can erase
    // credentials or an explicit authority port from the target spelling.
    {id:904,priority:4,action:{type:block},condition:{tabIds:[tabID],resourceTypes:frames,responseHeaders:[{header:'location',values:['*://*@*','//*@*','*://*:*/*','//*:*/*','*%*']}]}},
    {id:905,priority:4,action:{type:block},condition:{tabIds:[tabID],resourceTypes:frames,responseHeaders:[{header:'content-disposition',values:['*attachment*']},{header:'content-type',values:['application/pdf*','application/zip*','application/octet-stream*']}]}},
  ];
}
