# DocSync architecture

## Boundaries and ownership

| Component | Directory | Owner |
|---|---|---|
| WXT MV3 extension, Defuddle, Vitest and browser extraction tests | `extension/` | Browser Extension Agent |
| Config, SQLite, lifecycle, durable scheduler, exports | `internal/core/` | Local Application Agent |
| Go dashboard and embedded templates | `internal/dashboard/` | Local Application Agent |
| Windows Chrome Native Messaging registration | `internal/chromesetup/` | Local Application Agent |
| Wire contract, IPC, native bridge, daemon entrypoint, tray, scripts | `internal/protocol/`, `internal/ipc/`, `internal/tray/`, `cmd/`, `scripts/` | Lead Agent |
| Independent integration/security/recovery tests | `tests/`, `QA_REPORT.md` | Independent QA Agent |
| Architecture, README, testing and release notes | root docs | Lead Agent (design review owned by analysis agent) |

Directory owners coordinate contract changes before editing another component. All agents share one checkout.

## Decisions

Section acquisition uses a background tab in the operator’s authorized Chrome installation. Chrome supplies the site session while the extension discovers document links in rendered navigation or extracts a rendered article with Defuddle. The desktop application owns section preview, approval, queue membership, refresh and retention. An operator label identifies the collection for that account. The label is not a verified website identity. Pair separate Chrome profiles with separate collections for separate accounts.

The WXT/TypeScript MV3 extension requests public HTML with credentials omitted and gives its DOM to pinned Defuddle. Chrome Native Messaging connects it to an independent Go process through user-restricted platform IPC. SQLite (`modernc.org/sqlite`) owns Markdown, metadata, revisions, relationships, schedules, runs, jobs and export state. WAL, a busy timeout and serialized writer transactions bound concurrency. A database-backed interval scheduler coalesces missed ticks and has one active lease, durable pause, bounded retries and lease-token fencing.

Go HTML templates serve a compact loopback dashboard with local token authentication, CSRF protection, strict Host/Origin validation and locally embedded assets. Simple polling avoids a frontend framework. A platform-isolated systray provides dashboard, sync, pause/resume, repository, logs and quit actions. No browser auto-launch for jobs and no network acquisition in Go.

The dashboard uses separate Sources, Library, Activity, and Control panel views. Pagination and filters are kept in the address so live refresh can reload the current slice. Activity reads paginated SQLite run records and their jobs independently of the recent status API.

## Authoritative state and output

The desktop executable opens the dashboard on launch. After the user loads the extension in their chosen Chrome profile, the authenticated **Connect extension** action stages the bridge and registers the native manifest for the current Windows account. Chrome derives an unpacked extension ID from its folder path. Setup uses the bundled folder by default or accepts the exact extension ID from Chrome for a different unpacked location. Each registration authorizes one ID. Browser-side site grants independently control which jobs are eligible. Only the administrative dashboard listens on a TCP port.

Runtime home contains `data/docsync.db`, `library/<collection>/<stable-slug-and-id>.md`, `logs/`, `backups/`. SQLite holds normalized Markdown; library files are managed, rebuildable output. Revision hashing excludes volatile extraction timestamps and includes meaningful metadata. Filenames are stable and collision-resistant with restricted ASCII names. Exports use a same-directory temporary file, flush and replacement; DB export state is marked only after replacement. Startup and explicit reconciliation repair missing/stale output. Revision retention defaults to keeping all; no implicit deletion of records or downloaded content.

Explicit collection deletion removes the collection's database records and leases in one transaction. That transaction records the exact managed exports to remove. Reconciliation checks ownership before unlinking and can retry interrupted cleanup. Deleted configured IDs are recorded in SQLite so startup cannot restore them from an existing configuration file.

Assets remain source URLs with alt text and explicit limitations. No automatic media or attachment downloads in this candidate because publisher asset rights and fidelity differ. Known configured document links are made relative where safely recognized; other links remain absolute. Attribution and conversion notice accompany every export. Document relocation/deletion require operator review, never inferred from transient failures.

## Security boundary

The desktop app accepts operator-selected public HTTPS document URLs. Site permissions and document membership both constrain dispatch. The browser requests the leased URL with credentials omitted and bypasses its HTTP cache. A publisher redirect continues the same lease only when the next target passes the public document policy on the original HTTPS origin. The extension validates each hop before contact and enforces a hop limit and the original acquisition deadline. Access restrictions stop acquisition. Processing publisher HTML in an extension-owned DOM avoids reading open tabs or inheriting their signed-in article state. Hostname checks exclude local names and IP literals. An operator must select genuinely public documents they may retain. Isolated browser test profiles are disposable. Windows pipe ACLs restrict IPC to the current user. Dashboard bearer and session tokens are local secrets.

See `PROTOCOL.md` for the shared contract and `DESIGN_REVIEW.md` for evaluated alternatives and failure analysis.

## Schema and job model

Schema v2 introduced dashboard-managed documents. V3 adds section-scoped document identities, source state and durable discovery jobs. V4 tracks current navigation membership so an item can leave the section and later reappear with the same revision history. Migrations preserve prior document IDs, filenames and revisions. Desktop installations start with an empty Documentation collection. Migrations run transactionally and are identified by SQLite `user_version`.
Future schema versions must add ordered migrations; older binaries reject a newer database.

| Table | Purpose and key constraints |
|---|---|
| `sources` | Origin, collection scope for signed-in sources, pause and durable restriction/cooldown state |
| `collections`, `schedules` | Explicit membership, interval, last and next run; one schedule per collection |
| `documents` | Stable identity, canonical URL, filename, current revision/hash and independent attempt/success/change timestamps. Section identities include the collection to separate accounts. |
| `sections`, `section_members` | Selected root, browser installation, operator label, approval state, discovery history and scoped navigation membership |
| `revisions` | Immutable normalized Markdown and metadata keyed by document ID + revision number |
| `document_links`, `asset_references` | Latest captured relationships and remote media metadata; no discovery or asset fetch |
| `runs`, `jobs` | Collection run and per-document outcome, attempts, available time, lease token/client/expiry |
| `export_state` | Successfully exported revision/time and recoverable export error |
| `settings` | Durable pause and next permitted dispatch time |

```mermaid
stateDiagram-v2
    [*] --> pending: manual or due collection run
    pending --> running: browser poll / transactional lease
    running --> succeeded: validated created or unchanged result
    running --> pending: bounded transient retry or interrupted lease
    running --> failed: invalid extraction or exhausted attempts
    pending --> cancelled: operator cancellation / config removal
    running --> cancelled: operator cancellation / config removal
```

Retry waiting is `pending` with a future `available_at`, not an in-memory queue.
Attempts increase only on dispatch. A partial unique index permits one active
job per document; another index permits one running job globally. Cancellation
revokes the lease token. Terminal jobs remain history; a manual/new scheduled
run creates new jobs, rather than rewriting prior outcomes. A lost result ACK
can be replayed safely without adding another revision.

The application claims exclusive IPC ownership before opening the database,
then recovers interrupted leases, reapplies explicit configuration and reconciles
exports. A one-second timer merely asks SQLite-backed logic to recover overdue
leases and coalesce due schedules. Browser freshness is deliberately ephemeral:
after app restart the dashboard reports unavailable until a fresh valid message.
Pause is durable and prevents new dispatch; an existing lease may finish.

Chrome filters the status and response headers of a manual Fetch redirect. The extension observes the redirect response of its own active request to obtain the publisher's Location. Chrome continues to hold the redirect until DocSync validates and issues the next credential-free request. The extractor uses the final retrieval URL to validate the article and resolve relative links. The result sent to the application carries the original leased URL, preserving document identity and the export path.
