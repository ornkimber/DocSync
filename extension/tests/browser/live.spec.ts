import {test,expect} from '@playwright/test';
import {mkdir,writeFile} from 'node:fs/promises';
import {launchExtension,extractInExtension} from './helpers';

test('live public AOSP documents execute through actual extension Defuddle',async()=>{
  test.skip(process.env.DOCSYNC_LIVE!=='1','Set DOCSYNC_LIVE=1 to authorize the small explicit public-page sample.');
  const {context,worker}=await launchExtension();
  const report:unknown[]=[];
  try {
    for(const url of ['https://source.android.com/docs/core/architecture','https://source.android.com/docs/compatibility/overview','https://source.android.com/docs/security/overview','https://source.android.com/docs/setup/download']){
      const result=await extractInExtension(context,worker,url);
      report.push({url,ok:result.ok,title:result.title,metrics:result.metrics,diagnostics:result.diagnostics,error_code:result.error_code,error:result.error});
      expect(result.ok,JSON.stringify(report.at(-1))).toBe(true);
      expect(result.markdown?.length).toBeGreaterThan(500);
      await new Promise(resolve=>setTimeout(resolve,10000));
    }
  } finally {await mkdir('test-results',{recursive:true});await writeFile('test-results/live-extraction-report.json',JSON.stringify(report,null,2));await context.close();}
});
