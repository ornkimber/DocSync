package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"docsync/internal/protocol"
)

const sectionBrowser = "browser-installation-one"
const otherSectionBrowser = "browser-installation-two"
const sectionRoot = "https://docs.example.com/manual/index.html"
const sectionOne = "https://docs.example.com/manual/first"
const sectionTwo = "https://docs.example.com/manual/second"
const sectionOrigin = "https://docs.example.com"

func sectionEngine(t *testing.T) (*Engine, *time.Time) {
	t.Helper()
	e, err := Open(t.TempDir(), DesktopConfig())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	e.now = func() time.Time { return now }
	t.Cleanup(func() { _ = e.Close() })
	return e, &now
}

func sectionPoll(e *Engine, browser string, origins ...string) protocol.Response {
	r := request("poll")
	r.BrowserID = browser
	r.ClientID = browser + "-worker"
	r.SupportsSections = true
	r.SupportsAOSPLocales = true
	r.Origins = append([]string{}, origins...)
	return e.Handle(testContext, r)
}

func previewSection(t *testing.T, e *Engine, label string) string {
	t.Helper()
	if r := sectionPoll(e, sectionBrowser); r.Type != "idle" {
		t.Fatal(r)
	}
	id, err := e.PreviewSection(testContext, label, sectionRoot)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func sectionJob(t *testing.T, e *Engine, clock *time.Time, browser string) *protocol.Job {
	t.Helper()
	*clock = clock.Add(11 * time.Second)
	r := sectionPoll(e, browser, sectionOrigin)
	if r.Type != "job" || r.Job == nil || r.Job.Section == nil {
		t.Fatalf("expected section job: %+v", r)
	}
	return r.Job
}

func sectionResult(e *Engine, browser string, j *protocol.Job, result protocol.Result) protocol.Response {
	r := request("result")
	r.BrowserID = browser
	r.ClientID = browser + "-worker"
	r.JobID = j.ID
	r.LeaseToken = j.LeaseToken
	result.URL = j.URL
	r.Result = &result
	return e.Handle(testContext, r)
}

func discoveryResult(t *testing.T, e *Engine, j *protocol.Job, urls ...string) {
	t.Helper()
	if !j.Section.Discover {
		t.Fatal("expected discovery", j)
	}
	if r := sectionResult(e, sectionBrowser, j, protocol.Result{OK: true, DiscoveredURLs: urls}); r.Type != "ack" {
		t.Fatal(r)
	}
}

func articleResult(t *testing.T, e *Engine, j *protocol.Job, words int) {
	t.Helper()
	if j.Section.Discover {
		t.Fatal("unexpected discovery", j)
	}
	if r := sectionResult(e, sectionBrowser, j, protocol.Result{OK: true, Title: "Documentation guide", Markdown: content(words), Metrics: protocol.Metrics{TextChars: len(content(words))}}); r.Type != "ack" {
		t.Fatal(r)
	}
}

func TestSectionURLScope(t *testing.T) {
	for _, root := range []string{sectionRoot, "https://docs.example.com/manual/index.htm", "https://docs.example.com/manual/", "https://docs.example.com/manual"} {
		if canonical, err := CanonicalSectionRoot(root); err != nil || canonical != root {
			t.Fatal(canonical, err)
		}
		for _, target := range []string{sectionOne, sectionTwo, root} {
			if !SectionContains(root, target) {
				t.Fatalf("root %s rejected %s", root, target)
			}
		}
		for _, target := range []string{"https://docs.example.com/manual-other/page", "https://docs.example.com/outside", "https://other.example.com/manual/page", "http://docs.example.com/manual/page"} {
			if SectionContains(root, target) {
				t.Fatalf("scope escaped to %s", target)
			}
		}
	}
	for _, root := range []string{sectionRoot + "#heading", sectionRoot + "#", sectionRoot + "?id=one", "https://127.0.0.1/", "https://host.local/", "https://docs.example.com/manual/../"} {
		if _, err := CanonicalSectionRoot(root); err == nil {
			t.Fatal("accepted unsafe root", root)
		}
		if SectionContains(root, sectionOne) {
			t.Fatal("invalid root accepted by scope", root)
		}
	}
	if _, err := CanonicalSectionRoot("https://partners.google.com/manual/"); err != nil {
		t.Fatal("explicit section policy refused configured domain", err)
	}
	if got, err := CanonicalURL("https://partners.google.com/manual/"); err != nil || got != "https://partners.google.com/manual/" {
		t.Fatal("publisher-specific anonymous admission rule remained", got, err)
	}
	if !SectionContains("https://docs.example.com/", sectionOne) || SectionContains("https://docs.example.com/manual/start.html", sectionOne) {
		t.Fatal("root scope convention changed")
	}
}

func TestSectionPreviewApprovalBrowserBindingAndDuplicate(t *testing.T) {
	e, clock := sectionEngine(t)
	if _, err := e.PreviewSection(testContext, "Personal", sectionRoot); err == nil {
		t.Fatal("preview without a selected browser was accepted")
	}
	id := previewSection(t, e, "Personal")
	if duplicate, err := e.PreviewSection(testContext, "Personal", sectionRoot); err != nil || duplicate != id {
		t.Fatal("double submission created duplicate", duplicate, err)
	}
	s := snapshot(t, e)
	if s.Counts.Total != 0 || len(s.Sections) != 1 || s.Sections[0].State != "previewing" || s.Sections[0].ScopeURL != "https://docs.example.com/manual/" {
		t.Fatal(s)
	}
	if origins, err := e.Origins(testContext); err != nil || len(origins) != 1 || origins[0] != sectionOrigin {
		t.Fatal("new source cannot request site permission", origins, err)
	}
	if r := sectionPoll(e, otherSectionBrowser, sectionOrigin); r.Type != "idle" {
		t.Fatal("other browser received section", r)
	}
	if r := sectionPoll(e, sectionBrowser); r.Type != "idle" {
		t.Fatal("ungranted source leased", r)
	}
	j := sectionJob(t, e, clock, sectionBrowser)
	if j.URL != sectionRoot || !j.Section.Discover {
		t.Fatal(j)
	}
	wrong := sectionResult(e, otherSectionBrowser, j, protocol.Result{OK: true, DiscoveredURLs: []string{sectionOne}})
	if wrong.Type != "error" {
		t.Fatal("cross-browser result accepted", wrong)
	}
	discoveryResult(t, e, j, sectionOne, sectionTwo, sectionOne)
	s = snapshot(t, e)
	if s.Counts.Total != 0 || s.Sections[0].State != "ready" || s.Sections[0].Discovered != 2 || s.Sections[0].Selected != 0 {
		t.Fatal("preview downloaded pages", s)
	}
	*clock = clock.Add(11 * time.Second)
	if r := sectionPoll(e, sectionBrowser, sectionOrigin); r.Type != "idle" {
		t.Fatal("article queued without approval", r)
	}
	if err := e.ApproveSection(testContext, id); err != nil {
		t.Fatal(err)
	}
	if err := e.AddDocument(testContext, id, sectionOne); err == nil {
		t.Fatal("anonymous insert into section permitted")
	}
	for range 2 {
		articleResult(t, e, sectionJob(t, e, clock, sectionBrowser), 20)
	}
	s = snapshot(t, e)
	if s.Sections[0].Completed != 2 || s.Sections[0].Saved != 2 || s.Counts.Indexed != 2 {
		t.Fatal(s)
	}
	for _, d := range s.Documents {
		if !d.Section || d.Revision != 1 {
			t.Fatal(d)
		}
		if err := e.StopDocument(testContext, d.ID); err == nil {
			t.Fatal("individual stopping undermined section")
		}
	}
	if duplicate, err := e.PreviewSection(testContext, "Personal", sectionRoot); err != nil || duplicate != id {
		t.Fatal("active section duplicated", duplicate, err)
	}
}

func TestSectionRefreshRetiresAndReactivatesWithoutLosingHistory(t *testing.T) {
	e, clock := sectionEngine(t)
	id := previewSection(t, e, "Account A")
	discoveryResult(t, e, sectionJob(t, e, clock, sectionBrowser), sectionOne, sectionTwo)
	if err := e.ApproveSection(testContext, id); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		articleResult(t, e, sectionJob(t, e, clock, sectionBrowser), 20)
	}
	original := snapshot(t, e).Documents
	if err := e.RefreshSection(testContext, id); err != nil {
		t.Fatal(err)
	}
	j := sectionJob(t, e, clock, sectionBrowser)
	if !j.Section.Discover {
		t.Fatal("discovery must precede queued articles", j)
	}
	discoveryResult(t, e, j, sectionOne)
	articleResult(t, e, sectionJob(t, e, clock, sectionBrowser), 20)
	s := snapshot(t, e)
	if s.Sections[0].Discovered != 1 || s.Sections[0].Unchanged != 1 || s.Counts.Total != 1 {
		t.Fatal(s)
	}
	for _, d := range original {
		if _, err := os.Stat(filepath.Join(e.home, "library", d.Filename)); err != nil {
			t.Fatal("retirement deleted saved export", err)
		}
	}
	if err := e.RefreshSection(testContext, id); err != nil {
		t.Fatal(err)
	}
	discoveryResult(t, e, sectionJob(t, e, clock, sectionBrowser))
	s = snapshot(t, e)
	if s.Sections[0].Discovered != 1 || s.Sections[0].Error == "" {
		t.Fatal("empty scan replaced good membership", s)
	}
	articleResult(t, e, sectionJob(t, e, clock, sectionBrowser), 20)
	if err := e.RefreshSection(testContext, id); err != nil {
		t.Fatal(err)
	}
	discoveryResult(t, e, sectionJob(t, e, clock, sectionBrowser), sectionOne, sectionTwo)
	for range 2 {
		articleResult(t, e, sectionJob(t, e, clock, sectionBrowser), 20)
	}
	s = snapshot(t, e)
	if s.Counts.Total != 2 || s.Sections[0].Completed != 2 {
		t.Fatal(s)
	}
	for i, d := range s.Documents {
		if d.ID != original[i].ID || d.Revision != 1 {
			t.Fatal("reactivation replaced document identity/history", d)
		}
	}
}

func TestSectionAccountIsolationAndSourcePause(t *testing.T) {
	e, clock := sectionEngine(t)
	first := previewSection(t, e, "Account A")
	discoveryResult(t, e, sectionJob(t, e, clock, sectionBrowser), sectionOne)
	if err := e.ApproveSection(testContext, first); err != nil {
		t.Fatal(err)
	}
	articleResult(t, e, sectionJob(t, e, clock, sectionBrowser), 20)
	second := previewSection(t, e, "Account B")
	discoveryResult(t, e, sectionJob(t, e, clock, sectionBrowser), sectionOne)
	if err := e.ApproveSection(testContext, second); err != nil {
		t.Fatal(err)
	}
	articleResult(t, e, sectionJob(t, e, clock, sectionBrowser), 30)
	s := snapshot(t, e)
	if len(s.Documents) != 2 || s.Documents[0].ID == s.Documents[1].ID || s.Documents[0].Filename == s.Documents[1].Filename {
		t.Fatal("account histories collapsed", s)
	}
	for _, d := range s.Documents {
		if d.Revision != 1 {
			t.Fatal(d)
		}
	}
	if err := e.RefreshSection(testContext, first); err != nil {
		t.Fatal(err)
	}
	j := sectionJob(t, e, clock, sectionBrowser)
	if r := sectionResult(e, sectionBrowser, j, protocol.Result{OK: false, ErrorCode: "auth_required", Error: "Sign in using the selected browser"}); r.Type != "ack" {
		t.Fatal(r)
	}
	if err := e.Pause(testContext, false); err != nil {
		t.Fatal(err)
	}
	s = snapshot(t, e)
	var sourceID string
	for _, source := range s.Sources {
		if source.Scope == first {
			sourceID = source.ID
			if source.BlockedReason == "" {
				t.Fatal("global resume removed section authorization pause")
			}
		} else if source.BlockedReason != "" {
			t.Fatal("source failure contaminated another account", source)
		}
	}
	if err := e.RefreshSection(testContext, second); err != nil {
		t.Fatal(err)
	}
	j = sectionJob(t, e, clock, sectionBrowser)
	discoveryResult(t, e, j, sectionOne)
	articleResult(t, e, sectionJob(t, e, clock, sectionBrowser), 30)
	if err := e.PauseSource(testContext, sourceID, false); err != nil {
		t.Fatal(err)
	}
	if err := e.PauseSource(testContext, sourceID, true); err != nil {
		t.Fatal(err)
	}
	*clock = clock.Add(11 * time.Second)
	if r := sectionPoll(e, sectionBrowser, sectionOrigin); r.Type != "idle" {
		t.Fatal("paused section leased", r)
	}
	if err := e.PauseSource(testContext, sourceID, false); err != nil {
		t.Fatal(err)
	}
	discoveryResult(t, e, sectionJob(t, e, clock, sectionBrowser), sectionOne)
	articleResult(t, e, sectionJob(t, e, clock, sectionBrowser), 20)
}

func sourceForSection(t *testing.T, e *Engine, id string) SourceStatus {
	t.Helper()
	for _, source := range snapshot(t, e).Sources {
		if source.Scope == id {
			return source
		}
	}
	t.Fatal("section source missing", id)
	return SourceStatus{}
}

func countSectionJobs(t *testing.T, e *Engine, id string) (total, active int) {
	t.Helper()
	if err := e.db.QueryRow("SELECT count(*),COALESCE(sum(state IN('pending','running')),0) FROM jobs WHERE section_id=?", id).Scan(&total, &active); err != nil {
		t.Fatal(err)
	}
	return
}

func TestSourceResumeRetriesTerminalPreviewAtomically(t *testing.T) {
	e, clock := sectionEngine(t)
	id := previewSection(t, e, "Account A")
	j := sectionJob(t, e, clock, sectionBrowser)
	if r := sectionResult(e, sectionBrowser, j, protocol.Result{OK: false, ErrorCode: "auth_required", Error: "Sign in using the selected browser"}); r.Type != "ack" {
		t.Fatal(r)
	}
	source := sourceForSection(t, e, id)
	if source.BlockedReason == "" {
		t.Fatal("preview did not block source")
	}
	// A queue write failure must roll back the authorization-state transition.
	if _, err := e.db.Exec("CREATE TRIGGER fail_resume_job BEFORE INSERT ON jobs BEGIN SELECT RAISE(ABORT,'injected queue failure'); END"); err != nil {
		t.Fatal(err)
	}
	if err := e.PauseSource(testContext, source.ID, false); err == nil {
		t.Fatal("injected queue failure was not surfaced")
	}
	if s := snapshot(t, e); s.Sections[0].State != "failed" || sourceForSection(t, e, id).BlockedReason == "" {
		t.Fatal("failed resume partially committed", s)
	}
	if _, active := countSectionJobs(t, e, id); active != 0 {
		t.Fatal("partial queue committed", active)
	}
	if _, err := e.db.Exec("DROP TRIGGER fail_resume_job"); err != nil {
		t.Fatal(err)
	}
	if err := e.PauseSource(testContext, source.ID, false); err != nil {
		t.Fatal(err)
	}
	if s := snapshot(t, e); s.Sections[0].State != "previewing" || s.Counts.Total != 0 || sourceForSection(t, e, id).BlockedReason != "" {
		t.Fatal(s)
	}
	if total, active := countSectionJobs(t, e, id); total != 2 || active != 1 {
		t.Fatal("preview retry missing", total, active)
	}
	if err := e.PauseSource(testContext, source.ID, false); err != nil {
		t.Fatal(err)
	}
	if total, active := countSectionJobs(t, e, id); total != 2 || active != 1 {
		t.Fatal("unblocked resume added work", total, active)
	}
	discoveryResult(t, e, sectionJob(t, e, clock, sectionBrowser), sectionOne)
	if s := snapshot(t, e); s.Sections[0].State != "ready" || s.Counts.Total != 0 {
		t.Fatal("resume implicitly approved preview", s)
	}
}

func TestSourceResumeRetriesFailedMemberAndPreservesOtherCooldown(t *testing.T) {
	e, clock := sectionEngine(t)
	id := previewSection(t, e, "Account A")
	discoveryResult(t, e, sectionJob(t, e, clock, sectionBrowser), sectionOne, sectionTwo)
	if err := e.ApproveSection(testContext, id); err != nil {
		t.Fatal(err)
	}
	failed := sectionJob(t, e, clock, sectionBrowser)
	if r := sectionResult(e, sectionBrowser, failed, protocol.Result{OK: false, ErrorCode: "access_denied", Error: "Review access in the selected browser"}); r.Type != "ack" {
		t.Fatal(r)
	}
	other := previewSection(t, e, "Account B")
	limited := sectionJob(t, e, clock, sectionBrowser)
	if r := sectionResult(e, sectionBrowser, limited, protocol.Result{OK: false, ErrorCode: "rate_limited", Error: "Publisher asked to wait"}); r.Type != "ack" {
		t.Fatal(r)
	}
	otherSource := sourceForSection(t, e, other)
	if otherSource.BlockedReason == "" || otherSource.BlockedUntil == "—" {
		t.Fatal(otherSource)
	}
	var retryAt int64
	if err := e.db.QueryRow("SELECT available_at FROM jobs WHERE id=?", limited.ID).Scan(&retryAt); err != nil {
		t.Fatal(err)
	}
	source := sourceForSection(t, e, id)
	if err := e.PauseSource(testContext, source.ID, false); err != nil {
		t.Fatal(err)
	}
	if total, active := countSectionJobs(t, e, id); total != 5 || active != 3 {
		t.Fatal("resume did not queue root and deduplicated members", total, active)
	}
	if got := sourceForSection(t, e, other); got.BlockedReason != otherSource.BlockedReason || got.BlockedUntil != otherSource.BlockedUntil {
		t.Fatal("different account cooldown was cleared", got)
	}
	if err := e.PauseSource(testContext, source.ID, false); err != nil {
		t.Fatal(err)
	}
	if total, active := countSectionJobs(t, e, id); total != 5 || active != 3 {
		t.Fatal("repeated resume duplicated jobs", total, active)
	}
	if err := e.PauseSource(testContext, otherSource.ID, false); err != nil {
		t.Fatal(err)
	}
	if got := sourceForSection(t, e, other); got.BlockedReason != otherSource.BlockedReason || got.BlockedUntil != otherSource.BlockedUntil {
		t.Fatal("resume shortened timed cooldown", got)
	}
	var after int64
	if err := e.db.QueryRow("SELECT available_at FROM jobs WHERE id=?", limited.ID).Scan(&after); err != nil || after != retryAt {
		t.Fatal("queued rate-limit deadline changed", after, err)
	}
	j := sectionJob(t, e, clock, sectionBrowser)
	if !j.Section.Discover {
		t.Fatal("old pending member overtook resumed discovery", j)
	}
	discoveryResult(t, e, j, sectionOne, sectionTwo)
	for range 2 {
		articleResult(t, e, sectionJob(t, e, clock, sectionBrowser), 20)
	}
	if s := snapshot(t, e); s.Counts.Indexed != 2 {
		t.Fatal("failed acquisition did not recover after source resume", s)
	}
	if err := e.PauseSource(testContext, source.ID, false); err != nil {
		t.Fatal(err)
	}
	if total, active := countSectionJobs(t, e, id); total != 5 || active != 0 {
		t.Fatal("unblocked completed source started another run", total, active)
	}
}

func TestSectionRestartRecoveryAndStop(t *testing.T) {
	e, clock := sectionEngine(t)
	id := previewSection(t, e, "Account A")
	old := sectionJob(t, e, clock, sectionBrowser)
	home := e.home
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	restarted, err := Open(home, DesktopConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	restarted.now = func() time.Time { return *clock }
	if s := snapshot(t, restarted); len(s.Browsers) != 0 || s.Sections[0].BrowserID != sectionBrowser {
		t.Fatal(s)
	}
	if r := sectionResult(restarted, sectionBrowser, old, protocol.Result{OK: true, DiscoveredURLs: []string{sectionOne}}); r.Type != "error" {
		t.Fatal("old process lease survived", r)
	}
	*clock = clock.Add(11 * time.Second)
	if r := sectionPoll(restarted, otherSectionBrowser, sectionOrigin); r.Type != "idle" {
		t.Fatal("restart reassigned browser", r)
	}
	discoveryResult(t, restarted, sectionJob(t, restarted, clock, sectionBrowser), sectionOne)
	if err = restarted.ApproveSection(testContext, id); err != nil {
		t.Fatal(err)
	}
	j := sectionJob(t, restarted, clock, sectionBrowser)
	if err = restarted.StopSection(testContext, id); err != nil {
		t.Fatal(err)
	}
	if r := sectionResult(restarted, sectionBrowser, j, protocol.Result{OK: true, Title: "Late result", Markdown: content(20), Metrics: protocol.Metrics{TextChars: 1000}}); r.Type != "error" {
		t.Fatal("stopped section result committed", r)
	}
	if origins, err := restarted.Origins(testContext); err != nil || len(origins) != 0 {
		t.Fatal(origins, err)
	}
	if err = restarted.Tick(testContext, clock.Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if s := snapshot(t, restarted); s.Counts.Total != 0 || s.Sections[0].State != "stopped" {
		t.Fatal(s)
	}
}

func TestSectionInvalidDiscoveryDoesNotChangePreview(t *testing.T) {
	e, clock := sectionEngine(t)
	id := previewSection(t, e, "Account A")
	discoveryResult(t, e, sectionJob(t, e, clock, sectionBrowser), sectionOne)
	if err := e.RefreshSection(testContext, id); err != nil {
		t.Fatal(err)
	}
	discoveryResult(t, e, sectionJob(t, e, clock, sectionBrowser), sectionTwo, "https://docs.example.com/outside")
	s := snapshot(t, e)
	if s.Sections[0].State != "failed" || len(s.Sections[0].CandidateURLs) != 1 || s.Sections[0].CandidateURLs[0] != sectionOne {
		t.Fatal("invalid scan partially committed", s)
	}
	if err := e.ApproveSection(testContext, id); err == nil {
		t.Fatal("failed preview approved")
	}
	if err := e.RefreshSection(testContext, id); err != nil {
		t.Fatal(err)
	}
	oversized := make([]string, 1001)
	for i := range oversized {
		oversized[i] = sectionOne
	}
	discoveryResult(t, e, sectionJob(t, e, clock, sectionBrowser), oversized...)
	if s = snapshot(t, e); s.Sections[0].Discovered != 1 || !strings.Contains(s.Sections[0].Error, "1000") {
		t.Fatal("truncated/oversized scan replaced preview", s)
	}
}

func TestRestartSectionAndRetryOnlyFailedPages(t *testing.T) {
	e, clock := sectionEngine(t)
	id := previewSection(t, e, "Account A")
	discoveryResult(t, e, sectionJob(t, e, clock, sectionBrowser), sectionOne, sectionTwo)
	if err := e.ApproveSection(testContext, id); err != nil {
		t.Fatal(err)
	}
	first := sectionJob(t, e, clock, sectionBrowser)
	articleResult(t, e, first, 90)
	bad := sectionJob(t, e, clock, sectionBrowser)
	if r := sectionResult(e, sectionBrowser, bad, protocol.Result{ErrorCode: "incomplete", Error: "Missing article list"}); r.Type != "ack" {
		t.Fatal(r)
	}
	s := snapshot(t, e)
	if len(s.Sections[0].Failures) != 1 || s.Sections[0].Failures[0].URL != bad.URL || s.Sections[0].Error != "" {
		t.Fatal("article failure should be shown on that page only", s.Sections[0])
	}
	if count, err := e.RetryFailedSectionPages(testContext, id); count != 1 || err != nil {
		t.Fatalf("retry = %d, %v", count, err)
	}
	if count, err := e.RetryFailedSectionPages(testContext, id); count != 0 || err != nil {
		t.Fatalf("duplicate retry = %d, %v", count, err)
	}
	s = snapshot(t, e)
	if s.Sections[0].Pending != 1 || s.Sections[0].Saved != 1 {
		t.Fatal("retry affected a successful page", s.Sections[0])
	}
	retry := sectionJob(t, e, clock, sectionBrowser)
	if retry.URL != bad.URL || retry.ID == bad.ID {
		t.Fatal("retry did not create a fresh attempt for the failed page", retry)
	}
	if err := e.StopSection(testContext, id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.PreviewSection(testContext, "Account A", sectionRoot); err == nil {
		t.Fatal("preview created a duplicate stopped section")
	}
	if err := e.RestartSection(testContext, id); err != nil {
		t.Fatal(err)
	}
	if err := e.RestartSection(testContext, id); err != nil {
		t.Fatal(err)
	}
	s = snapshot(t, e)
	if len(s.Sections) != 1 || s.Sections[0].ID != id || s.Sections[0].BrowserID != sectionBrowser || s.Sections[0].Saved != 1 || s.Sections[0].Pending != 2 {
		t.Fatal("restart did not reuse the section and its saved page", s.Sections)
	}
	if r := sectionResult(e, sectionBrowser, retry, protocol.Result{ErrorCode: "incomplete"}); r.Type != "error" {
		t.Fatal("cancelled lease survived restart", r)
	}
	rescan := sectionJob(t, e, clock, sectionBrowser)
	discoveryResult(t, e, rescan, sectionOne, sectionTwo)
}

func TestRestartCancelledPreviewStillRequiresApproval(t *testing.T) {
	e, clock := sectionEngine(t)
	id := previewSection(t, e, "Account A")
	discoveryResult(t, e, sectionJob(t, e, clock, sectionBrowser), sectionOne)
	if err := e.StopSection(testContext, id); err != nil {
		t.Fatal(err)
	}
	if err := e.RestartSection(testContext, id); err != nil {
		t.Fatal(err)
	}
	discoveryResult(t, e, sectionJob(t, e, clock, sectionBrowser), sectionOne)
	s := snapshot(t, e)
	if len(s.Sections) != 1 || s.Sections[0].State != "ready" || s.Counts.Total != 0 {
		t.Fatal("restart bypassed approval", s.Sections)
	}
}
