# DocSync protocol v1

The Go daemon is authoritative. The browser is an acquisition worker. Chrome launches `docsync-host.exe`, a stdio bridge to the already running daemon. The bridge never starts the daemon or browser. Windows IPC uses a current-user-only named pipe; other systems use a private Unix socket. On Windows the pipe name derives from the runtime directory's physical volume/file identity and current user, so case, short-name and junction aliases cannot create a second owner. Native host settings beside its executable identify that home and the one permitted extension origin.

## Framing and limits

Each stdio and IPC frame is a 4-byte little-endian unsigned byte length followed by UTF-8 JSON. Native Windows/Chrome uses little endian. Requests are capped at 8 MiB, replies at 256 KiB, Markdown at 4 MiB. Zero, oversized, truncated, invalid JSON and unsupported versions are rejected. No stdout logging. One request has one response; `id` is echoed. No document bodies appear in logs.

## Messages

Every request contains `v: 1`, `id` (1–128 characters), `type`, and `client_id` (1–128 characters, random per worker lifecycle).

- `sources`: request the distinct site origins of active configured documents. The reply has `type:"sources"` and an `origins` array. An empty array means no configured sites.
- The deprecated `supports_aosp_locales` field is accepted for protocol compatibility. It does not affect dispatch.
- `poll` obtains at most one lease. The client sends `origins` with the exact sites for which it has Chrome grants. An empty or missing list leaves pending work queued without consuming attempts.
- `heartbeat`: renew browser availability without assigning work. Send every 10 seconds during extraction; this does not extend the 120 second job lease.
- `result`: contains `job_id`, `lease_token`, and `result` below. Only the current unexpired lease can commit. Duplicate delivery after success returns an acknowledgement without another revision. Stale or cancelled leases fail closed.

Responses contain `v`, `id`, `type` (`idle`, `job`, `ack`, `sources`, `error`), optional `error`, optional `retry_after_ms` (default 5000), and optionally `job` or `origins`:

```json
{"v":1,"id":"r1","type":"job","job":{"id":"job-id","lease_token":"opaque-random-token","url":"https://source.android.com/docs/core/architecture","timeout_ms":45000}}
```

Successful result:

```json
{"v":1,"id":"r2","type":"result","client_id":"worker-id","job_id":"job-id","lease_token":"opaque-random-token","result":{"ok":true,"url":"https://source.android.com/docs/core/architecture","title":"Architecture overview","markdown":"# Architecture overview\n\n...","extracted_at":"2026-12-02T00:00:00Z","diagnostics":["remote_assets: images require network"],"links":[{"url":"https://source.android.com/docs/security","text":"Security"}],"assets":[{"url":"https://source.android.com/static/docs/example.svg","alt":"Diagram","kind":"image"}],"metrics":{"text_chars":1000,"headings":5,"code_blocks":1,"tables":1,"images":1}}}
```

Failures set `ok:false`, `url`, `error_code`, `error` and optionally `diagnostics`. Codes include `access_denied`, `auth_required`, `rate_limited`, `unexpected_document`, `incomplete`, `timeout`, `navigation_failed`, `unsupported_url`, `unsupported_browser` and `extraction_failed`. Access and authentication failures block the source pending review. Rate limits defer the origin. A browser missing the public network target capability returns an actionable terminal outcome before acquisition. Failures preserve the last successful revision.

## Lifecycle and authorization

The `sources` reply can advertise `supports_sections: true`. A participating browser echoes this capability in `poll` and includes `browser_id`, a random installation identifier kept in Chrome-local storage. `client_id` still identifies the live worker for lease fencing. A section is bound to the installation the operator chose at preview. Old peers continue to receive compatible individual-document jobs.

A section lease adds `section: {"root":"https://docs.example.org/manual/","discover":true}`. Discovery opens the root in the bound Chrome profile and returns a successful result with the leased URL and `discovered_urls`. The daemon checks each candidate against the section before storing it. The first discovery supplies the preview. Approval authorizes future in-scope navigation additions. Article leases set `discover:false` and return the usual validated extraction result. Discovery jobs do not require Markdown or a root-page revision.

Chrome network failures during section navigation return `navigation_failed` and use the desktop application's bounded retry policy. The failure message may include Chrome's `net::ERR_…` identifier for the dashboard. Verified section-boundary violations and explicit Chrome blocks are terminal for that acquisition. Sign-in, access and rate-limit outcomes retain their existing handling.

Individual leases require an exact configured HTTPS document URL and a site grant. IP literals, local names, URL credentials, explicit ports, encoded paths and traversal are rejected. All sites can use the document selectors `title`, `id`, `page`, `topic`, `version`, `lang` and `hl` with bounded ASCII identifiers. Their original order is significant for identity. A normal section anchor is removed. A trailing slash is significant. A request keeps the configured language selector and uses Chrome’s normal language preference. The unqualified canonical tag on a translated page may identify the same article path. Links and assets remain metadata.

Starting with extension 0.2.2, a lease can follow up to three HTTP document redirects within the original HTTPS origin. Each hop must pass the same public URL checks before contact. Canonical article checks and relative link resolution use the final retrieval URL. On the wire, `result.url` always identifies the original lease, including when the final URL differs. This behavior uses the existing v1 messages and requires no schema migration.

Only one lease globally is dispatched, with at least 10 seconds between acquisitions. Lease expiry/restart returns unfinished work to pending with bounded attempts. Pause prevents new leases; cancellation revokes pending and active leases. Browser unavailable means pending, not failed. Native port reconnection uses capped backoff and Chrome alarms. A live native port supports MV3 lifetime but correctness does not depend on it: a lost service worker loses its lease; the daemon fences late results and recovers work.

No test-only source bypass exists in production. Playwright intercepts allowlisted AOSP URLs with deterministic HTML for fixtures; live tests use a tiny configured sample in an isolated profile.
