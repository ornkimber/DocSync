package core

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"docsync/internal/protocol"
)

func TestPublicURLPolicy(t *testing.T) {
	valid := map[string]string{
		"https://DOCS.PYTHON.ORG/3/library/#text": "https://docs.python.org/3/library/",
		"https://go.dev":      "https://go.dev/",
		"https://go.dev/doc":  "https://go.dev/doc",
		"https://go.dev/doc/": "https://go.dev/doc/",
		"https://DOCS.EXAMPLE.COM/index.php?title=Getting_Started&lang=en-US#intro": "https://docs.example.com/index.php?title=Getting_Started&lang=en-US",
		"https://docs.example.com/?id=guide&version=v1.2":                           "https://docs.example.com/?id=guide&version=v1.2",
		"https://docs.example.com/index.php?title=Help:Contents":                    "https://docs.example.com/index.php?title=Help:Contents",
		"https://source.android.com/docs/core/architecture/#intro":                  testURL + "/",
		"https://source.android.com/":                                               "https://source.android.com/",
		"https://source.android.com/docs/":                                          "https://source.android.com/docs/",
		"https://source.android.com/about/":                                         "https://source.android.com/about/",
	}
	for raw, want := range valid {
		got, err := CanonicalURL(raw)
		if err != nil || got != want {
			t.Errorf("%q got %q,%v want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{
		"https://localhost/page", "https://docs.local/page", "https://docs.internal/page", "https://host/page", "https://127.0.0.1/page", "https://[::1]/page", "https://127.1/page", "https://0x7f000001/page", "https://host.123/page", "https://host.localhost/page", "https://docs.example/page", "https://docs.test/page", "https://docs.onion/page", "https://docs.python.org:443/3/", "https://docs.python.org./3/", "https://user@docs.python.org/3/", "https://docs.python.org/3/?", "https://docs.python.org/3/?auth=1", "https://docs.python.org/3/%61", "https://docs.python.org/3/../2/", "https://docs.python.org//", "https://docs.python.org/3//", "https://docs.python.org/3/#/route", "https://docs.python.org/3/#!route", "https://docs.python.org/3/#%2Froute", "https://döcs.example.com/guide", "https://docs.python.org/文章",
	} {
		if _, err := CanonicalURL(raw); err == nil {
			t.Errorf("accepted unsupported URL %q", raw)
		}
	}
	for _, raw := range []string{
		"https://0x7f.0x0.0x0.0x1/page", "https://127.0.0.0x1/page", "https://0177.0.0.1/page", "https://docs.0x1/page", "https://docs.0x/page", "https://home.arpa/guide", "https://docs.home.arpa/guide",
		"https://docs.example.com/?title=Getting%20Started", "https://docs.example.com/?title=Getting+Started", "https://docs.example.com/?id=../guide", "https://docs.example.com/?id=guide/start", "https://docs.example.com/?id=guide&id=other", "https://docs.example.com/?id=guide&token=secret", "https://docs.example.com/?Title=Guide", "https://docs.example.com/?id=", "https://docs.example.com/?id=guide&", "https://docs.example.com/?id=guide;page=other",
	} {
		if _, err := CanonicalURL(raw); err == nil {
			t.Errorf("accepted unsafe host or selector %q", raw)
		}
	}
}

func TestQuerySelectorIdentityAndLeaseURL(t *testing.T) {
	e, err := Open(t.TempDir(), DesktopConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	now := time.Now()
	e.now = func() time.Time { return now }
	first := "https://docs.example.com/index.php?title=Getting_Started&lang=en"
	second := "https://docs.example.com/index.php?lang=en&title=Getting_Started"
	for _, raw := range []string{first, second} {
		if err = e.AddDocument(testContext, "docs", raw); err != nil {
			t.Fatal(err)
		}
		now = now.Add(time.Second)
	}
	s := snapshot(t, e)
	if s.Counts.Total != 2 || s.Documents[0].ID == s.Documents[1].ID {
		t.Fatal("raw selector identity was collapsed", s)
	}
	r := request("poll")
	r.Origins = []string{"https://docs.example.com"}
	response := e.Handle(testContext, r)
	if response.Type != "job" || response.Job.URL != first {
		t.Fatal("exact configured query was not leased", response)
	}
	r = request("result")
	r.JobID = response.Job.ID
	r.LeaseToken = response.Job.LeaseToken
	r.Result = &protocol.Result{OK: true, URL: second, Title: "Public guide", Markdown: content(20), Metrics: protocol.Metrics{TextChars: 1200}}
	if response = e.Handle(testContext, r); response.Type != "ack" {
		t.Fatal(response)
	}
	if s = snapshot(t, e); s.Counts.Indexed != 0 || s.Counts.Failed != 1 {
		t.Fatal("result from different selector identity committed", s)
	}
}

func TestDesktopEmptyAndLegacySchemaUpgrade(t *testing.T) {
	newHome := t.TempDir()
	fresh, err := Open(newHome, DesktopConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err = fresh.Tick(testContext, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if s := snapshot(t, fresh); s.Counts.Total != 0 || len(s.Jobs) != 0 || len(s.Runs) != 0 || len(s.Collections) != 1 || s.Collections[0].ID != "docs" {
		t.Fatalf("desktop seeded work: %+v", s)
	}
	if origins, err := fresh.Origins(testContext); err != nil || len(origins) != 0 {
		t.Fatal(origins, err)
	}
	_ = fresh.Close()

	// Build the historical v1 database directly, including a queued sample and
	// a successful revision; migrations must retain both, without reseeding.
	legacyHome := t.TempDir()
	if err = os.MkdirAll(filepath.Join(legacyHome, "data"), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(legacyHome, "data", "docsync.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(schemaV1); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixMilli()
	id := documentID(testURL)
	for _, stmt := range []struct {
		query string
		args  []any
	}{
		{"INSERT INTO collections(id,name,source_id) VALUES('aosp','AOSP','aosp')", nil},
		{"INSERT INTO schedules(collection_id,interval_ms,next_run) VALUES('aosp',86400000,?)", []any{now}},
		{"INSERT INTO documents(id,collection_id,url,filename,title,revision,content_hash,status,last_success) VALUES(?,'aosp',?,'aosp/legacy.md','Legacy document',1,'legacy-hash','pending',?)", []any{id, testURL, now}},
		{"INSERT INTO revisions(document_id,number,title,markdown,content_hash,extracted_at,created_at,diagnostics,metrics) VALUES(?,1,'Legacy document',?,'legacy-hash',?,?,'[]','{}')", []any{id, content(20), time.Now().UTC().Format(time.RFC3339), now}},
		{"INSERT INTO export_state(document_id) VALUES(?)", []any{id}},
		{"INSERT INTO runs(id,collection_id,trigger,started_at) VALUES('legacy-run','aosp','manual',?)", []any{now}},
		{"INSERT INTO jobs(id,run_id,document_id,available_at,created_at) VALUES('legacy-job','legacy-run',?,?,?)", []any{id, now, now}},
	} {
		if _, err = db.Exec(stmt.query, stmt.args...); err != nil {
			t.Fatal(err)
		}
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := Open(legacyHome, DesktopConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	s := snapshot(t, upgraded)
	if s.Counts.Total != 1 || s.Counts.Indexed != 1 || len(s.Jobs) != 1 || s.Jobs[0].ID != "legacy-job" || s.Documents[0].ID != id || s.Documents[0].Revision != 1 || len(s.Collections) != 2 {
		t.Fatalf("legacy state changed: %+v", s)
	}
	var version int
	if err = upgraded.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 4 {
		t.Fatal(version, err)
	}
	if err = upgraded.AddDocument(testContext, "docs", "https://go.dev/doc/"); err != nil {
		t.Fatal("cannot add default collection after upgrade", err)
	}
	if s = snapshot(t, upgraded); s.Counts.Total != 2 {
		t.Fatal(s)
	}
}

func TestStopDocumentFencesWorkAndPersists(t *testing.T) {
	e, clock := testEngine(t)
	job := acquire(t, e)
	if r := submit(e, job, content(20)); r.Type != "ack" {
		t.Fatal(r)
	}
	doc := snapshot(t, e).Documents[0]
	filename := filepath.Join(e.home, "library", doc.Filename)
	*clock = clock.Add(20 * time.Second)
	job = acquire(t, e)
	if err := e.StopDocument(testContext, doc.ID); err != nil {
		t.Fatal(err)
	}
	if r := submit(e, job, content(25)); r.Type != "error" {
		t.Fatal("stopped lease committed")
	}
	if s := snapshot(t, e); s.Counts.Total != 0 {
		t.Fatal("stopped document still active", s)
	}
	if _, err := os.Stat(filename); err != nil {
		t.Fatal("stopping removed export", err)
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(e.home, DesktopConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	reopened.now = func() time.Time { return clock.Add(20 * time.Second) }
	if s := snapshot(t, reopened); s.Counts.Total != 0 {
		t.Fatal("desktop startup reseeded stopped document")
	}
	if origins, err := reopened.Origins(testContext); err != nil || len(origins) != 0 {
		t.Fatal(origins, err)
	}
	if err = reopened.Tick(testContext, reopened.now()); err != nil {
		t.Fatal(err)
	}
	if r := reopened.Handle(testContext, request("poll")); r.Type != "idle" {
		t.Fatal("stopped document dispatched", r)
	}
	if err = reopened.AddDocument(testContext, "aosp", testURL); err != nil {
		t.Fatal(err)
	}
	s := snapshot(t, reopened)
	if s.Counts.Total != 1 || s.Documents[0].Revision != 1 || s.Documents[0].ID != doc.ID {
		t.Fatal("re-enable lost history", s)
	}
	if r := reopened.Handle(testContext, request("poll")); r.Type != "job" {
		t.Fatal("re-enabled document not queued", r)
	}
}

func TestOriginCapabilitiesAndRateLimitIsolation(t *testing.T) {
	e, err := Open(t.TempDir(), DesktopConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	now := time.Now()
	e.now = func() time.Time { return now }
	first := "https://docs.python.org/3/library/"
	second := "https://go.dev/doc/"
	for _, u := range []string{first, second} {
		if err = e.AddDocument(testContext, "docs", u); err != nil {
			t.Fatal(err)
		}
	}
	sources := e.Handle(testContext, request("sources"))
	if sources.Type != "sources" || len(sources.Origins) != 2 {
		t.Fatal(sources)
	}
	for _, grants := range [][]string{nil, {}, {"https://unconfigured.example.com"}} {
		r := request("poll")
		r.Origins = grants
		if response := e.Handle(testContext, r); response.Type != "idle" {
			t.Fatal("ungranted source leased", response)
		}
	}
	r := request("poll")
	r.Origins = []string{"https://docs.python.org", "https://go.dev"}
	response := e.Handle(testContext, r)
	if response.Type != "job" || response.Job.URL != first {
		t.Fatal(response)
	}
	failure := request("result")
	failure.JobID = response.Job.ID
	failure.LeaseToken = response.Job.LeaseToken
	failure.Result = &protocol.Result{OK: false, URL: first, ErrorCode: "rate_limited", Error: "Retry later"}
	if response = e.Handle(testContext, failure); response.Type != "ack" {
		t.Fatal(response)
	}
	now = now.Add(20 * time.Second)
	response = e.Handle(testContext, r)
	if response.Type != "job" || response.Job.URL != second {
		t.Fatal("one origin's rate limit blocked unrelated origin", response)
	}
	result := request("result")
	result.JobID = response.Job.ID
	result.LeaseToken = response.Job.LeaseToken
	result.Result = &protocol.Result{OK: true, URL: second, Title: "Go documentation", Markdown: content(20), Metrics: protocol.Metrics{TextChars: 1200}}
	if response = e.Handle(testContext, result); response.Type != "ack" {
		t.Fatal(response)
	}
	s := snapshot(t, e)
	if len(s.Sources) != 2 || !strings.Contains(s.SourceBlocked, "docs.python.org") {
		t.Fatal(s)
	}
	var generic DocumentStatus
	for _, d := range s.Documents {
		if d.URL == second {
			generic = d
		}
	}
	data, err := os.ReadFile(filepath.Join(e.home, "library", generic.Filename))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "source.android.com/license") || strings.Contains(string(data), "license_url:") || strings.Contains(string(data), "Android Open Source Project") || !strings.Contains(string(data), "Source: [go.dev](https://go.dev/doc/)") {
		t.Fatal("generic export incorrectly attributed", string(data))
	}
	now = now.Add(16 * time.Minute)
	response = e.Handle(testContext, r)
	if response.Type != "job" || response.Job.URL != first {
		t.Fatal("deferred origin not retried", response)
	}
}

func TestPermissionSnapshotIsEphemeralAndClientBound(t *testing.T) {
	e, err := Open(t.TempDir(), DesktopConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close() })
	now := time.Now()
	e.now = func() time.Time { return now }
	for _, u := range []string{testURL, "https://go.dev/doc/"} {
		if err = e.AddDocument(testContext, "docs", u); err != nil {
			t.Fatal(err)
		}
	}
	if err = e.Pause(testContext, true); err != nil {
		t.Fatal(err)
	}
	permission := func(s Snapshot, origin string) bool {
		for _, source := range s.Sources {
			if source.Origin == origin {
				return source.HasPermission
			}
		}
		t.Fatalf("source %s missing", origin)
		return false
	}
	if s := snapshot(t, e); s.BrowserConnected || s.BrowserPermissionsKnown {
		t.Fatal("startup invented browser grants", s)
	}
	if response := e.Handle(testContext, request("heartbeat")); response.Type != "ack" {
		t.Fatal(response)
	}
	if s := snapshot(t, e); !s.BrowserConnected || s.BrowserPermissionsKnown {
		t.Fatal("heartbeat without poll invented grants", s)
	}
	if response := e.Handle(testContext, request("poll")); response.Type != "idle" {
		t.Fatal(response)
	}
	s := snapshot(t, e)
	if !s.BrowserPermissionsKnown || !permission(s, "https://source.android.com") || permission(s, "https://go.dev") {
		t.Fatal("explicit poll grant interpretation changed", s)
	}
	poll := request("poll")
	poll.Origins = []string{}
	if response := e.Handle(testContext, poll); response.Type != "idle" {
		t.Fatal(response)
	}
	s = snapshot(t, e)
	if !s.BrowserPermissionsKnown || permission(s, "https://source.android.com") || permission(s, "https://go.dev") {
		t.Fatal("explicit empty grants were lost", s)
	}
	poll.Origins = []string{"https://go.dev.evil.example.com"}
	e.Handle(testContext, poll)
	if permission(snapshot(t, e), "https://go.dev") {
		t.Fatal("lookalike origin granted permission")
	}
	poll.Origins = []string{"https://go.dev"}
	e.Handle(testContext, poll)
	s = snapshot(t, e)
	if !s.BrowserPermissionsKnown || !permission(s, "https://go.dev") {
		t.Fatal("valid exact grant not exposed", s)
	}
	heartbeat := request("heartbeat")
	heartbeat.ClientID = "new-worker"
	e.Handle(testContext, heartbeat)
	if s = snapshot(t, e); !s.BrowserConnected || s.BrowserPermissionsKnown || permission(s, "https://go.dev") {
		t.Fatal("new worker inherited previous worker grants", s)
	}
	poll.ClientID = heartbeat.ClientID
	e.Handle(testContext, poll)
	now = now.Add(31 * time.Second)
	if s = snapshot(t, e); s.BrowserConnected || s.BrowserPermissionsKnown {
		t.Fatal("disconnected browser retained permission hint", s)
	}
	e.Handle(testContext, heartbeat)
	if s = snapshot(t, e); !s.BrowserPermissionsKnown || !permission(s, "https://go.dev") {
		t.Fatal("same-client acquisition heartbeat lost recent grants", s)
	}
	now = now.Add(100 * time.Second)
	e.Handle(testContext, heartbeat)
	if s = snapshot(t, e); !s.BrowserConnected || s.BrowserPermissionsKnown {
		t.Fatal("old grant hint never expired", s)
	}
	if s.Counts.Failed != 0 || s.Counts.Pending != 2 {
		t.Fatal("missing browser grants changed durable job outcomes", s)
	}
	if err = e.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(e.home, DesktopConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if s = snapshot(t, reopened); s.BrowserPermissionsKnown || s.BrowserConnected {
		t.Fatal("browser grants persisted across daemon restart", s)
	}
}
