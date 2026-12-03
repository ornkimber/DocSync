# Project instructions

## Project setup

This is DocSync in the `doc-downloader` workspace. Windows-first Go 1.26 daemon
and Native Messaging host; WXT/TypeScript MV3 browser extension; Defuddle;
modernc SQLite; YAML; embedded Go-template dashboard; platform-isolated tray.

## Component conventions

- `internal/core`: configuration, persistence, durable queue, lifecycle, exports.
- `internal/dashboard`: authenticated loopback operational UI, embedded assets.
- `internal/protocol`, `internal/ipc`: shared versioned contract and local bridge.
- `cmd/docsync`, `cmd/docsync-host`: independent daemon and browser-launched host.
- `internal/platform`, `internal/tray`: Windows integration behind build tags.
- `extension`: WXT extension, extraction, Vitest and Playwright tests.
- `tests`: independent integration and security regressions.
- `scripts`: explicit build/check/native installation commands.
- Read `ARCHITECTURE.md`, `PROTOCOL.md`, and `DESIGN_REVIEW.md` before changing
  component contracts. Keep Go and TypeScript wire shapes aligned.
- Individual URL jobs use credential-free acquisition. Section jobs use the
  signed-in browser only after an operator requests a preview and grants site
  access. Approving the preview authorizes pages in that navigation and scope.
  Bind section work to its browser installation and collection.
- Keep the leased URL as the database identity across a publisher redirect.
  Validate each hop before contact. Resolve document links against the final
  retrieval address and keep raw redirect headers out of logs and exports.
- Keep URL admission, redirect handling and extraction site-independent.
  Use isolated profiles and intercepted fixtures. Live validation targets
  public AOSP only. Exercise signed-in behavior on isolated controlled
  fixtures. Chrome owns the session. Never read, export or store credentials.
- SQLite is authoritative. Exports are managed, rebuildable output. Failures
  must never replace valid content; leases must fence stale results.
- Acquire single-instance IPC ownership before opening/recovering the database.
- Pin dependencies in `go.mod`/`go.sum` and `extension/package-lock.json`.
- Native host stdout is framed protocol only. Do not log document bodies.
- Run `go test ./...`, `go vet ./...`, and extension scripts documented in
  `TESTING.md`. Actual isolated-browser extension testing is a release gate.
- Native host registration and startup changes are explicit user operations;
  automated integration tests may temporarily register only their own host and
  must restore the prior state. Never modify a production browser profile.

## Working conventions

- Keep changes focused on the requested task.
- Inspect existing code and configuration before introducing new conventions.
- Keep credentials, tokens, local configuration, and downloaded documents out of
  version control. Add appropriate ignore rules when introducing these files.
- Document setup, usage, and verification commands in a README when implementing
  the application.
- Run checks appropriate to each change and report any checks that could not run.
- Update these instructions as concrete project conventions are established.
