package tests

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"docsync/internal/core"
	"docsync/internal/protocol"
)

const architecture = "https://source.android.com/docs/core/architecture"

func config(urls ...string) core.Config {
	c := core.DefaultConfig()
	c.Collections = []core.CollectionConfig{{ID: "aosp", Name: "AOSP", Interval: "24h", Documents: urls}}
	return c
}

func engine(t *testing.T, urls ...string) (*core.Engine, string) {
	t.Helper()
	home := t.TempDir()
	e, err := core.Open(home, config(urls...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close() })
	return e, home
}

// advance makes persisted deadlines due without sleeping or introducing a
// production-only clock bypass. It changes only a test's disposable database.
func advance(t *testing.T, home, statement string) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(home, "data", "docsync.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(statement); err != nil {
		t.Fatal(err)
	}
}

func poll(t *testing.T, e *core.Engine, home string) protocol.Job {
	t.Helper()
	advance(t, home, "UPDATE settings SET value='0' WHERE key='next_dispatch'; UPDATE jobs SET available_at=0 WHERE state='pending'")
	r := e.Handle(context.Background(), protocol.Request{V: 1, ID: "poll", Type: "poll", ClientID: "qa-worker", Origins: []string{"https://source.android.com"}})
	if r.Type != "job" || r.Job == nil {
		t.Fatalf("expected job: %+v", r)
	}
	return *r.Job
}

func content(url, extra string) protocol.Result {
	body := "# Architecture overview\n\n" + strings.Repeat("Android components provide documented interfaces and stable behavior for developers. ", 30) + "\n\n" + extra + "\n"
	return protocol.Result{OK: true, URL: url, Title: "Architecture overview", Markdown: body, ExtractedAt: time.Now().UTC().Format(time.RFC3339Nano), Metrics: protocol.Metrics{TextChars: len(body), Headings: 1}}
}

func submit(e *core.Engine, j protocol.Job, result protocol.Result) protocol.Response {
	return e.Handle(context.Background(), protocol.Request{V: 1, ID: "result", Type: "result", ClientID: "qa-worker", JobID: j.ID, LeaseToken: j.LeaseToken, Result: &result})
}

func snapshot(t *testing.T, e *core.Engine) core.Snapshot {
	t.Helper()
	s, err := e.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func syncNow(t *testing.T, e *core.Engine) {
	t.Helper()
	if err := e.Sync(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
}

func TestRevisionLifecycleAndMalformedExtractionPreserveContent(t *testing.T) {
	e, home := engine(t, architecture)
	syncNow(t, e)
	job := poll(t, e, home)
	initial := content(architecture, "```go\nfunc main() {\n  println(\"hello\")\n}\n```")
	if got := submit(e, job, initial); got.Type != "ack" {
		t.Fatal(got)
	}
	if got := submit(e, job, initial); got.Type != "ack" {
		t.Fatal("idempotent delivery:", got)
	}
	if got := snapshot(t, e).Documents[0].Revision; got != 1 {
		t.Fatalf("revision=%d", got)
	}
	syncNow(t, e)
	job = poll(t, e, home)
	initial.Markdown = strings.ReplaceAll(initial.Markdown, "\n", "\r\n")
	if got := submit(e, job, initial); got.Type != "ack" {
		t.Fatal(got)
	}
	if got := snapshot(t, e).Documents[0].Revision; got != 1 {
		t.Fatalf("unchanged revision=%d", got)
	}
	syncNow(t, e)
	job = poll(t, e, home)
	changed := content(architecture, "## New technical section\n\nAn additional public interface is documented here.")
	if got := submit(e, job, changed); got.Type != "ack" {
		t.Fatal(got)
	}
	valid := snapshot(t, e).Documents[0]
	if valid.Revision != 2 {
		t.Fatalf("changed revision=%d", valid.Revision)
	}
	exported, err := os.ReadFile(filepath.Join(home, "library", filepath.FromSlash(valid.Filename)))
	if err != nil {
		t.Fatal(err)
	}
	for name, invalid := range map[string]protocol.Result{
		"empty":     {OK: true, URL: architecture, Title: "Architecture overview"},
		"error":     content(architecture, ""),
		"wrong-url": content("https://example.org/docs/private", ""),
		"shrink":    {OK: true, URL: architecture, Title: "Architecture overview", Markdown: strings.Repeat("Some short document content. ", 12), Metrics: protocol.Metrics{TextChars: 336}},
	} {
		t.Run(name, func(t *testing.T) {
			if name == "error" {
				invalid.Title = "Access denied"
			}
			syncNow(t, e)
			job := poll(t, e, home)
			if got := submit(e, job, invalid); got.Type != "ack" {
				t.Fatal(got)
			}
			after := snapshot(t, e).Documents[0]
			if after.Revision != valid.Revision || after.LastSuccess != valid.LastSuccess || after.LastChanged != valid.LastChanged {
				t.Fatalf("invalid extraction changed good metadata: %+v", after)
			}
			if after.Status != "failed" || after.Error == "" {
				t.Fatalf("missing failure diagnostics: %+v", after)
			}
			actual, err := os.ReadFile(filepath.Join(home, "library", filepath.FromSlash(after.Filename)))
			if err != nil || string(actual) != string(exported) {
				t.Fatalf("invalid extraction altered export: %v", err)
			}
		})
	}
}

func TestRestartPauseCancellationAndLeaseFencing(t *testing.T) {
	e, home := engine(t, architecture)
	syncNow(t, e)
	job := poll(t, e, home)
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	e, err := core.Open(home, config(architecture))
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if got := submit(e, job, content(architecture, "")); got.Type != "error" {
		t.Fatal("old lease accepted after restart", got)
	}
	if snapshot(t, e).Counts.Pending != 1 {
		t.Fatal("interrupted job not pending")
	}
	if err = e.Pause(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if got := e.Handle(context.Background(), protocol.Request{V: 1, ID: "p", Type: "poll", ClientID: "qa-worker"}); got.Type != "idle" {
		t.Fatal("paused poll", got)
	}
	if err = e.Close(); err != nil {
		t.Fatal(err)
	}
	e, err = core.Open(home, config(architecture))
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if !snapshot(t, e).Paused {
		t.Fatal("pause did not survive restart")
	}
	if err = e.Pause(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	job = poll(t, e, home)
	if err = e.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := submit(e, job, content(architecture, "")); got.Type != "error" {
		t.Fatal("cancelled lease accepted", got)
	}
	if snapshot(t, e).Counts.Indexed != 0 {
		t.Fatal("cancelled result persisted")
	}
}

func TestConcurrentEnqueueAndDispatchStayUnique(t *testing.T) {
	e, home := engine(t, architecture)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := e.Sync(context.Background(), ""); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if s := snapshot(t, e); len(s.Jobs) != 1 || len(s.Runs) != 1 {
		t.Fatalf("duplicate work: %+v", s)
	}
	_ = poll(t, e, home)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := e.Handle(context.Background(), protocol.Request{V: 1, ID: "poll", Type: "poll", ClientID: "other-worker"})
			if r.Type != "idle" {
				t.Errorf("overlapping lease: %+v", r)
			}
		}()
	}
	wg.Wait()
}

func TestBlockedExportAndMissingFileReconcileFromSQLite(t *testing.T) {
	e, home := engine(t, architecture)
	syncNow(t, e)
	if got := submit(e, poll(t, e, home), content(architecture, "initial")); got.Type != "ack" {
		t.Fatal(got)
	}
	doc := snapshot(t, e).Documents[0]
	target := filepath.Join(home, "library", filepath.FromSlash(doc.Filename))
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	syncNow(t, e)
	if got := submit(e, poll(t, e, home), content(architecture, "changed persisted text")); got.Type != "ack" {
		t.Fatal(got)
	}
	s := snapshot(t, e)
	if s.Documents[0].Revision != 2 || s.ExportError == "" {
		t.Fatalf("DB should commit and report export failure: %+v", s)
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := e.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "changed persisted text") {
		t.Fatal("reconciled wrong content")
	}
	if snapshot(t, e).ExportError != "" {
		t.Fatal("export failure not cleared")
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := e.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatal("missing output not regenerated", err)
	}
}

func TestUnauthorizedSourcesAndWindowsDeviceDirectoriesRejected(t *testing.T) {
	for _, raw := range []string{
		"http://source.android.com/docs/core/architecture", "https://source.android.com.evil.test/docs/core/architecture",
		"https://source.android.com:443/docs/core/architecture", "https://user:pass@source.android.com/docs/core/architecture",
		"https://source.android.com/docs/core/architecture?authuser=1", "https://source.android.com/docs/core/architecture?",
		"https://source.android.com/docs/core/%2e%2e/private", "https://source.android.com/docs/../private",
		"https://source.android.com/docs//core",
	} {
		if _, err := core.CanonicalURL(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	for _, id := range []string{"con", "prn", "aux", "nul", "com1", "lpt1", "com9", "lpt9"} {
		c := config(architecture)
		c.Collections[0].ID = id
		if err := c.Validate(); err == nil {
			t.Errorf("accepted Windows device collection %q", id)
		}
	}
}

func TestExportLinkRewritingPreservesCode(t *testing.T) {
	second := "https://source.android.com/docs/security/overview"
	e, home := engine(t, architecture, second)
	syncNow(t, e)
	first := poll(t, e, home)
	if got := submit(e, first, content(first.URL, "Target document")); got.Type != "ack" {
		t.Fatal(got)
	}
	code := "Inline `[x](" + architecture + ")` must remain literal.\n\n````text\n```\n[x](" + architecture + ")\n```\n````\n\n[x](" + architecture + ")"
	job := poll(t, e, home)
	if got := submit(e, job, content(job.URL, code)); got.Type != "ack" {
		t.Fatal(got)
	}
	var target, source string
	for _, d := range snapshot(t, e).Documents {
		if d.URL == architecture {
			target = filepath.Base(d.Filename)
		} else {
			source = d.Filename
		}
	}
	data, err := os.ReadFile(filepath.Join(home, "library", filepath.FromSlash(source)))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "Inline `[x]("+architecture+")`") {
		t.Fatal("rewrote inline code")
	}
	if !strings.Contains(text, "````text\n```\n[x]("+architecture+")\n```\n````") {
		t.Fatal("rewrote nested code fence")
	}
	if !strings.Contains(text, "[x](../aosp/"+target+")") && !strings.Contains(text, "[x]("+target+")") {
		t.Fatal("ordinary known-document link not rewritten")
	}
}

func TestProtocolErrorsDoNotMutateState(t *testing.T) {
	e, _ := engine(t, architecture)
	for _, r := range []protocol.Request{
		{V: 2, ID: "bad", Type: "poll", ClientID: "qa"},
		{V: 1, ID: "", Type: "poll", ClientID: "qa"},
		{V: 1, ID: "bad", Type: "unknown", ClientID: "qa"},
		{V: 1, ID: "bad", Type: "result", ClientID: "qa"},
	} {
		if got := e.Handle(context.Background(), r); got.Type != "error" {
			t.Fatalf("accepted bad protocol: %+v", got)
		}
	}
	if s := snapshot(t, e); s.Counts.Indexed != 0 || len(s.Jobs) != 0 {
		t.Fatal("bad message mutated durable state")
	}
}
