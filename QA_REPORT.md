# Independent QA report

## Nested sidebar preview (0.3.8)

The saved Android Setup preview contained 10 URLs. The old extension reproduced the same set when the article cards were selected, while explicitly selecting the sidebar found 71. The rebuilt extension found the same 71 URLs automatically and returned an actionable error for the saved article-card selection. The live evidence is in `.runtime/live-sidebar-selection-rJUnQt/results.json` and `.runtime/live-sidebar-fixed-qoTgBt/results.json`.

The Chromium fixture verified that discovery includes nested links already present in a collapsed menu and contacts only the root page during preview. Go tests, Go vet, extension type checking, 157 unit tests, the production build, and all seven Chromium fixtures passed.

## Permanent collection deletion

Go tests and vet passed. The collection tests used a temporary runtime to verify that deletion removes managed exports, rejects a late browser result, and preserves an unrelated note and another collection's work. A cleanup test preserved a file whose ownership could not be verified and retried on startup after the managed file was restored. The deleted YAML collection stayed absent after restart, and explicitly adding a new public page could recreate the desktop's default collection.

The rebuilt dashboard passed the isolated Chromium test. It rejected the wrong collection name, accepted the matching name, removed the selected collection and its queued jobs, and preserved the other fixture collection. Screenshot: `.runtime/dashboard-ui-VVkLpY/delete-collection.png`.

## Collections and completed sync history

The dashboard lists active and stopped collections and offers a separate confirmation before deleting completed sync runs. The Go suite verified rejection without CSRF or confirmation and checked that deletion preserves revision and export bytes, pending jobs, and another collection's runs. Go vet passed. In an isolated Chromium runtime, confirming deletion removed 42 finished fixture runs while retaining the current run and all 42 queued jobs. The operator's data was not used for deletion testing.

## Dashboard workspace and run history

The Windows Go suite and vet passed. Extension type checking, 156 unit tests, the build, and seven isolated Chromium extension fixtures passed. The dashboard regression covers document pages beyond the first page, old runs outside the recent-status window, and pagination scoped to a single run. The rebuilt daemon passed the isolated Chromium dashboard test with 42 fixture pages. The browser exercised sidebar navigation, collection and status filters, pagination, live refresh on the selected page, run details, scheduler pause/resume, and a 390 px layout without document overflow. Screenshots are in `.runtime/dashboard-ui-NOBMq5/`.

The Windows Native Messaging fixture passed section preview, Markdown export, retry of only failed pages, and section restart with the original documents, revisions, and export paths. See `.runtime/qa-section-fixture-1796312627855/results.json`.

## Rendered section navigation failures (0.3.7)

The saved failure for Android's Set feature launch flag values page used the generic navigation error. The saved row contained no underlying Chrome error, so the exact cause of that attempt is unknown. An isolated English Chromium run received HTTP 200 and extracted the page with 0.3.6. A separate Chinese-locale run with 0.3.7 followed a 302 to HTTP 200 and extracted the localized article. Captures are in `.runtime/live-set-values-GYmf2M/` and `.runtime/live-set-values-R6PDCn/`.

The extension now includes Chrome's error identifier in failure messages and routes network failures to the desktop application's existing bounded retry policy. Auth, access, and section-boundary failures keep their existing controls.

The connection-reset fixture returned the Chrome error and the retryable code. The redirect fixtures confirmed blocked destinations received no request. The first browser run timed out on the 429 fixture. The full rerun passed all seven tests, including 429. Go tests, Go vet, 156 Vitest tests, the TypeScript check, and the extension build passed.

## Article structure and callout fidelity (0.3.6)

Replayed seven rendered public Android pages against 0.3.5 and reproduced the reported structure errors. The comparison showed authored list and heading loss during cleanup, generated heading indexes counted as article content, and whitespace-sensitive callout comparisons. The revised extractor classifies heading indexes by markup and link targets, compares the same article through Defuddle, and retries explicitly selected articles without structural standardization when any fidelity check fails.

The 0.3.6 production section extractor ran in disposable Chromium and yielded Markdown for Community, Contribution Dashboard, Release Lifecycle, Report Bugs, Reference, Repo, and Fuzzer Modules. The output includes nested lists on Community and Report Bugs and the notes on Repo. See `.runtime/live-reported-fidelity-42FHBU/results.json` for the test record and adjacent Markdown captures. Go tests, Go vet, extension type checking, 156 Vitest tests, the production extension build, and all seven Playwright fixtures passed.

The isolated Windows Native Messaging fixture also exported two rendered articles and verified that the dashboard retries only failed pages and reuses existing records and exports on restart. See `.runtime/qa-section-fixture-1796307297366/results.json`.

## Section restart and failed-page retry

The Windows Go suite and Go vet passed. The isolated Chromium dashboard fixture failed one article, displayed its URL and error, then retried that article alone through the real native host. The successful article retained its revision and last-success timestamp. The fixture then stopped and restarted the section from the collapsed list. The original collection, document IDs, revisions and Markdown paths were preserved. Artifacts: `.runtime/qa-section-fixture-1796270011212/`.

## Live Android setup extraction (0.3.5)

The 0.3.4 section extractor reproduced the reported text and structure errors on all five live pages in isolated Chromium. The 0.3.5 extractor compares article content after excluding page navigation, recognizes unlabelled heading indexes from their link targets, and preserves linked article headings. The same live probe produced Markdown for Setup, About, Build, Community and Contribute. The Setup capture contains all nine documentation card links. Artifacts: `.runtime/live-setup-fidelity-f9rSP5/results.json` and `.runtime/live-setup-fidelity-dZEOrC/`. The live probe saves extraction results to its ignored test directory.

## Reconnect and preview submission (0.3.3)

The Windows Go suite, Go vet, extension type checking, 148 Vitest tests and seven Chromium fixture tests passed. The native fixture clicked Reconnect in the actual popup, submitted a dashboard preview, discovered two pages, and exported both after approval. The Go setup regression detects a staged older bridge and clears the warning after the newer bridge is staged.

## Popup section capture (0.3.2)

Type checking, 148 Vitest tests and seven Chromium fixture tests passed. The popup regression clicked the section capture button, verified the confirmation, reloaded the popup and verified the saved state before turning it off again. The full native fixture used the real popup and confirmed that the dashboard could preview a section once the setting was enabled.

## Publisher-independent rules (0.3.1)

Go tests, extension type checking, 148 Vitest tests and all seven isolated Chromium fixture tests passed. The browser tests exercise the Android root with an intercepted response and a generic signed-in documentation site. The live test contacted `https://source.android.com/` and received HTTP 200. Discovery reported several eligible navigation regions and requested a manual selection. That run produced no live Android Markdown. Trace: `.runtime/qa-section-live-1796263910383/`.

The packaged 0.3.1 extension and daemon also passed the focused native session fixture. Two rendered articles were exported after approval. Removing the test session paused the source and preserved the export. Restoring the session and using the dashboard's section resume recovered without creating a new revision. Final scans found no canary in 176 SQLite values or three managed/log files. Results: `.runtime/qa-section-fixture-1796263960287/`.

## Rendered section workflow verification

`tests/section-native-e2e.mjs` uses the real extension, Native Messaging host and Go daemon in a disposable Chromium profile. The controlled documentation site requires a synthetic HttpOnly session cookie and renders articles with JavaScript. The successful split-rule run discovered two pages without fetching articles before approval, produced two Markdown files, preserved both initial revisions on an unchanged refresh, advanced only the changed article to revision two, and preserved its export after HTTP 403. The original section results are in `.runtime/qa-section-fixture-1796262725514/results.json`. The live runner begins at `https://source.android.com/` and stops after at most one article.

The fixture includes random session, signed-link and hidden-form canaries. `tests/privacy-scan.py` scans SQLite logical values and exported/logged files without printing canary values; the disposable browser profile is excluded because it legitimately holds the test session. No production profile or authenticated production source is an authorized test target. Native Chrome permission prompts remain a manual check; the isolated positive harness pre-grants only the exact fixture site and the required rendered-capture permissions in its copied manifest.

The focused independent Go section-boundary test passed (`go test ./tests -run TestSectionBoundaryValidatesRootAndDocumentScope -count=1`, 0.054 seconds). It checks root admission, exact origin/path-prefix membership, and rejection of ambiguous roots, private targets, credentials and secret selectors.

The Windows Go suite, Go vet, extension type check and 156 unit tests passed. In the browser suite, six existing cases passed. The new section case verified zero requests to the off-site redirect target but exposed a timeout in reporting Chrome’s rejection. The packaged extension listens for top-level errors on its acquisition tab and classifies the failure. The focused browser rerun passed automatic and selected navigation, rendered extraction and blocked redirects, including external sign-in.

The first actual native run reached the daemon and enabled rendered mode through the real popup, then failed before root navigation because Chrome rejected a section DNR rule. The extension owner identified a combined restriction regex exceeding Chrome's 2 KiB compiled RE2 limit and is splitting that rule. The failure produced zero indexed documents and no source contact, and the temporary native registration was independently confirmed absent. Evidence: `.runtime/qa-section-fixture-1796262449505/`. This is a product integration failure awaiting a verified correction; earlier release evidence does not establish acceptance of the new acquisition mode.

## 0.2.2 redirect regression

The independent Chromium observer probe (`node tests/redirect-observer.mjs`) passed. A manually fetched fixture returned an opaque redirect with no readable Location header. The read-only `webRequest.onBeforeRequest` and `onHeadersReceived` events exposed the same request ID, GET method, `xmlhttprequest` type, tab ID -1 and current-extension initiator; the response event supplied HTTP302 and the expected relative Location. Exactly one request occurred, so the browser did not automatically follow the target. Evidence: `.runtime/qa-redirect-observer-1796254181072/`. This is an all-fixture browser observation test, not a live-site or Native Messaging success claim.

The focused native command is `node tests/native-e2e.mjs --register-test-host --redirect-fixture`. The final build passed all 19 checks in 104.4 seconds on Chromium 158.0.8127.18. A relative redirect ending in a directory slash produced an export with the original identity and working final-directory links. A repeat sync kept revision one. The cross-origin, private-address, login, secret-query, loop and excessive-hop cases stopped before the forbidden hop and preserved the export byte for byte. A subsequent valid redirect recovered without a new revision. The cold test used the production manifest. The positive test granted only the fixture site in the temporary manifest and used byte-identical production JavaScript. The run evidence is in `.runtime/qa-native-fixture-1796255276766/`.

The first native attempt (`.runtime/qa-native-fixture-1796254370255/`, background SHA256 `86ff163744bbc5180cf1afa81aedac35b3ab55231c9f01bd1c128371d56ad78e`) completed the actual redirected acquisition, persisted revision one, and passed final-directory link/source-identity assertions. It then failed the QA request-count assertion because the newly tracked private host also matched the dashboard's HTTP traffic. The trace now counts HTTPS source requests only. This is a corrected harness defect, not a passing complete suite; the temporary native key was independently confirmed absent afterward.

QA identified that the core persists the error message when an acquisition fails. The extension now reports the specific stopping reason in that message. Raw Location values stay out of job errors. The live QA trace records the origin, whether the target matches the configured article, the presence of a query, and a validated language selector.

One browser run on an intermediate build returned an unreadable redirect where the fixture expected a sign-in classification. The final observer handles delivery of a nonblocking header event after Fetch has completed, with a one-second ceiling and immediate cancellation. The final six-test Chromium suite passed in 27.1 seconds. The packaged extension's nine files matched the tested build byte for byte. Its service worker has SHA-256 `dcd7183b14166e51ab12039d78b07700bd753995c343688f947e7c2bedf88755`.

The final live run targeted only the reported AOSP compatibility overview in a fresh English-language Chromium profile. Its single anonymous GET sent `Accept-Language: en`. Chromium returned `net::ERR_PROXY_CONNECTION_FAILED` before receiving an HTTP response. The native test stopped after its 45-second synchronization window. No redirect destination or live Markdown result could be verified here. The temporary Chromium registration was absent after cleanup. The trace is in `.runtime/qa-native-live-1796255397236/`.

## 0.2.1 focused locale regression

The targeted native command is `node tests/native-e2e.mjs --register-test-host --live --live-url=https://source.android.com/docs/compatibility/overview --locale=zh-CN`. It configures only that exact public page and uses a 45-second synchronization bound. It records the actual Accept-Language header and verifies that successful acquisition retains the bare source URL. No TLS, proxy or public-network checks are disabled.

The deterministic check is `node tests/native-e2e.mjs --register-test-host --locale-fixture --locale=zh-CN`. All 13 checks passed with the 0.2.1 artifacts. At the reported compatibility URL, a controlled Chinese-language request produced a redirect. The updated extension requested English, exported Markdown through real Native Messaging and SQLite, and retained one revision on repeat synchronization. The acquisition requests omitted cookies and authorization headers. The run exercised a cold ungranted profile and used exact site access pre-granted in a disposable manifest for the positive case. Evidence is in `.runtime/qa-native-fixture-1796253329562/`.

The live run sent one request for the bare compatibility URL with `Accept-Language: en` and a `zh-CN` browser locale. Chromium reported `net::ERR_PROXY_CONNECTION_FAILED` before any HTTP response. The live document stayed pending with no revision. Evidence is in `.runtime/qa-native-live-1796252966265/`.

## 0.2 public-source verification

Current 0.2 verification: five independent public-source regressions, the existing lifecycle/security regressions, four browser fixtures, and the 25-check public-source native run pass. The bounded live AOSP snapshot rerun was blocked before publisher response by `net::ERR_PROXY_CONNECTION_FAILED`. No unresolved critical product defect was found in the executed scope. Chrome's final native permission approval and manual Load unpacked operation remain explicitly unautomated. The earlier rendered-acquisition evidence is historical below.

## Public-source workflow verification

Independent regressions cover configured-origin discovery, an explicit empty permission list, unconfigured-origin lease refusal, legacy AOSP-only polling, collection-specific additions, persistence when restart configuration omits managed additions, unchanged revision retention, generic provenance, and per-source failure isolation.

Executed: five new public-source regressions pass, covering those cases plus stop/re-enable fencing and retained exports, safe trailing-slash/query identity, and private-target/credential/ambiguous-query rejection. The existing seven independent lifecycle/security tests (including four invalid-extraction subcases) also pass against the changed core.

The native runner now supports `--public` with a deterministic `docs.example.org` document. Its cold profile uses the unchanged production manifest and verifies the named permission control, zero automatic host grants, pending work without attempts, and zero source requests. The positive transport/lifecycle run uses a separate fresh profile with byte-identical production JavaScript and only the two exact fixture origins added to its test-copy manifest. It exercises the dashboard Add document form and repeated acquisition. Chrome's native Allow dialog is not automated or claimed as a pass. No production profile is read or modified. Source request traces record only the presence of Cookie/Authorization headers, never their contents. Dummy cookies, inert scripts and image references test anonymous acquisition and absence of publisher subresource execution.

The first new native attempt exposed the popup control listener rejecting its own popup when opened in an extension tab; the owner now permits only the exact packaged popup URL. The next attempt established that `developerPrivate.addHostPermission` does not grant optional access, and an in-place manifest permission increase disabled the extension. These were test-harness provisioning limits; the runner now uses the explicit cold/positive split above. Its path-derived native host identity matches Chromium's actual unpacked extension ID.

The extension owner executed four current browser fixtures successfully (25.1 seconds), including the production snapshot CSP check and a network-boundary negative control. QA inspected `extension/test-results/public-network-boundary.json`: the baseline reached a newly owned loopback handler with HTTP200; the same request with `targetAddressSpace:'public'` failed with TypeError before reaching the handler. Only the baseline path appears in the server request log. No networking bypass flag or local-network permission was used. The retained rendered tests use a test-only manifest with AOSP/scripting grants and do not represent the new production acquisition mode. The owner reports 71 unit tests, typecheck and production build passing.

The hardened native `--public` run completed all **25 checks in 169.5 seconds** at `.runtime/qa-native-fixture-1796227591298/`. Its background bundle hash matched the hardened production output. QA inspected results, source-request traces and SQLite: AOSP is current at revision two, `docs.example.org/guide/start` is current at revision one in the chosen Reference collection, exactly three revisions exist, and both exports have empty error state. The real dashboard addition survives a daemon restart; repeated generic acquisition remains revision one. All nine captured requests were fetches to the two exact configured URLs with no Cookie or Authorization headers despite seeded dummy cookies. No publisher page, visible parser tab, script beacon or image request appeared. The ordinary restart stage encountered one anonymous navigation failure and recovered on its bounded second attempt without a new revision. HTTP429, invalid extraction, actual Pause, repository regeneration and forced MV3 termination/reconnection also passed. No native-registration cleanup failure was reported.

The lead also executed the corrected dashboard click-through in installed Google Chrome 158.0.8127.37 using an isolated profile. Source review confirms setup does not launch Chrome with a forced profile: it presents the packaged folder and registers the native bridge after authenticated Connect. Actual packaged-extension path identity was independently checked against Chromium's loaded extension ID.

The one bounded live snapshot rerun at `.runtime/qa-native-live-1796227840022/` failed after 99.8 seconds overall (90-second synchronization bound). QA inspected its request trace and final state: all four configured AOSP URLs failed with `net::ERR_PROXY_CONNECTION_FAILED`, no publisher response was received, no document was indexed or replaced, and the jobs remained pending within bounded retries. The trace contains seven attempted fetches, reflecting conservative retries rather than a second suite. No proxy bypass, credential fallback, address-space guard relaxation or additional live origin was attempted. Repeat `node tests/native-e2e.mjs --register-test-host --live` with a working permitted network/proxy to close this release check.

After the completed runs, an independent registry query confirmed the temporary Chromium native-host key was absent. The final native runner also passed `node --check`.

Current release limits: manually verify Chrome Load unpacked and the native Allow prompt; repeat live AOSP snapshot verification after network restoration; verify tray menus/Quit and full installation/upgrades; use a supported Node LTS and the lockfile-matched Playwright browser before distribution. The tested production request path requires native public-address-space enforcement and fails closed on unsupported browsers. Static snapshots intentionally omit publisher scripts, remote media bytes and JavaScript-only content, with diagnostics rather than authenticated rendering fallback.

The previous publisher-service-worker native cases are intentionally removed from the new runner: anonymous background fetches do not render publisher pages. The earlier results remain historical below. Snapshot acquisition must explicitly report its dynamic-content limitation.

## Historical 0.1 findings and verification

| Finding | Impact | Resolution / verification |
| --- | --- | --- |
| Windows device names accepted as collection IDs | `con`, `aux`, `nul`, `com1`, etc. produce invalid managed directories. | Fixed by core owner. Independent `TestUnauthorizedSourcesAndWindowsDeviceDirectoriesRejected` passes. |
| Regex link rewriting changed inline code and prematurely ended four-backtick fences | Export could alter technical examples despite correct stored Markdown. | Fixed by core owner with conservative inline-code handling and actual fence lengths. Independent `TestExportLinkRewritingPreservesCode` passes. |
| IPC ownership hashes Windows runtime path case sensitively | Two daemon processes could own differently cased aliases of one directory; second startup recovers and invalidates first process leases. | Fixed by lead using physical Windows directory identity (volume serial/file index), covering case and junction aliases. Lead reran independent regression with normal user token: passes. |
| Protected ACL applied to arbitrary existing runtime directories | Accidentally choosing an unrelated nonempty directory could change its inherited permissions. | Lead added a dedicated `.docsync-home` marker and refusal of unrecognized nonempty directories. Platform tests for refusal/reuse pass; QA reviewed the fix. |
| Restriction detection based only on DOM/title | A 429/403 response with a normal-looking article body could be accepted despite publisher restriction. | Fixed with a status-only, main-frame `webRequest` observer limited to the owned acquisition tab. The real browser/native HTTP 429 regression passed and retained revision two. |
| Dashboard Pause HTML form fails while authenticated API actions work | The actual browser click leaves daemon `paused=0`; backend-only HTTP tests did not expose this. | Fixed with `Referrer-Policy:same-origin`, preserving strict Origin/CSRF checks and adding an opaque-Origin rejection regression. Full native rerun verified actual Pause, exact loopback Origin, HTTP303, and persisted pause across restart. |
| Initial blank-tab readiness race | Browser extraction tests could inject while an initially complete `about:blank` was still navigating to the configured page. | Production waits for actual expected URL, completed load and no pending navigation. Test helper waits for Playwright to attach before navigating. Both actual extension fixture tests now pass. |
| Devsite title controls included in document metadata | A real exported compatibility title included collections-tooltip UI text. | Source-specific title accessor removes control descendants while preserving inline title markup; exact-title fixture regression passes. Diagnostic live rerun verified clean compatibility title. |
| Publisher service-worker responses invisible to `webRequest` | Architecture/security return HTTP200 but were rejected because no navigation status was observed. | Independently confirmed from sanitized browser response traces. Missing-status-only isolated main-frame navigation timing fallback implemented and reviewed; observed restrictions still win. Actual publisher-worker 200/429/recovery regressions pass, including explicit timing-fallback diagnostics. |

## Executed independent checks

`go test ./tests -count=1 -v` initially passed seven top-level tests (eleven cases including extraction failure subtests):

- Created, unchanged and changed revisions; replayed successful result is idempotent.
- Empty, error-title, unauthorized-URL and suspiciously shrunken extraction preserve prior revision, success/change metadata and export bytes.
- Process reopen fences old leases; pending work and pause persist; cancelled results cannot commit.
- Twenty concurrent manual requests create one run/job; twenty extra polls cannot overlap the active lease.
- Export destination failure leaves committed SQLite revision intact and visible; reconciliation repairs failed and missing outputs.
- Query, credential, port, host-confusion, encoded/dot path and restricted-source rejection.
- Code-preserving relative link export and malformed protocol rejection.

The subsequently added Windows ownership regression failed before the fix, then passed in the lead's normal-user-token rerun of `go test ./internal/ipc ./internal/platform ./tests -count=1`. The restricted tool sandbox itself produced Windows pipe `Access is denied` when testing the intended current-user ACL; the same tests passed outside that restricted token.

The lead's final `go test ./... -count=1` and `go vet ./...` passed for all packages after the corrections.

`node --check tests/native-e2e.mjs` and `node --check tests/bridge-smoke.mjs` passed.

The extension owner reports final TypeScript check, WXT production build and 37/37 Vitest tests passing with pinned Defuddle 0.19.13. Its fixture exposed real Defuddle default losses (three of five list items retained and admonitions dropped); the isolated AOSP option profile retains the tested lists/notes while still using Defuddle conversion. QA reviewed the options and structural guards. The lead executed the actual extension fixture suite: **2/2 passed in 22.7 seconds**, including technical structures/readiness and denial/missing/mismatched-document rejection; the suite passed again after the navigation-status fallback.

`node tests/bridge-smoke.mjs` **passed with the normal Windows user token** in the lead's run (exit 0), and QA independently inspected its database/log artifacts at `.runtime/qa-bridge-1796215188542/`. It exercised the actual host executable, named pipe, daemon, SQLite commit and Markdown export, plus successful-result replay, invalid protocol version, unauthorized extension origin and oversized frame rejection. This is executable stdio/IPC integration, explicitly **not** browser Native Messaging. An earlier restricted-sandbox attempt failed with Windows pipe `Access is denied`; this was an environment-token restriction, not reported as a passing test.

## Browser and Native Messaging acceptance

`tests/native-e2e.mjs` is a reproducible Windows integration runner. It loads the real built extension in an isolated Playwright Chromium profile and uses the real native host executable and daemon. It has no native-API mock. It supports deterministic routed HTML fixtures and `--live` for four explicitly configured public AOSP pages, including command-heavy setup/download instructions.

The runner requires `--register-test-host` for temporary current-user Chromium Native Messaging registration. It refuses to overwrite an existing host key, copies the executable and sidecar into its own `.runtime/` directory, and removes only its own registration in `finally`. It never loads or modifies a production browser profile. Artifacts, screenshots, documents, local tokens and logs remain under ignored `.runtime/`.

Commands (after Go and extension builds and Playwright browser installation):

```powershell
node tests/native-e2e.mjs --register-test-host
node tests/native-e2e.mjs --register-test-host --live
node tests/dashboard-browser.mjs
```

The browser runners accept an optional `DOCSYNC_CHROMIUM_EXECUTABLE` pointing to an explicitly chosen Playwright Chromium executable. They always use a fresh isolated profile, and record the actual browser/driver versions. The native runner copies the unchanged production extension into its test directory to give it a unique unpacked ID and origin.

First actual fixture run used Playwright 1.65.2 with existing bundled Chromium 158.0.8127.18 (revision 1254, explicitly recorded executable override). The requested revision 1255 installer was blocked by a browser-cache directory lock. Artifacts: `.runtime/qa-native-fixture-1796216214400/`.

Nine stages passed: actual browser Native Messaging to SQLite/Markdown, technical export/provenance assertions, dashboard login and screenshot, unauthorized/cross-origin request rejection, actual native protocol-version rejection, unchanged detection, changed revision creation, HTTP 429 cooldown with a healthy-looking body, and denied-page preservation. QA independently inspected the results, screenshot and SQLite: exactly two revisions, successful created/unchanged/changed jobs, failed denied acquisition, and intact revision-two export. The dashboard screenshot is legible, compact and consistent with its observed state.

That first run failed at the actual dashboard Pause form. The corrected **complete fixture rerun passed all 15 stages in 89 seconds** at `.runtime/qa-native-fixture-1796217640462/`. Beyond the earlier stages it verified the real Pause form, durable pending jobs and pause after application restart without a browser, browser reconnection, repository regeneration, and forced MV3 worker termination followed by reconnection and successful work.

QA independently reviewed the final result JSON, sanitized request events, screenshots and SQLite. The actual Pause POST carried the exact loopback Origin and received HTTP303. The screenshot showed Paused and a Resume control. Final database state is current revision two with exactly two revisions; both post-restart and post-worker acquisitions are unchanged, and export state is revision two with no error. The temporary native registration was removed without a cleanup error.

The final expanded deterministic run at `.runtime/qa-native-fixture-1796222262966/` passed **18 stages in 124.7 seconds**, adding actual publisher service-worker HTTP200, HTTP429 and recovery. QA independently inspected response traces and SQLite: the three responses were worker-supplied 200/429/200, the successful acquisition explicitly used native navigation timing, the stored document remained current revision two with exactly two revisions, and export state had no error. The extension fixture suite also passed again after the fallback change (2/2).

The form failure is explained by the [Fetch standard's Origin-header algorithm](https://fetch.spec.whatwg.org/#append-a-request-origin-header): `no-referrer` can serialize the Origin of a navigation POST as `null`, conflicting with strict origin validation. The corrected `same-origin` policy preserves the form request identity without allowing cross-origin controls. The successful rerun captured the correct Origin. The optional focused `dashboard-browser.mjs` runner was prepared but has not been executed separately; full native coverage verified the actual Pause operation.

First live attempt (`.runtime/qa-native-live-1796217403558/`) passed the actual native heartbeat, then stopped with zero indexed documents. The isolated browser's default Chinese locale caused AOSP to redirect to `?hl=zh-cn`, which correctly failed the query-free URL boundary but was misleadingly classified as authentication-required. No restricted portal or credentials were used. That diagnostic was corrected; the native runner selects and records `en-US` as its deterministic test language while retaining the exact URL policy. Live success is **not** claimed from this failed run.

The English-locale live run at `.runtime/qa-native-live-1796217761687/` successfully acquired and exported the actual public compatibility overview through the full browser/native pipeline. QA inspected its Markdown: nested headings, lists, a note, absolute links and image alt/reference are preserved. Architecture and security pages failed the response-status guard, so the three-document suite still failed. Status diagnostics and sanitized navigation response traces were added to distinguish publisher responses from a missing/late browser observation without weakening guards. The metadata title defect found in the successful document was separately fixed.

The diagnostic live run at `.runtime/qa-native-live-1796222000409/` confirmed all three main documents returned HTTP200. Architecture and security were delivered by the publisher service worker (`from_service_worker:true`), while the extension reported `not observed`; compatibility was delivered normally and its title was clean. This was a browser observation gap, not publisher denial. The correction consults native navigation timing only when the status observer has no result, keeps known restrictions authoritative, and leaves publisher service workers enabled. The native runner now fails immediately on terminal failed work and includes controlled publisher-worker HTTP200, HTTP429 and recovery cases.

The corrected **three-page live run passed in 40.8 seconds** at `.runtime/qa-native-live-1796222397357/`. QA independently inspected its response traces, SQLite and dashboard screenshot. All three documents are current at revision one, exactly three revisions exist, and all three exports have no error. Architecture/security record navigation timing as status evidence and were actually served with HTTP200 by the publisher worker; compatibility records the normal response observer. Titles are clean, Markdown contains headings and image references, and the dashboard accurately shows three current documents and completed progress. The fourth configured live test page, `/docs/setup/download`, adds explicit command-fence, Repo-command and admonition assertions.

The final **four-page live run passed in 48.6 seconds** at `.runtime/qa-native-live-1796222562195/`. QA independently inspected results, response traces, database rows, the command-heavy Markdown export and the dashboard screenshot. All four documents are current with clean titles at revision one, exactly four revisions exist, all four jobs succeeded on their first attempt, and all export errors are empty. The setup/download page retained fenced Repo commands, nested list steps, notes, links and its public-key code example. Its actual publisher-worker HTTP200 was verified through navigation timing. The dashboard accurately shows four indexed/current documents and 4/4 completed progress; no temporary-registration cleanup failure was reported.

## Remaining release checks and limits

- Tray startup was observed; a normal-user process snapshot showed 28,672,000 bytes of working set and 0.17 seconds accumulated CPU after an idle test. This is an observation, not a resource benchmark. Tray menus and graceful Quit were not verified; the test process was stopped externally.
- Installation/removal and upgrades outside temporary test registration remain manual verification work.
- Image/diagram bytes remain remote by design; this candidate cannot claim complete offline media fidelity.
- The tested Chromium was an existing Playwright revision1254 cache. Matching revision1255 installation was blocked by a cache lock; repeat with the lockfile-matched browser before broader distribution.
- Development used Node 23.4.0; repeat the build and verification on a supported Node LTS release before distribution. The optional focused dashboard-only runner was not separately executed; actual Pause, API Resume, invalid-CSRF/Origin rejection and Go dashboard checks were covered by the completed suites.

No restricted or authenticated source is an authorized test target. Public access, export/retention licensing and later AI use remain separate considerations.
