import { defineConfig } from 'wxt';

export default defineConfig({
  manifest: {
    name: 'DocSync',
    description: 'Synchronize selected documentation locally with anonymous documents or authorized rendered sections in this Chrome profile.',
    version: '0.3.8',
    permissions: ['nativeMessaging', 'alarms', 'offscreen', 'webRequest', 'webNavigation', 'scripting', 'activeTab', 'storage', 'declarativeNetRequest'],
    optional_host_permissions: ['https://*/*'],
    content_security_policy:{extension_pages:"default-src 'none'; script-src 'self'; style-src 'self'; connect-src https:; img-src 'none'; frame-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'"},
    minimum_chrome_version: '120',
    action: { default_title: 'DocSync status' },
  },
});
