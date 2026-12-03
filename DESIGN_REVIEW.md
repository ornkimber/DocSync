# DocSync design and failure review

Reviewed 2026-12-02 before implementation. This is the design agent's decision record, not a claim that the implementation passes its acceptance tests. `TESTING.md` and `KNOWN_ISSUES.md` must record actual results and remaining gaps. Exact adopted versions belong in the lockfiles; upstream observations below are a point-in-time evaluation.

## Decision

**Signed-in section sync.** The operator can request a preview in the Chrome profile already used for a documentation site. For this mode a background tab renders the page with its normal session. Bound document navigation to the selected origin and path before issuing it. Treat publisher scripts and article content as untrusted. A separate confirmation after preview authorizes periodic collection of pages in that section’s navigation. Keep document histories scoped to the operator’s account-labeled collection and bind dispatch to its browser installation. Test authentication with an isolated fixture account. The anonymous individual-document workflow remains available.

**Revised product scope.** The AOSP-only release boundary below records the original prototype brief. Following desktop feedback, DocSync pairs with the unpacked extension in the user's existing Chrome profile. SQLite stores exact operator-selected public document URLs from multiple publishers. The extension obtains site access individually and requests public HTML without browser credentials. AOSP remains the live integration fixture. JavaScript-only documentation needs a rendering path that can preserve the public-content boundary. See [ARCHITECTURE.md](ARCHITECTURE.md) for current behavior.

**Publisher redirects, 0.2.2.** Both configured AOSP examples failed in the user's queue because the previous client rejected every redirect before reading its destination. A public move within the original origin can continue the existing acquisition. Follow at most three validated hops, keep the configured identity, and check article metadata at the final address. Chrome's manual Fetch redirects conceal Location from JavaScript. Using the redirect response from the extension's own active request allows each destination to be checked before contact. Automatic Fetch redirect mode would contact a new target before these checks. An off-site move still needs an independent document selection. [Fetch Standard](https://fetch.spec.whatwg.org/#concept-filtered-response-opaque-redirect) · [Chrome webRequest API](https://developer.chrome.com/docs/extensions/reference/api/webRequest).

Keep the requested WXT/TypeScript/Defuddle extension and independently running Go application. The browser acquires only configured public AOSP pages. SQLite owns documents, revisions, jobs, schedules and export state. A separate Native Messaging bridge forwards bounded requests over a current-user-only Windows named pipe. It neither launches the browser nor owns the scheduler. Use an isolated browser profile for all development and testing.

Implement a small durable interval scheduler in SQLite, one acquisition at a time, with transactional leases and attempt-token fencing. A timer only wakes a database reconciliation routine: elapsed time, due work and ownership never depend on an in-memory timer surviving. Use Go templates and locally embedded assets for the operations screen. Complete the end-to-end acquisition path before tray polish or secondary features.

## Library and reference evaluation

| Component | Evidence and compatibility | Decision |
| --- | --- | --- |
| WXT | MIT; active upstream source and current MV3 documentation. Supports ordinary TypeScript without a UI framework. Its Vitest integration provides fake extension APIs, which do not prove browser behavior. [Repository](https://github.com/wxt-dev/wxt), [unit-testing guide](https://wxt.dev/guide/essentials/unit-testing.html). | Adopt, pin and lock. Build the production MV3 bundle for browser acceptance; use development reload only for iteration. |
| Defuddle | MIT; created for Obsidian Web Clipper. Its README explicitly describes the project as work in progress. Browser extraction and Markdown conversion are available without calling its hosted API. [Source and browser API](https://github.com/kepano/defuddle/blob/main/README.md), [documentation](https://defuddle.md/docs). | Adopt the local browser library. Pin the version and regression-test technical structures before upgrades. Do not send content to Defuddle's web API. |
| Obsidian Web Clipper | MIT reference application. Its content script imports Defuddle and its Markdown conversion, uses the rendered document URL, bounds asynchronous parsing, and handles reinjection. Its feature set and permissions are much broader than this utility needs. [Content script](https://github.com/obsidianmd/obsidian-clipper/blob/main/src/content.ts), [package manifest](https://github.com/obsidianmd/obsidian-clipper/blob/main/package.json). | Learn extraction and lifecycle patterns; do not fork its UI, template system, readers or general-site acquisition. Prefer synchronous rendered-DOM extraction where sufficient; avoid unnecessary network-assisted parsing. |
| modernc.org/sqlite | BSD-3-Clause, CGo-free SQLite driver. Current upstream lists Windows amd64 and arm64; windows/386 is being deprecated. The driver cautions about matching its modernc.org/libc version and bounding connection pools. [Package documentation](https://pkg.go.dev/modernc.org/sqlite). | Adopt. Keep the module graph locked, use a small bounded pool, enable foreign keys and busy timeout, serialize writes. Target Windows amd64 first. |
| fyne.io/systray | Apache-2.0; Fyne-maintained standalone tray package. Windows code uses Windows APIs; other operating systems have different build/runtime needs. The README's generic CGo note should not replace testing the actual Windows build. [Repository](https://github.com/fyne-io/systray), [Windows implementation](https://github.com/fyne-io/systray/blob/master/systray_windows.go). | Adopt behind a platform adapter if the pinned Windows build works. Do not add the complete Fyne UI toolkit. Keep headless core tests possible. |
| go-winio | MIT, Microsoft-maintained Windows I/O package with named pipes. [Repository](https://github.com/microsoft/go-winio). | Adopt for Windows IPC with an explicit current-user security descriptor. Use a private Unix socket adapter on other platforms; do not imply those platforms have been release-tested. |
| YAML | The original go-yaml/yaml repository is archived. The YAML organization maintains a successor; v3 is API-frozen with security fixes and v4 receives active work. Apache-2.0 plus retained MIT notices in derived files. [Archived repository](https://github.com/go-yaml/yaml), [maintained successor](https://github.com/yaml/go-yaml). | Prefer `go.yaml.in/yaml/v3` for the established API or v4 if validated; reject unknown configuration keys and invalid values. Do not write an ad hoc YAML parser. |
| HTMX | 0BSD; dependency-free browser library, usable as a local static file. Polling fits compact server-rendered status tables. [Docs](https://htmx.org/docs/), [license](https://github.com/bigskysoftware/htmx/blob/master/LICENSE). | Optional locally bundled enhancement. A small same-origin polling script is also acceptable; no frontend deployment or CDN. |
| Playwright | Apache-2.0. Extension tests require Chromium persistent contexts; official docs recommend bundled Chromium because Chrome/Edge removed command-line extension side-loading flags. MV3 worker suspension requires testing across lifecycle transitions. [Extension guide](https://playwright.dev/docs/chrome-extensions), [license](https://github.com/microsoft/playwright/blob/main/LICENSE). | Adopt with a fresh project-local user data directory. Load the actual built extension and exercise its runtime. Separate mocked native tests from real Native Messaging tests in reports. |
| Vitest | MIT; supported directly by WXT. [License](https://github.com/vitest-dev/vitest/blob/main/LICENSE). | Adopt for canonicalization, validation and extraction fixtures. Browser tests remain mandatory. |

Maintenance assessment is based on current first-party documentation, source availability and project status, not a guarantee of future support. Dependencies must be pinned and their license notices retained when distributing binaries or bundled code. Build/test tooling may require newer Node or Go versions than older locally installed tools; report the tested versions rather than silently claiming broad support.

### Scheduler alternatives

`robfig/cron` (MIT) provides cron calculations and wrappers for overlapping executions, while `go-co-op/gocron` (MIT) offers richer scheduling and concurrency controls. Neither removes DocSync's need for durable document jobs, browser leases, late-result rejection and database transactions. Initial requirements are simple intervals, so adding either would leave most business logic unchanged. [robfig/cron](https://github.com/robfig/cron), [gocron](https://github.com/go-co-op/gocron).

Asynq (MIT) is a mature Redis-backed queue; requiring a separate Redis service conflicts with the local single-process scope. River (MPL-2.0) now advertises both PostgreSQL **and SQLite** and supports durable retries and uniqueness. It is a credible future replacement, not a PostgreSQL-only rejection. Its worker abstraction, schema and migration machinery are more than the initial single externally executed acquisition queue needs. Choose the smaller SQLite state machine only with the failure tests below; revisit River if queue concurrency, job types or scheduling complexity grows. [Asynq](https://github.com/hibiken/asynq), [River](https://github.com/riverqueue/river).

## Critical: resolve before implementation

| Risk | Required design resolution |
| --- | --- |
| Browser lifetime accidentally controls the application | Run daemon and bridge separately. Closing a browser terminates only its native port/bridge. The daemon retains queued work and schedule due times. It must not start a browser or perform a substitute HTTP scrape. |
| MV3 global state disappears | Register listeners synchronously at startup, reconnect on startup/disconnect and a browser alarm, and treat memory as disposable. Persist only acquisition-session bookkeeping needed to avoid orphan tabs; the authoritative lease stays in Go. Never rely on the popup remaining open. |
| Duplicate or stale execution | One active document lease globally; transactionally claim work, attach an unpredictable attempt token and expiry, require matching job/token/client when accepting a result. An expired/cancelled/replaced attempt cannot overwrite a newer revision. Replaying a committed result must not create another revision. |
| Cross-source or authenticated acquisition | Enforce HTTPS, exact `source.android.com` hostname, no credentials/ports/query, and explicitly configured document membership in BOTH app and extension. Validate requested, final and canonical URLs. A source host allowlist alone is insufficient. No generic adapter or runtime setting may enable other sites. |
| Native framing abuse / protocol drift | Version every request, correlate replies, limit lengths before allocation, reject malformed JSON and unknown message types, use read/write deadlines, and send diagnostics only on stderr. Native stdout is exclusively framed protocol. Unsupported protocol version yields a clear error and no work. |
| Invalid extraction replaces good content | Validate title, expected final URL, article presence, meaningful length, known error/login states and structure diagnostics. Quarantine suspicious truncation compared with last good content. Failure updates attempts/errors only; stored content and last-success timestamps remain intact. |
| SQLite and filesystem disagree | Commit validated content and pending export state together. Export afterward using a temporary file in the destination directory and a recoverable replacement. Mark exported only after success. Startup/manual reconciliation rebuilds missing or stale outputs from SQLite. Never use exports as recovery input. |
| Local dashboard treated as automatically trusted | Bind only `127.0.0.1`; authenticate reads and writes, validate Host, reject cross-origin mutations, require POST plus CSRF protection, escape all metadata, and disable caching/referrer leakage for secrets. Do not expose unauthenticated document contents or control APIs. |
| IPC is usable by other local users | Restrict pipe ACL to the current user, make its name per-user/per-data-root, reject remote pipe clients, and use exclusive ownership to prevent two daemons. Files containing local credentials must inherit appropriate private Windows permissions. Same-user malware is outside the protection boundary. |

Chrome native messages are UTF-8 JSON with a native-endian 32-bit length header. Chrome permits up to 1 MiB from host to extension and 64 MiB from extension to host. DocSync should impose substantially smaller bounds on both directions and fail visibly on oversized pages rather than silently truncate. `connectNative` ties the native bridge process to a port; it does not make that bridge a suitable durable scheduler. [Native Messaging specification](https://developer.chrome.com/docs/extensions/develop/concepts/native-messaging).

Chrome may terminate inactive service workers after about 30 seconds; active native connections affect lifetime, but crashes and termination remain possible. A persistent native connection is useful during acquisition, not evidence that recovery can be omitted. [Service-worker lifecycle](https://developer.chrome.com/docs/extensions/develop/concepts/service-workers/lifecycle).

## Required: initial implementation and release checks

### Acquisition and technical fidelity

Use a small explicit collection: architecture overview, compatibility overview, a security document, and a code/table-heavy page selected after inspection. Wait for navigation to the expected URL, `document.readyState`, the article region, and a bounded period of DOM stability; do not wait indefinitely for network idleness. Use a deadline shorter than the job lease. Recheck URL at extraction completion so navigation cannot return the wrong page. Closing an acquisition tab cancels its attempt cleanly. Close only tabs created by DocSync.

Compare expected article structures with extracted output: heading hierarchy, table rows, ordered/unordered lists, code text and fences, admonition text, links and image alternatives. Defuddle is the first choice. If a repeatable AOSP defect exists, add a small isolated adapter and a regression fixture naming the defect. Do not introduce speculative site-specific cleanup before demonstrating loss. Do not collapse whitespace inside fenced code to obtain stable hashes.

Images, SVG/canvas diagrams, frames, interactive widgets, attachments and complex tables require explicit diagnostics. Preserve original absolute links and image alt text. At minimum, record durable warnings for remote assets and unsupported rendered content. An output with remote diagrams is text-readable offline but is not a complete offline copy; that limitation must appear in exports and release notes. Do not call it full fidelity. Fetching/retaining assets is deferred below, avoiding a hidden generic downloader in the first slice.

Return structured error classes, not page bodies: navigation timeout, unavailable browser/tab, access denied, authentication required, rate limited, unexpected redirect, missing article, empty extraction, oversized extraction and unsupported content. The implemented extension observes only main-frame HTTP status in its own acquisition tab through `webRequest`, without requesting headers or cookies. Live testing demonstrated that AOSP service-worker responses can be absent from those events; the selected fallback reads the same-origin navigation timing response status in the isolated extension world and revalidates the final URL. Missing status remains a failure, and a known denial/rate-limit status is never overridden. See the [Resource Timing response-status definition](https://www.w3.org/TR/resource-timing/#dom-performanceresourcetiming-responsestatus). Stop/defer a source on a credible access restriction. Never retry by changing identity, sessions, profile or access method.

### Durable state and identity

Use stable application document IDs plus a unique canonical URL within the source. Initial canonicalization removes fragments and normalizes host/path consistently; reject ambiguous URL forms rather than inventing broad equivalence rules. Store original/source/final URL metadata where useful. Title changes must not change filenames. Do not infer identity merely from equal body hashes: two legitimate documents can contain the same content. Redirects to unconfigured destinations need review; failures and 404s do not delete stored content.

Minimum logical entities: collections, a hard-restricted source policy, documents, immutable revisions, schedules, jobs/sync runs, and export status. Relationship/reference rows are justified for captured links; do not create empty generalized asset/graph abstractions. A job may represent a collection run only if per-document attempts/outcomes remain queryable. Prefer foreign keys, uniqueness constraints and a transaction over procedural deduplication.

Compute SHA-256 over deterministic normalized Markdown and meaningful title metadata, excluding extraction timestamps and diagnostics. Record last attempted, last successful and last changed separately. Unchanged successful synchronization updates success/attempt metadata but creates no revision. Retain all revisions initially; do not add implicit destructive retention. Report database growth and document the retention policy. Persist extraction/library version and limitations so later extraction upgrades can be audited.

Use versioned, transactional schema migrations; reject a database newer than the running binary. Bound SQLite connections and write concurrency. WAL on a local disk plus busy timeout is suitable, but it does not permit unlimited concurrent writers. Do not place the database on a network share or copy only the main file during a running WAL transaction. Backups must use a supported SQLite snapshot mechanism or stop/close/checkpoint first. [SQLite WAL guidance](https://sqlite.org/wal.html).

### Scheduler, cancellation and reconnection

Persist interval, next due time, pause state, attempts, availability and leases. Coalesce multiple missed intervals into one pending run, then advance the schedule deterministically rather than replaying every missed tick. Prevent duplicate active work with database constraints, including across simultaneous manual/scheduled requests. Reconcile overdue leases on startup and periodically. Use bounded retries/backoff for transient errors; browser absence by itself does not consume retries. A disconnected browser leaves work pending until another authorized client is available.

Pause stops new dispatch; define whether an active job may finish. Cancellation revokes the token before returning success to the user, so a late result cannot persist. Bounded execution plus cancellation/lease expiry prevents permanent running jobs. Distinguish cancelled, retry-wait, failed, unchanged and changed outcomes. Track browser freshness from recent protocol traffic; a bridge process existing does not prove a usable browser.

Run one acquisition at a time and persist conservative pacing across restarts. Source restriction/rate-limit failures suspend or cool down that source; global retries must not immediately dispatch its next document. A configurable interval must have a safe minimum, and manual execution must obey the same pacing and deduplication rules.

### Exports, operational UI and shutdown

Use `<data-root>/data/docsync.db`, `<data-root>/library/<collection>/<stable-name>.md`, and separate logs. Safe filenames combine a sanitized stable slug with an ID suffix; reject path separators, dot traversal, device names, trailing dots/spaces and excessive path lengths. Front matter comes from a YAML encoder. Include document ID, title, source URL, collection, revision, hash, extraction time, license URL and limitations. Preserve provenance and note conversion to Markdown.

Keep canonical source links in authoritative content. If rewriting links to managed local files, do it only at export for known document IDs and retain fragments; unknown links stay absolute. Avoid broad regex rewrites that can corrupt code fences. Exported files are managed output and edits can be replaced during regeneration. Temporary files must not be interpreted as documents. File-lock/disk-full errors leave export pending with visible diagnostics.

The dashboard must distinguish current, pending, overdue and failed state, show active document/run progress and recent errors, last/next schedule, browser freshness, paths and export health. Poll compact server-rendered status rather than full document bodies. All mutations require authorization. Bundle CSS/scripts and any HTMX locally. Do not render acquired Markdown as trusted HTML in the admin UI.

Provide tray controls for status, dashboard, sync, pause/resume, repository, logs and quit. On quit: stop dispatch, cancel workers, stop listeners, finish or mark incomplete exports, then close SQLite. Document standalone daemon and bridge commands so headless tests do not depend on the tray. Installation must register only the exact extension origin, use an absolute native-host executable path, and provide removal steps. Startup-at-login stays opt-in. Upgrade procedure stops the old daemon before replacement/migration and preserves user data.

### Source policy, retention and authorization

The live policy check found `source.android.com/robots.txt` disallows query URLs containing `authuser=` and publishes a sitemap. Initial DocSync rejects all queries and does not traverse the sitemap. Robots policy is an automation constraint, not a copyright license or permission for AI use. Recheck it when changing the configured target set. [AOSP robots policy](https://source.android.com/robots.txt).

AOSP's own content policy, rather than a generic Google Developers policy, governs this target: documentation and included sample code are generally Apache-2.0; other site content is generally CC-BY-4.0, with module, image and linked-resource exceptions. Retain original attribution/notices and link the exact policy; do not label every export CC-BY. Public visibility, automated access, local retention and AI processing are separate concerns. DocSync performs no AI indexing, external submission or hidden telemetry. [AOSP content license](https://source.android.com/license).

Store only public article content and minimal operational metadata. No cookies, credentials, browser profile data or full DOM dumps in the database/logs. Logs should contain job/document IDs, timing and bounded diagnostics, not bodies. Exclude runtime database, profiles, config, exports, logs and backups from version control. Removing a URL from configuration disables future work without deleting its stored history.

## Deferred: accommodate without implementing now

| Item | Boundary and reason |
| --- | --- |
| Local image/attachment archive | Preserve URLs, alt text and warnings now. Future asset jobs need exact allowed origins, licensing checks, byte/MIME limits, content-addressed storage, transactional references and safe export. Remote-only diagrams are an explicit initial portability gap. |
| Automatic relocation and deletion | Keep identity/history; record redirect/failure diagnostics. No destructive conclusion from transient HTTP errors. Add reviewed alias/tombstone operations only with a real use case. |
| Revision pruning and automated backups | Initially retain all revisions and document safe manual backup. Add configurable retention and verified backup/restore before large long-lived deployments. |
| Full-text search, reader and AI integration | Markdown tools already provide reading/search. No AI processing is enabled by having an export. |
| Rich schedules / multiple simultaneous workers | Intervals and one lease suffice. The durable job model allows later cron or queue-library adoption. |
| macOS/Linux tray packaging, signed installers and auto-update | Keep platform adapters isolated and test Go core portably; release claims remain Windows-first. |
| Startup at login | Provide optional instructions only; never silently change user startup configuration. |
| Restricted sources | Separate future authorization-dependent project. No hidden generic-host switch or authenticated adapter in this release. |

## Unnecessary: rejected

- Recursive crawl, sitemap import and automated discovery: outside the explicit documentation lifecycle scope and would broaden authorization/rate-control risk.
- Electron, React, Docker, Redis/PostgreSQL and a separately deployed frontend: no demonstrated need for this single-user desktop utility.
- Custom HTML-to-Markdown engine or a fork of Web Clipper: existing Defuddle functionality should be used and tested.
- Artificial MV3 keepalive loops as the reliability mechanism: leases, reconnect and restart recovery provide correctness.
- Full document bodies in observability, cloud dashboards or telemetry: no operational requirement justifies external transmission.
- Credential/session handling, anti-bot retries, alternate identities or bypass features: expressly excluded by the source boundary.
- A generalized policy engine, graph database or empty future-proof tables: a strict AOSP policy and explicit references suffice.

## User decision: only genuine external commitments

No routine implementation decision blocks development. Before installing outside the workspace, the user must choose to register the native host and load the extension into an isolated browser profile; registry/startup changes are not implied by writing build scripts. Distribution/signing identity and any future restricted-source authorization also require explicit decisions. Do not ask the user to select libraries, directory names or ordinary implementation details.

The decision to call the candidate fully offline-capable must wait for an asset solution or a narrower stated product promise. Until then, report readable local Markdown with remote asset limitations. This is a release-scope review, not a reason to block the working vertical slice.

## Independent QA acceptance gates

1. Actual bundled extension loads in an isolated Chromium persistent context, extracts deterministic HTML fixtures and representative live public AOSP pages, and preserves tested technical structures. DOM-only library tests are insufficient.
2. Actual browser Native Messaging reaches the real bridge, restricted local IPC, Go SQLite transaction and Markdown export. A mocked native API must be reported separately and cannot satisfy this gate.
3. Initial/unchanged/changed acquisitions produce revision counts of one/one/two; malformed, inaccessible, empty, wrong-URL and suspiciously truncated results preserve last good content.
4. Restart with pending and leased work, disconnect/reconnect, forced service-worker termination, duplicate results and stale tokens leave one valid outcome and no lost persistent work.
5. Pause/resume, missed schedules, cancellation, pacing and bounded retries hold across process restarts and concurrent manual requests.
6. Interrupt between database commit and export completion, remove an output, simulate a locked output, and regenerate. Database content remains authoritative and recoverable.
7. Oversized/truncated native frames, invalid JSON/version, unconfigured URLs, path traversal attempts and dashboard CSRF/cross-origin requests fail safely without body leakage.
8. Dashboard state matches database/job observations and controls work in a browser. Windows tray menus, shutdown and registration/removal are tested when permissions permit.

A dependency/network/registry/browser restriction is a recorded blocker with reproducible commands, not a passing test. Do not claim release acceptance from compilation alone.
