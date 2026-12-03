package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"docsync/internal/protocol"
	"go.yaml.in/yaml/v3"
)

var testContext = context.Background()

const testURL = "https://source.android.com/docs/core/architecture"

func testConfig() Config {
	return Config{PaceSeconds: 10, Collections: []CollectionConfig{{ID: "aosp", Name: "AOSP", Interval: "1h", Documents: []string{testURL}}}}
}
func testEngine(t *testing.T) (*Engine, *time.Time) {
	t.Helper()
	e, err := Open(t.TempDir(), testConfig())
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Now().UTC()
	e.now = func() time.Time { return clock }
	t.Cleanup(func() { _ = e.Close() })
	return e, &clock
}
func request(kind string) protocol.Request {
	r := protocol.Request{V: 1, ID: randomID(), ClientID: "test-worker", Type: kind}
	if kind == "poll" {
		r.Origins = []string{"https://source.android.com"}
	}
	return r
}
func acquire(t *testing.T, e *Engine) *protocol.Job {
	t.Helper()
	if err := e.Sync(testContext, ""); err != nil {
		t.Fatal(err)
	}
	r := e.Handle(testContext, request("poll"))
	if r.Type != "job" || r.Job == nil {
		t.Fatalf("expected job, got %+v", r)
	}
	return r.Job
}
func content(words int) string {
	return "# Architecture overview\n\n" + strings.Repeat("Android platform architecture describes services and interfaces. ", words) + "\n\n## Components\n\n- Framework\n- Runtime\n"
}
func submit(e *Engine, j *protocol.Job, md string) protocol.Response {
	r := request("result")
	r.JobID = j.ID
	r.LeaseToken = j.LeaseToken
	r.Result = &protocol.Result{OK: true, URL: testURL, Title: "Architecture overview", Markdown: md, ExtractedAt: e.now().UTC().Format(time.RFC3339), Metrics: protocol.Metrics{TextChars: len(md), Headings: 2}}
	return e.Handle(testContext, r)
}
func snapshot(t *testing.T, e *Engine) Snapshot {
	t.Helper()
	s, err := e.Snapshot(testContext)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCanonicalURLBoundary(t *testing.T) {
	valid, err := CanonicalURL(testURL + "/#heading")
	if err != nil || valid != testURL+"/" {
		t.Fatalf("canonical=%s err=%v", valid, err)
	}
	for _, u := range []string{"http://source.android.com/docs/core/architecture", "https://source.android.com:443/docs/core/architecture", "https://user@source.android.com/docs/core/architecture", testURL + "?authuser=1", testURL + "?", "https://source.android.com/docs/%61rchitecture", "https://source.android.com/docs/core/../architecture", "https://source.android.com/docs//architecture", "https://source.android.com.evil.example/docs/core/architecture"} {
		if _, err := CanonicalURL(u); err == nil {
			t.Errorf("accepted unauthorized URL %s", u)
		}
	}
	for _, id := range []string{"con", "prn", "aux", "nul", "com1", "lpt9", "../escape", "AOSP"} {
		c := testConfig()
		c.Collections[0].ID = id
		if err := c.Validate(); err == nil {
			t.Errorf("accepted collection %s", id)
		}
	}
}

func TestRevisionLifecycleAndInvalidExtraction(t *testing.T) {
	e, clock := testEngine(t)
	j := acquire(t, e)
	md := content(40)
	if r := submit(e, j, md); r.Type != "ack" {
		t.Fatal(r)
	}
	s := snapshot(t, e)
	if s.Counts.Indexed != 1 || s.Documents[0].Revision != 1 {
		t.Fatal(s)
	}
	filename := filepath.Join(e.home, "library", s.Documents[0].Filename)
	data, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "document_id:") || strings.Contains(string(data), "license_url:") || !strings.Contains(string(data), "Source: [source.android.com]("+testURL+")") {
		t.Fatalf("invalid frontmatter: %s", data)
	}
	// Lost acknowledgement replay commits no second revision.
	if r := submit(e, j, md); r.Type != "ack" {
		t.Fatal(r)
	}
	*clock = clock.Add(20 * time.Second)
	j = acquire(t, e)
	if r := submit(e, j, strings.ReplaceAll(md, "\n", "\r\n")); r.Type != "ack" {
		t.Fatal(r)
	}
	if s = snapshot(t, e); s.Documents[0].Revision != 1 {
		t.Fatal("unchanged content created revision")
	}
	*clock = clock.Add(20 * time.Second)
	j = acquire(t, e)
	if r := submit(e, j, md+"\nNew meaningful paragraph about binder interfaces.\n"); r.Type != "ack" {
		t.Fatal(r)
	}
	if s = snapshot(t, e); s.Documents[0].Revision != 2 {
		t.Fatal("change did not create revision")
	}
	*clock = clock.Add(20 * time.Second)
	j = acquire(t, e)
	if r := submit(e, j, content(3)); r.Type != "ack" {
		t.Fatal(r)
	}
	s = snapshot(t, e)
	if s.Documents[0].Revision != 2 || s.Documents[0].Status != "failed" || !strings.Contains(s.Documents[0].Error, "shrank") {
		t.Fatal(s.Documents[0])
	}
	if err = e.Tick(testContext, *clock); err != nil {
		t.Fatal(err)
	}
	if snapshot(t, e).Documents[0].Revision != 2 {
		t.Fatal("invalid result replaced valid revision")
	}
}

func TestPersistentQueueLeaseFencingAndPause(t *testing.T) {
	e, clock := testEngine(t)
	j := acquire(t, e)
	if err := e.Sync(testContext, ""); err != nil {
		t.Fatal(err)
	}
	if len(snapshot(t, e).Jobs) != 1 {
		t.Fatal("overlapping synchronization duplicated work")
	}
	if r := e.Handle(testContext, request("poll")); r.Type != "idle" {
		t.Fatal("second worker leased running job")
	}
	*clock = clock.Add(121 * time.Second)
	if err := e.Tick(testContext, *clock); err != nil {
		t.Fatal(err)
	}
	if r := submit(e, j, content(20)); r.Type != "error" {
		t.Fatal("stale lease accepted")
	}
	r := e.Handle(testContext, request("poll"))
	if r.Type != "job" || r.Job.LeaseToken == j.LeaseToken {
		t.Fatal(r)
	}
	if err := e.Pause(testContext, true); err != nil {
		t.Fatal(err)
	}
	// Pause allows an in-flight valid result, but blocks further leases.
	if r = submit(e, r.Job, content(20)); r.Type != "ack" {
		t.Fatal(r)
	}
	*clock = clock.Add(20 * time.Second)
	if err := e.Sync(testContext, ""); err != nil {
		t.Fatal(err)
	}
	if r = e.Handle(testContext, request("poll")); r.Type != "idle" {
		t.Fatal("paused queue dispatched")
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(e.home, testConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if s := snapshot(t, reopened); !s.Paused || s.Counts.Pending != 1 {
		t.Fatal(s)
	}
	if err = reopened.Pause(testContext, false); err != nil {
		t.Fatal(err)
	}
	reopened.now = func() time.Time { return clock.Add(20 * time.Second) }
	if r = reopened.Handle(testContext, request("poll")); r.Type != "job" {
		t.Fatal(r)
	}
	if err = reopened.Cancel(testContext); err != nil {
		t.Fatal(err)
	}
	if result := submit(reopened, r.Job, content(20)); result.Type != "error" {
		t.Fatal("cancelled lease accepted")
	}
}

func TestRestartRecoversRunningAndCoalescesMissedSchedules(t *testing.T) {
	e, clock := testEngine(t)
	_ = acquire(t, e)
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	recovered, err := Open(e.home, testConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.Close()
	recovered.now = func() time.Time { return clock.Add(72 * time.Hour) }
	if err = recovered.Tick(testContext, recovered.now()); err != nil {
		t.Fatal(err)
	}
	s := snapshot(t, recovered)
	if s.Counts.Pending != 1 || len(s.Jobs) != 1 || len(s.Runs) != 1 {
		t.Fatal(s)
	}
	r := recovered.Handle(testContext, request("poll"))
	if r.Type != "job" {
		t.Fatal(r)
	}
	if r = submit(recovered, r.Job, content(30)); r.Type != "ack" {
		t.Fatal(r)
	}
	if err = recovered.Tick(testContext, recovered.now()); err != nil {
		t.Fatal(err)
	}
	if s = snapshot(t, recovered); s.Counts.Current != 1 {
		t.Fatal("old recovered failure changed successful document", s)
	}
}

func TestBoundedRetryAndBrowserUnavailable(t *testing.T) {
	e, clock := testEngine(t)
	if err := e.Sync(testContext, ""); err != nil {
		t.Fatal(err)
	}
	*clock = clock.Add(10 * time.Hour)
	if err := e.Tick(testContext, *clock); err != nil {
		t.Fatal(err)
	}
	s := snapshot(t, e)
	if s.Jobs[0].Attempts != 0 || s.Counts.Pending != 1 || s.BrowserConnected {
		t.Fatal("unavailable browser consumed work", s)
	}
	for i := 0; i < 3; i++ {
		r := e.Handle(testContext, request("poll"))
		if r.Type != "job" {
			t.Fatal(r)
		}
		*clock = clock.Add(121 * time.Second)
		if err := e.Tick(testContext, *clock); err != nil {
			t.Fatal(err)
		}
	}
	s = snapshot(t, e)
	if s.Counts.Failed != 1 || s.Jobs[0].Attempts != 3 || s.Jobs[0].State != "failed" {
		t.Fatal(s)
	}
}

func TestAccessDeniedAndRateLimitProtection(t *testing.T) {
	for _, code := range []string{"auth_required", "access_denied", "rate_limited"} {
		t.Run(code, func(t *testing.T) {
			e, clock := testEngine(t)
			j := acquire(t, e)
			r := request("result")
			r.JobID = j.ID
			r.LeaseToken = j.LeaseToken
			r.Result = &protocol.Result{OK: false, URL: testURL, ErrorCode: code, Error: "Blocked by source"}
			if out := e.Handle(testContext, r); out.Type != "ack" {
				t.Fatal(out)
			}
			if s := snapshot(t, e); s.SourceBlocked == "" || s.Counts.Indexed != 0 {
				t.Fatal(s)
			}
			*clock = clock.Add(20 * time.Second)
			if err := e.Sync(testContext, ""); err != nil {
				t.Fatal(err)
			}
			if out := e.Handle(testContext, request("poll")); out.Type != "idle" {
				t.Fatal("blocked source dispatched")
			}
			if code == "rate_limited" {
				*clock = clock.Add(16 * time.Minute)
			} else {
				if err := e.Pause(testContext, false); err != nil {
					t.Fatal(err)
				}
			}
			if out := e.Handle(testContext, request("poll")); out.Type != "job" {
				t.Fatal(out)
			}
		})
	}
}

func TestExportInterruptionRebuildAndManagedEdits(t *testing.T) {
	e, clock := testEngine(t)
	j := acquire(t, e)
	if r := submit(e, j, content(20)); r.Type != "ack" {
		t.Fatal(r)
	}
	s := snapshot(t, e)
	filename := filepath.Join(e.home, "library", s.Documents[0].Filename)
	before, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	e.beforeReplace = func(string) error { return errors.New("injected interruption before replacement") }
	*clock = clock.Add(20 * time.Second)
	j = acquire(t, e)
	if r := submit(e, j, content(21)); r.Type != "ack" {
		t.Fatal(r)
	}
	after, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("interrupted write destroyed previous export")
	}
	s = snapshot(t, e)
	if s.Documents[0].Revision != 2 || s.ExportError == "" {
		t.Fatal(s)
	}
	e.beforeReplace = nil
	if err = e.Reconcile(testContext); err != nil {
		t.Fatal(err)
	}
	after, err = os.ReadFile(filename)
	if err != nil || string(after) == string(before) {
		t.Fatal("reconciliation did not export DB revision")
	}
	if err = os.WriteFile(filename, []byte("user edits"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = e.Reconcile(testContext); err != nil {
		t.Fatal(err)
	}
	restored, err := os.ReadFile(filename)
	if err != nil || string(restored) != string(after) {
		t.Fatal("managed output not restored")
	}
	if err = os.Remove(filename); err != nil {
		t.Fatal(err)
	}
	orphan := filepath.Join(filepath.Dir(filename), ".docsync-abandoned.tmp")
	if err = os.WriteFile(orphan, []byte("interrupted export"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = e.Reconcile(testContext); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filename); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatal("orphan export temporary file not cleaned", err)
	}
}

func TestMalformedAndUnauthorizedResultNeverCommit(t *testing.T) {
	e, _ := testEngine(t)
	j := acquire(t, e)
	for _, r := range []protocol.Request{{V: 2, ID: "r", ClientID: "c", Type: "poll"}, {V: 1, ID: "r", Type: "poll"}, request("unknown"), request("result")} {
		if out := e.Handle(testContext, r); out.Type != "error" {
			t.Fatal(out)
		}
	}
	r := request("result")
	r.JobID = j.ID
	r.LeaseToken = j.LeaseToken
	r.Result = &protocol.Result{OK: true, URL: "https://partners.example/docs/secret", Title: "Architecture", Markdown: content(30), Metrics: protocol.Metrics{TextChars: 1000}}
	if out := e.Handle(testContext, r); out.Type != "ack" {
		t.Fatal(out)
	}
	if s := snapshot(t, e); s.Counts.Indexed != 0 || s.Documents[0].Status != "failed" {
		t.Fatal(s)
	}
}

func TestLinkRewritePreservesCodeAndRemoteLinks(t *testing.T) {
	other := "https://source.android.com/docs/security/overview"
	input := "[Security](" + other + "#intro)\n`[sample](" + other + ")`\n````md\n```\n[sample](" + other + ")\n```\n````\n[External](https://example.com/)\n"
	output := rewriteLinks(input, "aosp/architecture-123.md", map[string]string{other: "aosp/security-456.md"}, CanonicalURL)
	if !strings.Contains(output, "[Security](security-456.md#intro)") || strings.Count(output, other) != 2 || !strings.Contains(output, "https://example.com/") {
		t.Fatal(output)
	}
	if got := normalizeMarkdown("    code\r\nline  \r\n"); got != "    code\nline  \n" {
		t.Fatal("whitespace semantics changed", got)
	}
}

func TestExportDiagnosticsPersistWithoutContentRevision(t *testing.T) {
	e, clock := testEngine(t)
	md := content(20)
	for attempt, version := range []string{"defuddle: pinned-v1", "defuddle: pinned-v2"} {
		if attempt > 0 {
			*clock = clock.Add(20 * time.Second)
		}
		job := acquire(t, e)
		r := request("result")
		r.JobID = job.ID
		r.LeaseToken = job.LeaseToken
		r.Result = &protocol.Result{OK: true, URL: testURL, Title: "Architecture overview", Markdown: md, ExtractedAt: e.now().UTC().Format(time.RFC3339), Metrics: protocol.Metrics{TextChars: len(md)}, Diagnostics: []string{version, "unsupported_interactive: diagram controls are not represented in Markdown"}, Assets: []protocol.Asset{{URL: "https://source.android.com/static/diagram.svg", Alt: "Architecture diagram", Kind: "image"}}}
		if result := e.Handle(testContext, r); result.Type != "ack" {
			t.Fatal(result)
		}
		s := snapshot(t, e)
		if s.Documents[0].Revision != 1 {
			t.Fatal("diagnostics-only change created a content revision")
		}
		data, err := os.ReadFile(filepath.Join(e.home, "library", s.Documents[0].Filename))
		if err != nil {
			t.Fatal(err)
		}
		parts := strings.SplitN(string(data), "---\n", 3)
		if len(parts) != 3 {
			t.Fatal("missing YAML front matter")
		}
		var front struct {
			Revision    int      `yaml:"revision"`
			Diagnostics []string `yaml:"diagnostics"`
		}
		if err = yaml.Unmarshal([]byte(parts[1]), &front); err != nil {
			t.Fatal(err)
		}
		if front.Revision != 1 || len(front.Diagnostics) != 3 || front.Diagnostics[0] != version || !strings.Contains(front.Diagnostics[1], "unsupported_interactive") || !strings.Contains(front.Diagnostics[2], "offline media is incomplete") {
			t.Fatalf("missing durable offline diagnostics: %+v", front)
		}
	}
}
