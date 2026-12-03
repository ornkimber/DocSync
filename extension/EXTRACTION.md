# DocSync 0.3.1 browser acquisition

## Authorized rendered sections

Section mode is explicitly enabled in the extension popup. The desktop application owns labeled collections, approved roots, preview/approval, schedules and account separation. Chrome owns the user's existing sign-in; the extension never reads cookies, credentials or account identity. A stable random installation UUID is stored in Chrome-local extension storage and shown by its suffix in the popup. It binds work to the selected Chrome installation, not to a detected account. Switching accounts in that profile requires operator care and separately labeled collections.

The native `sources` response must advertise `supports_sections: true` before the extension sends `browser_id`; it advertises `supports_sections: true` on polls only when local section capture is enabled. Older strict native hosts receive neither new field. A section job contains `section: {root, discover}`. Discovery returns only bounded `discovered_urls` plus diagnostics; it does not create a root article revision. Individual jobs remain anonymous and never fall back into this mode.

Each rendered job opens its own inactive blank tab, installs session-scoped Declarative Net Request rules, then navigates. Top-level document requests are restricted to the same HTTPS origin and the root's path boundary; subframes are blocked. A conventional `index.html` or `index.htm` root uses its parent directory. Navigation outside the section, unsupported query changes, sign-in/challenge/logout endpoints, credential/port/encoded redirect targets, known file attachments and attachment response headers are blocked before the next document request or download. Publisher scripts, styles and API requests still use Chrome's ordinary rendering/network behavior; these are not a sandbox for publisher code. No existing tab is used for acquisition. The user-triggered navigation picker alone inspects the explicitly chosen current section page.

Rules must install successfully before contact. The implementation splits endpoint rules to satisfy Chrome's compiled RE2 memory limit. Session rules and owned-tab bookkeeping survive worker suspension and are removed after closing the acquisition tab on completion/recovery. The manifest minimum remains Chrome 120 for compatibility with existing anonymous installations; rendered mode additionally needs DNR response-header conditions (Chrome 128+) and passes actual rule installation as its runtime capability gate. Tested versions belong in the verification results; this is not a claim that every older version has been tested.

The extension automatically chooses one unambiguous semantic navigation region with in-scope document links. When a single nested navigation tree is present among flat menus, automatic selection prefers the tree. Links already in the rendered menu count even inside collapsed branches. The preview opens only the root page. Multiple plausible trees or no region require **Choose navigation region**. The visual picker highlights a menu, and a click selects it without following a link. Escape cancels. The picker excludes article card grids. A saved article-content selection must be replaced or cleared with **Forget navigation region** before retrying. The selection is stored by exact root in extension-local storage. Off-site and out-of-scope URLs, downloads, common binary assets, and account-action endpoints are excluded. Empty or over-1000 results fail rather than silently replacing membership with a partial list.

Discovery waits for navigation URLs to appear and stabilize. Article capture waits for meaningful rendered text or an explicit restriction, with bounded settling and a 15-second readiness limit. The final validated URL is fenced throughout extraction, including SPA history changes. HTTP 401/403/429 and unverifiable responses fail before persistence. Chrome's navigation timing is used only when an observed HTTP status is absent.

Rendered HTML is cloned and sanitized before Defuddle and metadata collection: forms, controls, hidden authentication markup and recognizable credential-bearing link/image references are removed. Synthetic regression canaries cover HttpOnly session cookies, signed URLs and hidden form values. This is conservative URL-key sanitization, not general sensitive-content detection; authorized documentation text itself is retained. No raw page markup or cookies are sent through Native Messaging. Private-network hostname validation remains in effect, but browser tab navigation does not expose Fetch's `targetAddressSpace` option; ordinary publisher subresource behavior follows Chrome's security model.

## Individual anonymous snapshots

An individual acquisition, including AOSP, starts with an anonymous `fetch` of the leased URL: `credentials: omit`, `redirect: manual`, `referrerPolicy: no-referrer`, `cache: no-store`, and `targetAddressSpace: public`. At most three validated same-origin publisher redirects may be followed through separate requests with these same protections. HTTP 401/403/429 stop or defer work through the native application. Only a complete HTTP 200 HTML/XHTML response is accepted. The decoded body is limited to 8 MiB and the complete job to 45 seconds. Unsupported encodings, partial responses and oversized documents fail visibly.

Redirect handling uses a read-only `webRequest` observer scoped to the current exact fetch URL. It correlates the extension initiator, worker tab ID, GET method, request type and request ID before reading a 3xx response's Location. The listener is removed after the request. It does not read request headers, use `extraHeaders`, modify traffic or observe ordinary tab responses. Chrome's manual-fetch response remains opaque; missing/ambiguous observations fail closed. Only 301, 302, 303, 307 and 308 are supported. Relative destinations resolve against the current actual address; raw encoded paths are rejected before URL normalization. Every destination must pass the source URL rules before a request is sent. Cross-origin moves, recognizable sign-in/challenge endpoints, invalid selectors, loops and excessive chains stop with specific non-sensitive errors. Public topic directories such as `/docs/authentication/overview` remain eligible.

The configured URL remains the Native Messaging result and SQLite document identity. The final actual address, including its trailing slash, is used for publisher canonical checks, Defuddle and relative link/asset resolution. Redirects neither discover new jobs nor alter configured membership. Diagnostics retain hop count, fixed rejection reasons and validated language selectors; raw Location values and unvalidated destinations are never logged.

The fetched HTML is parsed in a packaged MV3 offscreen document using reason `DOM_PARSER`. Its additional CSP blocks network connections, images, frames, media, objects, inline scripts, forms and base-URL changes. Publisher DOM is never inserted into the active extension document. Scripts, styles, embedded frames, event handlers and unsafe URL attributes are removed before Defuddle. No ordinary browser tab or signed-in DOM is read. The offscreen document closes after processing, disconnection and worker restart. SQLite and job recovery remain owned by Go.

This mode preserves server-supplied documentation; it does not execute publisher JavaScript or reproduce layout from publisher CSS. JavaScript-only shells fail as `incomplete`, rather than replacing a valid document. Static hidden/tabbed content may be included. Images and attachments remain remote references with explicit diagnostics; offline media is not promised. There is no automatic authenticated or rendered fallback.

## Source grants and identity

The production manifest is named `DocSync`. It uses `nativeMessaging`, `alarms`, `offscreen`, read-only `webRequest`, `webNavigation`, `scripting`, `activeTab`, `storage` and `declarativeNetRequest`. There are no mandatory website grants, cookie permission or `webRequestBlocking`. Optional HTTPS host access is requested for one configured named origin per user click; the wildcard is never requested at runtime. Even AOSP requires a named grant. Section mode uses the extra browser capabilities only after the user enables that mode.

The extension obtains configured origins through native protocol `sources`, checks Chrome grants with `permissions.contains`, and advertises the granted configured origins with every `poll`. An empty list means no document dispatch. The popup accepts only validated configured origins and uses a direct user-gesture `permissions.request`. Control messages are accepted only from the exact packaged popup URL, whether shown as a popup or an extension tab.

The popup displays its running manifest version, for example `DocSync 0.2.2`, so users with multiple Chrome profiles can verify which extension was reloaded. Localized AOSP support is negotiated: `sources` must explicitly advertise `supports_aosp_locales: true` before this extension includes the same flag in `poll`. The field is omitted for older servers, preserving their strict protocol compatibility. Reconnection clears the cached capability.

Every source uses the same HTTPS URL validation. Trailing slashes are preserved. Ordinary anchors are removed, and section roots contain no query or fragment. URL credentials, local names, IP literals and ambiguous paths are rejected.

Generic wiki selectors are restricted to the distinct keys `title`, `id`, `page`, `topic`, `version`, `lang`, `hl`, with one nonempty ASCII value matching `[A-Za-z0-9][A-Za-z0-9._:-]{0,199}`. Key order and value case are preserved. Unknown/duplicate keys, percent encoding, spaces, plus signs and an empty query are rejected. A publisher canonical URL must agree with the validated resolved address, subject only to the localized AOSP exception below. An explicitly selected generic `lang` value must survive redirects unchanged.

Chrome supplies its normal language preference. Language selectors such as `hl` and `lang` follow the same rules for every publisher. The original lease remains the result identity even when a redirect selects a language. A canonical tag can identify the same article without its language selector.

Hostname validation alone is not a DNS-rebinding guarantee. Before fetching, the extension requires Chrome's native `Request` API to recognize and expose `targetAddressSpace: public`; unsupported browsers receive an actionable `unsupported_browser` error with no request sent. The option is then supplied on every acquisition. No local-network permissions are requested. The browser suite includes a separately scoped, newly owned loopback server negative control, independent of source validation; exact verified behavior and browser version belong in the QA report. No page-body content or source credentials appear in diagnostic logs.

The negative control passed on cached Chromium build 1254 through Playwright 1.65.2: a baseline request reached the owned server, while the public-address request failed before its handler. Only the temporary test extension copy allowed that exact loopback connection in its host grant/CSP; production policy and Chrome networking settings were unchanged. This establishes the observed loopback boundary in that browser, not every future browser or proxy/DNS topology.

## Extraction and fidelity

Defuddle 0.19.13 supplies extraction and Markdown conversion, with asynchronous external extraction disabled. Generic pages use semantic `article`, `main` or `[role=main]` where available. Substantial titled HTML with paragraphs/code/tables can use Defuddle's automatic selection when landmarks are absent. Empty, login, access-denied and challenge pages fail. Guards reject major text shrinkage and lost code blocks, tables, images, nested headings, list items or admonitions.

The isolated AOSP profile requires `.devsite-article-body`. In the deterministic technical fixture, pinned Defuddle defaults removed 2 of 5 list items and both admonitions. Selecting the validated article and disabling `removeExactSelectors` preserved them; no custom Markdown converter was introduced. AOSP title extraction also removes nested Devsite collection controls from a heading clone. Generic pages do not use AOSP selectors.

All snapshots record acquisition mode and limitations. Inline SVG/canvas, interactive media, tabbed content, metadata truncation and remote assets are explicit diagnostics. These checks favor rejection over silently replacing important content.

## Retained rendered extraction tests

`entrypoints/extractor.ts` and the original Navigation Timing helper remain for the earlier AOSP fidelity suite. Production rendered sections use `section-client.ts` and `section-extractor.ts`, which enforce root scope, response status, DOM readiness, URL fencing and privacy sanitization. Browser tests use temporary copied extensions in isolated profiles.

An iframe `credentialless` proposal is not shipped. Ambient-storage isolation alone would not establish the leased URL/status or block redirects and authentication/navigation transitions before publisher scripts run. Frame restrictions must be honored, and cross-origin DOM capture would require additional scoped capabilities and negative-control tests. Current snapshot CSP intentionally forbids frames.

## Verification

From `extension/`:

```powershell
npm ci
npm run typecheck
npm test
npm run build
npx playwright install chromium
npm run test:browser
```

The fixture browser suite includes both retained rendered fidelity and production snapshot CSP tests. Each uses an isolated temporary profile and copied extension with a distinct unpacked ID, preventing attachment to a user's native-host pairing. Rendered fixture navigation waits for Playwright attachment before the first HTTP request. The snapshot test asserts no publisher execution or remote subresource request, as well as the production permission manifest.

The Chinese-locale and redirect fixtures bundle the unchanged production fetch module into a temporary test-only worker harness. They check the language-negotiated control, browser-driven language negotiation for the bare URL, publisher locale selection, explicit locale case normalization, redirect status variants, final slash/link bases, public authentication-topic documents, restriction responses after a hop, and zero requests to rejected destinations. Intercepted AOSP responses are deterministic fixtures; no live publisher or existing browser profile is used. Sanitized observations are written to `test-results/aosp-language.json` and `test-results/redirect-policy.json`.

Version 0.2.2 passed type checking, 137 Vitest tests and all six Playwright browser fixtures using Chromium 158.0.8127.18 (cached build 1254). The observer accepts a correlated redirect header delivered before or after the Fetch promise resolves. A missing header times out within one second or when the job is cancelled. Successful HTTP 200 responses incur no header wait. [Verification details](../TESTING.md)

The repository native integration runner exercises actual Native Messaging, origin grants, anonymous fetch, cookie/credential omission, SQLite and managed exports. Only public AOSP is used live. Set `$env:DOCSYNC_LIVE = '1'` and run `npm run test:live` for the separate rendered AOSP fidelity suite; it does not establish production snapshot support for JavaScript-only sites. Exact executed results and browser-version deviations are recorded by the lead/QA reports.

Useful references: [WXT testing](https://wxt.dev/guide/essentials/e2e-testing), [Playwright extension support](https://playwright.dev/docs/chrome-extensions), [Defuddle](https://github.com/kepano/defuddle), [Chrome offscreen documents](https://developer.chrome.com/docs/extensions/reference/api/offscreen).
