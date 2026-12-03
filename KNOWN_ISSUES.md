# Candidate limitations and deferred work

This is a Windows-first initial candidate, not a signed or packaged general release. Consult `TESTING.md` and `QA_REPORT.md` for the final executed acceptance record.

- Images, diagrams and attachments retain remote URLs and alt text. Exports warn about network dependence; they are not complete offline media copies. Canvas/interactive/embedded content may be unsupported and must be visible in diagnostics.
- A legitimate reduction of more than 50% from an existing document is quarantined. There is no user-facing accept-shrink/review queue yet. Investigate rather than deleting history or bypassing validation.
- Anonymous individual-document requests support up to three verified redirects on the same HTTPS origin. Signed-in sections use rendered browser tabs scoped to the approved site and path. Rendering can load the page’s usual subresources. The public-address-space Fetch setting applies to anonymous requests. Chrome resolves rendered navigations using the operator’s normal network.
- Use section sync for pages that need a session or client-side rendering. A profile binding identifies a Chrome installation. A website account switch within that profile is not detectable generically. Keep separate profiles and collections when capturing different accounts’ content.
- The browser must recognize the public address-space setting for anonymous requests. If the extension reports an unsupported browser, update Chrome and synchronize again.
- All revisions, sync history and logs are retained. Automated retention, log rotation and scheduled backup are deferred; monitor disk use. Use stopped-runtime backups.
- Markdown link rewriting is conservative. Complex reference links, code-containing lines and source-specific heading anchors may remain remote or not resolve identically in every Markdown reader.
- The Windows desktop dashboard registers the native bridge on request. Loading the unpacked extension once in your chosen Chrome window requires a user click. Other supported Chromium browsers use the developer registration scripts. Signed distribution and automatic updates are deferred.
- Tray startup was smoke-tested (one idle working-set sample: 28.7 MB), and both console and Windows GUI builds succeeded. The available window-scoped UI helper could not target the tray-only menu, so menu actions and Quit still need manual desktop verification.
- The environment's Playwright Chromium 1255 installation encountered an active shared-cache lock. Browser tests use the already installed Playwright Chromium 1254 (158.0.8127.18) with Playwright 1.65.2 and record that override. Matching bundled-browser validation remains a follow-up; no browser security setting is disabled.
- The available Node 23.4.0 runs the tests but is outside Vitest's declared engine range. Use the documented Node 22 LTS or 24+ toolchain for development; a clean supported-LTS CI run is still recommended.
- Windows is the release target. Unix socket and headless fallbacks isolate platform code, but other operating systems are not release-tested. On Unix a stale socket after a forced kill requires verifying the daemon is stopped and removing that socket manually.
- The local security boundary excludes malicious processes already running as the same user. Runtime home must be dedicated and local. Dashboard authentication protects against other websites and casual local access, not same-user malware.
- Defuddle upgrades may change Markdown output; pinning and fidelity regressions are required before upgrades. Readiness is bounded rather than a guarantee that every possible dynamic widget has settled.
- Cancellation revokes database acceptance immediately; browser work may continue until its current bounded extraction finishes. No browser is started automatically to drain a queue.

Release review decisions include distribution licensing and signing, text-only offline reading and future asset archival.
