# DocSync

DocSync keeps a local Markdown library of documentation you choose. It can sync a section through the Chrome profile where you already read it, or fetch a single public document anonymously. A Windows tray app owns the schedule, SQLite database, revision history and Markdown exports.

This repository is an initial release candidate. Read [TESTING.md](TESTING.md) for executed checks and [KNOWN_ISSUES.md](KNOWN_ISSUES.md) for acceptance limits. Images and attachments remain remote references: text is readable offline, but the candidate is not a complete offline media archive.

## Open DocSync on Windows

1. Open the `bin` folder in File Explorer and double-click **DocSync Desktop.exe**. Its dashboard opens in your default browser. If you are upgrading a running copy, choose **Quit** from its tray menu first.
2. In the dashboard, choose **Set up Chrome → Copy folder**. In your usual Chrome window, go to **Extensions → Manage extensions**, enable **Developer mode**, select **Load unpacked**, and choose the copied folder. When upgrading an existing unpacked copy from this folder, click **Reload**.
3. Back on the setup page, choose **Connect extension**. If your unpacked DocSync is in another folder, expand **Already loaded DocSync from another folder?** and paste its ID from Chrome first. This registers the bridge for your Windows account and the selected extension. Open DocSync in Chrome’s Extensions menu and choose **Reconnect** if needed.
4. In the dashboard, open **Sources → Add a source → Add one public page**. Enter the URL, choose a collection, and click **Add document**. Open the extension and grant access to that publisher. Work waits until Chrome is available and has site access. If scheduling is paused, open **Control panel** and click **Resume scheduler**.
5. Open the exported Markdown from the tray menu. To retire an old sample document, click **Stop syncing** on its row. The app keeps its existing files and revisions.

Keep the desktop executable, `docsync-host.exe`, and the **DocSync Extension** folder together. Chrome uses the unpacked folder path to identify the extension. The desktop app stores the index, queue and library in the adjacent `runtime` folder.

### Sync a documentation section

Use the sidebar to switch between **Sources**, **Collections**, **Library**, **Activity**, and **Control panel**. Expand **Add a source** in Sources to preview a section or add one public page. The Library filters document results by collection and status. In Activity, open a run to see its page outcomes, attempts, and errors. Control panel contains scheduler controls, collection schedules, and Markdown regeneration.

**Collections → Delete history…** opens a confirmation to permanently remove completed sync runs and their job logs for one collection. Saved Markdown, document revisions, schedules, and unfinished work remain.

**Collections → Delete collection…** removes the selected collection, including its revisions, managed Markdown exports, sync history, schedule, and unfinished work. Type the collection name to confirm. A deleted YAML collection ID stays suppressed across restarts. Use a different ID in YAML if you later want to configure it again. The desktop can also create a fresh **Documentation** collection when you explicitly add a new public page.

1. Open your usual Chrome profile and sign in to the documentation site if needed. In the DocSync popup choose **Enable rendered section capture**. Confirm you may export and retain these pages.
2. In the dashboard under **Documentation sections**, paste the section root, enter a collection label that identifies the account, and click **Preview section**. Grant that site access in the DocSync extension. If several installations are connected, match the ID shown in the popup.
3. Review the site, boundary, page count and page list on the dashboard. If DocSync cannot identify the navigation, open the root in a tab, enter its URL in the popup, click **Choose navigation region**, and select the sidebar or table of contents. Retry the preview. Click **Sync this section** to authorize scheduled refreshes, including newly listed pages inside that boundary.
4. If the site requests sign-in again, sign in normally in the same Chrome profile, then resume that source on the dashboard. **Stop** ends new section work and retains the local files and revisions.

Chrome supplies the session when it opens a section page. The operator label distinguishes local collections. DocSync cannot detect when a person switches website accounts in the same Chrome profile. Use a separate profile and collection for each account when their documentation differs.

Sections refresh daily or when you click **Refresh section**. The boundary follows the root path on its HTTPS origin. For a root ending in `index.html` or `index.htm`, the boundary is its parent directory. Approval covers up to 1,000 current navigation entries per section, with up to 20 active sections. A successful refresh retires pages removed from the navigation and keeps their saved copies.

Use **View failed pages** to see each URL and its error. After addressing the cause, choose **Retry failed pages** to queue only those pages. If access expired, first sign in again in your original Chrome profile and click **Resume this source**. To resume a collection you stopped, open **Stopped sections** and click **Restart section**. It reuses the same collection and saved files.

When upgrading an existing installation for section sync, quit DocSync from its tray, open the new **DocSync Desktop.exe**, click **Set up Chrome → Connect extension** to register the matching native bridge, then reload the unpacked extension in Chrome. This updates the browser and desktop together.

Chrome Native Messaging carries length-prefixed JSON between the extension and `docsync-host.exe` over standard input and output. The host talks to the desktop app over a Windows named pipe restricted to your user account. The dashboard uses HTTP on `127.0.0.1:39393` by default. Pairing requires no port entry.

## Requirements and build

GitHub Actions runs the Windows checks on pushes to `main` and pull requests targeting it. Pushing a version tag such as `v0.3.8` publishes a Windows x64 ZIP under [GitHub Releases](https://github.com/ornkimber/DocSync/releases). Browser and native integration tests are run locally as described in [TESTING.md](TESTING.md).

- Windows amd64, Go **1.26+**, Node.js **22.12+ on the 22 LTS line, or 24+**, npm. Node 23 is outside Vitest's supported engine range.
- Chrome/Chromium with Manifest V3, offscreen documents, and support for the Fetch `targetAddressSpace: "public"` option. The manifest minimum is 120. The extension checks the network capability before requesting a document. Automated tests use isolated profiles.
- A local, per-user runtime directory; do not use a network share or synchronize a running SQLite database with a cloud drive.

```powershell
# From the repository root:
.\scripts\build.ps1
# Optional tray-only release binary without a console window:
.\scripts\build.ps1 -Windowed
```

The build creates the desktop package in `bin`, the command-line executable `bin/docsync.exe`, and the developer extension output in `extension/.output/chrome-mv3/`. Registration requires an explicit setup action. Dependencies are pinned in the Go module files and npm lockfile. Review [DESIGN_REVIEW.md](DESIGN_REVIEW.md) for evaluated alternatives and licensing.

Browser, Native Messaging, database and extraction verification results are recorded by release in [QA_REPORT.md](QA_REPORT.md) and [TESTING.md](TESTING.md).

## Developer setup with a custom runtime

1. For development and automated tests, use a separate browser profile. Open its extensions page, enable Developer mode and load `extension/.output/chrome-mv3` as an unpacked extension. Record its extension ID.
2. Prepare the native host files, replacing the example ID with that actual 32-character ID:

   ```powershell
   .\scripts\prepare-native.ps1 -ExtensionId 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa' -Home 'C:\dev\doc-downloader\runtime'
   ```

3. Explicitly register the host for that browser, per user:

   ```powershell
   .\scripts\register-native.ps1 -Browser Chrome
   # Use -Browser Chromium or -Browser Edge when appropriate.
   ```

4. Start the independent application with the **same runtime home**:

   ```powershell
   .\bin\docsync.exe --home .\runtime --config .\config.example.yaml
   # For a console or unattended test session:
   .\bin\docsync.exe --home .\runtime --config .\config.example.yaml --headless
   ```

The first configured schedule is due immediately. Load the extension, complete registration and grant the selected sites in the popup. Each job requests a single configured document.

Open the dashboard from the tray. For a headless session, this command prints an authenticated local URL; treat it as a local secret:

```powershell
.\bin\docsync.exe --home .\runtime --print-dashboard-url
```

The token is in `runtime/data/dashboard-token`. The dashboard clears the login fragment, uses a local HttpOnly SameSite cookie, and requires CSRF protection for controls. It binds only to `127.0.0.1`; default port is 39393. No document bodies are rendered in the administrative view.

## Configuration and operation

Copy `config.example.yaml` to ignored `config.local.yaml` for local edits. Restart the application to load changes. YAML accepts only known fields. Each collection has an ASCII ID, name, interval, and explicit document list. Intervals range from 1 minute to 365 days; default is 24 hours. Global request spacing is at least 10 seconds, with one acquisition at a time. The initial scope is capped at 100 documents across at most 20 collections.

Add public HTTPS document pages from the dashboard. Paths and public wiki selectors such as `?title=Getting_Started` and `?id=guide` are supported. Choose pages whose publisher permits synchronization and local retention. The URL policy excludes IP and local names, URL credentials, explicit ports, encoded paths, traversal, and hash-routed applications. Chrome grants access per site and DocSync queues individual documents.

Keep using the address you added when a publisher moves an article within its site. DocSync can follow up to three public document redirects on the same HTTPS origin. It checks each destination before requesting it. The original address keeps its file and revision history. A redirect to a different site stops the job. If the publisher has moved there, you can review the new public article and add it as a separate document.

DocSync applies the same URL, navigation and extraction rules to all sites. If a publisher offers a language-specific URL, add that URL to keep its revision history separately.

The dashboard and tray offer synchronization, pause/resume and operational status. The dashboard also cancels pending/running work and regenerates the repository. Pause prevents new dispatch; an already leased acquisition may finish. Cancel revokes acceptance of its result; the browser's bounded attempt may finish before its tab closes. Manual synchronization respects pause, pacing and duplicate prevention.

Access-denied/authentication failures block the source until explicit Resume after review. Rate-limit detection defers the source for 15 minutes. Transient failures have at most three attempts, with backoff. Browser absence consumes no attempt; a dispatched attempt interrupted by browser/app loss does count. Schedules and pending work survive restarts; missed intervals coalesce into one run. See [PROTOCOL.md](PROTOCOL.md) for leases and [ARCHITECTURE.md](ARCHITECTURE.md) for state ownership.

## Local repository and history

```text
runtime/
  .docsync-home                 # dedicated-runtime marker
  data/docsync.db               # authoritative SQLite content and jobs
  data/dashboard-token         # local secret
  data/dashboard-address
  library/docs/guide-<id>.md
  logs/docsync.log
  backups/                     # reserved for your manual backups
```

The app requires an empty or previously marked dedicated home and applies current-user permissions. Never point `--home` at your project root, profile directory or an existing Obsidian vault. Open `runtime/library` as a vault, or copy its managed outputs elsewhere.

Document IDs derive from canonical URLs. Filenames use a safe URL slug plus an ID suffix and do not change when titles change. SHA-256 hashes cover title and normalized Markdown; acquisition timestamps do not create revisions. Last attempted, successful and changed times are separate. All revisions are retained; no automated pruning or deletion exists. Removing a document from config disables new work while retaining its database history and files. Moving an existing URL to another collection requires an explicit migration.

Exports include YAML front matter, source provenance and licensing attribution. Known document links are rewritten conservatively to relative Markdown paths; other links remain absolute. Code examples are preserved. Exported files are **managed output**: local edits will be overwritten. Reconciliation rebuilds missing or stale files from SQLite and repairs interrupted writes. Failed or suspiciously shrunken acquisitions retain the last good document.

## Verification

```powershell
.\scripts\check.ps1
cd extension
npx.cmd playwright install chromium
npm.cmd run test:browser
cd ..
node tests/bridge-smoke.mjs
# Explicit temporary test-only HKCU registration; restores/removes only its own key:
node tests/native-e2e.mjs --register-test-host
node tests/native-e2e.mjs --register-test-host --live
```

The native browser tests refuse to replace an existing Chromium registration. They create only isolated project-local profiles and runtime data. [TESTING.md](TESTING.md) describes test coverage, artifacts and exact results, including any environment limitations.

## Upgrade, backup and remove

Quit from the tray (or Ctrl+C in headless mode) before upgrading. Back up the entire runtime directory while the app is stopped; do not copy only `docsync.db` during a running WAL transaction. Build the new binaries, replace them while stopped, reload the unpacked extension, and regenerate host settings if its ID or paths changed. Schema migrations are transactional; an older binary refuses a newer schema. Restore a stopped complete backup to roll back.

To remove desktop integration, remove DocSync from Chrome’s Extensions page. For the desktop package registration, supply its runtime manifest to the removal script. For the developer setup, use the default manifest instead.

```powershell
.\scripts\register-native.ps1 -Browser Chrome -Unregister -Manifest '.\bin\runtime\chrome-bridge\native-host.json'
# Developer setup
.\scripts\register-native.ps1 -Browser Chrome -Unregister
```

This leaves your library and history intact. Delete binaries or runtime data yourself only after deciding what to retain. Startup at login is optional: create a shortcut with your explicit `--home` and `--config` arguments in your user Startup folder if desired; removing that shortcut disables it. No setup/build/test action silently adds startup entries. Signed installers, automatic updates and automatic backups are deferred.

## Troubleshooting and source governance

If the extension's section capture button gives no feedback, reload DocSync under **Extensions → Manage extensions** and check the popup shows **0.3.2** or later. The popup confirms when section capture is on. If it asks you to connect the extension, open **Set up Chrome** in the DocSync dashboard and click **Connect extension**.

If the dashboard says Chrome is connected through an older DocSync bridge, use **Set up Chrome → Connect extension** to update the bridge. In extension **0.3.3** and later, click **Reconnect** to start a fresh connection. You can also reload the extension from Chrome’s Manage extensions page.

If a job says “Configure the exact final public URL” or “Navigation changed the configured public URL”, that attempt used an older extension. In your existing Chrome window, open **Extensions → Manage extensions** and click **Reload** on DocSync. Open the DocSync popup and check that it shows **0.2.2** or later. If Chrome requests confirmation for the extension update or site access, review the prompt. Click **Synchronize** on the dashboard and look at the newest job. Earlier failed attempts remain in the activity history.

- **Browser unavailable:** verify daemon home matches the native sidecar, the extension ID matches `allowed_origins`, and the host is registered for the actual browser. Inspect the extension popup/service-worker console and `logs/docsync.log`.
- **Second instance refused:** quit the first app. The lock uses Windows directory identity, so case/path aliases cannot bypass ownership.
- **No export after a successful acquisition:** inspect dashboard export errors; close editors that exclusively lock output files, restore disk space, then regenerate. Database contents remain authoritative.
- **Incomplete/shrunken document:** review diagnostics and original public page. There is no force-accept override in this candidate. Do not weaken source guards to make a test pass.
- **Source blocked:** stop and review the publisher response. Do not change profiles, identities or access methods to bypass restrictions.
- **Development sandbox Access Denied on a named pipe:** repeat the documented test in an ordinary current-user terminal; restricted sandbox tokens may not satisfy the deliberately narrow Windows ACL.

Permission to view a site, automate visits, retain local copies and process those copies with AI are separate considerations. Choose sections you are authorized to export. All live development checks target public AOSP. Signed-in tests use controlled documentation fixtures and disposable Chrome profiles. [AOSP robots policy](https://source.android.com/robots.txt) · [AOSP content license](https://source.android.com/license)
