# Verification

## Rendered section synchronization

On Windows, run these using an isolated Chromium profile. The native runner registers its own temporary Chromium host and removes it on exit. Run the native cases serially.

```powershell
node tests/section-native-e2e.mjs --register-test-host
node tests/section-native-e2e.mjs --register-test-host --session-only
node tests/section-native-e2e.mjs --register-test-host --section-controls
node tests/section-native-e2e.mjs --register-test-host --live
```

The fixture exercises signed-in preview and approval, rendered Markdown export, unchanged and changed revisions, access denial, session expiry and scoped resume. The live case begins at the public Android documentation root and is limited to one article export. See [QA_REPORT.md](QA_REPORT.md) for recorded results.

## Commands

From PowerShell in the repository root:

```powershell
go test ./... -count=1
go vet ./...
go build -o bin/docsync.exe ./cmd/docsync
go build -o bin/docsync-host.exe ./cmd/docsync-host
cd extension
npm.cmd ci
npm.cmd run typecheck
npm.cmd test
npm.cmd run build
npx.cmd playwright install chromium
npm.cmd run test:browser
# Optional extraction-only live suite; the native live runner below is separate:
$env:DOCSYNC_LIVE = '1'
npm.cmd run test:live
Remove-Item Env:DOCSYNC_LIVE
cd ..
node tests/bridge-smoke.mjs
node tests/native-e2e.mjs --register-test-host
node tests/native-e2e.mjs --register-test-host --live
```

`scripts/check.ps1` combines Go and extension static/unit/build checks. Browser and process integration commands are separate because they launch isolated processes and the full native test explicitly creates a temporary current-user Chromium registry entry. No admin elevation is normally needed. Run native Windows ACL tests in a normal current-user terminal: a restricted development sandbox can yield Access Denied despite the same visible username. Do not weaken the pipe ACL to accommodate a sandbox.

Run `node tests/dashboard-ui.mjs` after building `bin/docsync.exe` to verify the dashboard in an isolated Chromium session. The test creates its own runtime and fixtures, checks filtering, pagination, live refresh, run details, scheduler controls, and mobile layout, and saves screenshots under its ignored runtime directory. Set `DOCSYNC_BIN_DIR` to use a separate build folder or `DOCSYNC_CHROMIUM_EXECUTABLE` to use an existing Chromium executable.

## Publisher redirects (0.2.2)

The independent observer test checks that a real Chromium extension can see the destination of its own HTTP 302 while the Fetch response remains opaque. The native redirect fixture uses the production JavaScript in an isolated browser, with a temporary test-only site grant. It sends acquisition results through the real native host and Windows named pipe. Run native tests one at a time because they register the same temporary Chromium host.

On Windows the Go tests, Go vet, extension type check, 137 unit tests, production build and all six isolated Playwright tests passed. The browser exercised HTTP 301, 302, 303, 307 and 308, a publisher-selected AOSP language, a moved document with relative links and a 429 at the new address. Captured request counts verify that rejected destinations received no request. The observer tests also cover notification arriving after Fetch, missing headers and cancellation. See [the QA report](QA_REPORT.md) for the separate native and live results.

```powershell
node tests/redirect-observer.mjs
node tests/native-e2e.mjs --register-test-host --redirect-fixture
node tests/native-e2e.mjs --register-test-host --live --live-url=https://source.android.com/docs/compatibility/overview --locale=en-US
```

## AOSP locale regression (0.2.1)

The Windows Go suite and vet passed. The extension passed type checking, 87 unit tests and all five isolated browser tests in a single run. In a Chinese-language browser fixture, the original language preference elicited a 302. The rebuilt extension requested English for the bare article and received a 200. An explicitly selected Chinese article retained its localized URL. The extension rejected redirects to a different document or sign-in page.

The one-document live native check used the compatibility URL reported by the user. The request sent `Accept-Language: en` from a Chinese-language browser, and Chromium reported `net::ERR_PROXY_CONNECTION_FAILED` before receiving a publisher response. The isolated native runner and its results are documented in [QA_REPORT.md](QA_REPORT.md).

## Multi-site desktop release (0.2)

Build with `scripts/build.ps1` to place the desktop executable, host and unpacked extension together in `bin`. The standalone dashboard browser test expects this package. All browser tests use isolated profiles.

```powershell
node tests/dashboard-browser.mjs
node tests/native-e2e.mjs --register-test-host --public
```

The Windows Go suite covers the v1 database migration, empty fresh installs, retained revision history, origin-specific cooldowns and permission-aware dispatch. A browser with zero site grants consumes no attempts. The Playwright dashboard run exercised the Chrome pairing instructions and clipboard, request protection, adding and stopping a wiki URL, and Pause and Resume. The executable smoke test passed the complete stdio, named pipe, SQLite and Markdown path. The independent browser-native results and coverage of Chrome's optional site grant are in [QA_REPORT.md](QA_REPORT.md).

The extension passed 71 unit tests and four isolated Chromium tests. A loopback fixture received its baseline request, then saw zero requests from the fetch restricted to a public address space. The multi-site native fixture passed 25 stages, including exporting a non-AOSP document, preserving its revision on repeat synchronization, restart recovery, and checking that synthetic account cookies and publisher subresource requests were absent. The negative grant test used the shipped manifest. The positive run used the shipped JavaScript with exactly two host grants preconfigured in a disposable test manifest. Chrome's native permission confirmation remains a user action. The dashboard also passed in installed Google Chrome 158.0.8127.37 with an isolated profile.

The revised client’s live AOSP run on December 3 stopped before any publisher response. Chromium reported `net::ERR_PROXY_CONNECTION_FAILED` on all four configured pages. None was indexed. The previous live successes below used the original acquisition mode. To repeat the current live check on a working network, run the documented `--register-test-host --live` integration test.

## Original prototype coverage

- Core tests: migrations, exact source policy, created/unchanged/changed revisions, invalid/shrunken extraction preservation, lease expiry and restart, token fencing, duplicate prevention, durable pause/cancel, bounded retry, restriction/rate-limit handling, export interruption and regeneration.
- Dashboard tests: login, cookie authentication, CSRF, Host/Origin and fetch-metadata rejection, escaped operational views and controls.
- IPC/protocol tests: real Windows named-pipe exchange, exclusive listener, Windows path-alias identity, bounded framing, truncated/oversized/malformed messages and unsupported versions.
- Independent tests in `tests/`: public-API regression suite and physical directory alias ownership checks, separately authored from implementation.
- `bridge-smoke.mjs`: actual native executable stdio → named pipe → daemon → SQLite → Markdown, duplicate replay, invalid version, unauthorized extension origin and oversized frame. This alone is **not** proof of Chrome Native Messaging.
- `native-e2e.mjs`: built extension in isolated Playwright Chromium → real Chrome Native Messaging → bridge → daemon → SQLite and exports. Deterministic rendered AOSP-URL fixtures test content changes, access-denied protection, dashboard login, restart/pause, browser reconnection, repository regeneration and forced MV3 worker termination. Controlled publisher service-worker fixtures verify HTTP 200, HTTP 429 deferral, and recovery through the navigation-timing status path. `--live` uses four explicitly configured public AOSP pages: architecture, compatibility overview, security overview, and the code-heavy setup/download page.

Fixtures are intercepted at the production allowlisted URLs. No test-only source override is compiled into the app. Unit/mock tests are never substituted for actual extension execution. The live target and request count remain deliberately small.

The native browser runner refuses to overwrite any existing `HKCU\Software\Chromium\NativeMessagingHosts\com.docsync.bridge` registration. It creates a project-local native manifest/settings, saves logs/screenshots/status under ignored `.runtime/qa-native-*`, and removes only the registry value it created in `finally`. If the test process is forcibly killed, inspect that exact registry value and remove it only if it points to the matching test runtime; never delete an unrelated installation.

## Original AOSP rendered-acquisition results — 2026-12-02

| Check | Actual result |
|---|---|
| `go test ./... -count=1` | Passed all packages using normal-user Windows permissions |
| `go vet ./...` | Passed |
| Console daemon, GUI tray binary, native host builds | Passed; GUI binary about 14.3 MB, bridge about 4.4 MB |
| Extension typecheck / production WXT build | Passed; bundle about 800 KB |
| Vitest | **37/37 passed** |
| Actual isolated extension fixture browser suite | **2/2 passed**, 22.8 seconds on final bundle |
| Native executable bridge smoke | Passed: real stdio/pipe/SQLite/export plus replay and malformed/unauthorized input checks |
| Full real-browser Native Messaging fixtures | **18 stages passed**, including restart, real Pause form, worker termination, publisher SW 200/429/recovery; 124.7 seconds |
| Actual live AOSP Native Messaging integration | **4/4 documents persisted and exported**, including command fences and admonition content on setup/download |
| Dependency audit | npm reported **0 vulnerabilities** after patched Vitest and explicit Vite pinning |
| Tray startup | Process remained running; one idle sample was 28,672,000 bytes working set and 0.17 seconds cumulative CPU. This is a smoke observation, not a benchmark. |

Independent evidence remains under ignored project-local artifacts:

- `.runtime/qa-bridge-1796215188542/` — actual bridge smoke.
- `.runtime/qa-native-fixture-1796222262966/` — final 18-stage native regression, screenshots, results, source status trace, SQLite and exports.
- `.runtime/qa-native-live-1796222562195/` — final four-document live run and screenshot/status/navigation trace.
- `extension/test-results/` — latest extraction browser run; this directory is replaced by later Playwright runs.

Actual environment: Windows amd64, Go 1.26.0, Node 23.4.0, npm 10.9.2, Playwright 1.65.2, Chromium **158.0.8127.18** from installed browser revision 1254. Node 23 emits a Vitest engine warning; supported Node 22 LTS or 24+ is recommended and has not been independently CI-verified here.

The attempted matching Chromium 1255 install failed with an active lock in Playwright's shared cache at `%LOCALAPPDATA%\ms-playwright\__dirlock`. The stalled installer launched by this task was stopped; no shared cache was deleted. Actual browser verification used the existing Playwright Chromium via this explicit test-only environment override:

```powershell
$env:DOCSYNC_CHROMIUM_EXECUTABLE = Join-Path $env:LOCALAPPDATA 'ms-playwright\chromium-1254\chrome-win64\chrome.exe'
# Then run the same browser/native commands above.
```

This override selects an executable only; profiles remain fresh, source guards remain unchanged, and browser security is not disabled. Remove the override to test the matching newly installed browser. A restricted-sandbox pipe run also returned Access Denied; repeating with the normal current-user token passed. The current-user pipe ACL was retained.

## Defects found and verified fixed

Real tests exposed Windows case-alias instance ownership, Windows device-name paths, code-corrupting link rewrites, Defuddle loss of nested lists/admonitions, initial blank-tab navigation races, Devsite title-control contamination, HTML form Origin handling, localization redirects misclassified as authentication, and successful publisher-service-worker responses absent from header events. Relevant regression tests now pass; failed-run artifacts were not rewritten into successes. `QA_REPORT.md` records independent inspection.

## Remaining checks

The standalone `tests/dashboard-browser.mjs` also passed against the original packaged Windows desktop executable in headless mode. An isolated Chromium profile opened the authenticated setup page, copied the bundled extension folder, rejected an invalid setup request, and paused and resumed real queue state through the dashboard. Loading the unpacked extension in a user's chosen Chrome profile requires an explicit desktop action.

The tray-only menu was not targetable through the available window-scoped UI helper, so menu actions and Quit need a manual desktop pass. Full install/remove/upgrade beyond temporary test registration, supported-LTS clean CI and matching-browser testing remain follow-ups. The native suite exercised all four live documents. The extraction-only `test:live` command was not separately executed. Media still requires network access.
