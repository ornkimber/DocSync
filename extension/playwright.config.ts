import {defineConfig} from '@playwright/test';
export default defineConfig({testDir:'./tests/browser',timeout:180000,workers:1,retries:0,reporter:'list',projects:[{name:'fixtures',testMatch:['extraction.spec.ts','snapshot.spec.ts','network.spec.ts','language.spec.ts','redirect.spec.ts','section.spec.ts']},{name:'live',testMatch:'live.spec.ts'}]});
