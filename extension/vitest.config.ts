import {defineConfig} from 'vitest/config';
export default defineConfig({test:{include:['src/**/*.test.ts'],environment:'jsdom',environmentOptions:{jsdom:{url:'https://source.android.com/docs/core/architecture'}}}});
