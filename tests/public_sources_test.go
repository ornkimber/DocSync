package tests

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"docsync/internal/core"
	"docsync/internal/protocol"
)

const publicGuide = "https://docs.example.org/guide/start"

func TestPublicURLBoundaryRejectsCredentialsPrivateTargetsAndAmbiguousQueries(t *testing.T) {
	for raw, expected := range map[string]string{
		"https://Docs.Example.org/guide/":                    "https://docs.example.org/guide/",
		publicGuide + "#section":                             publicGuide,
		publicGuide + "?version=v1&lang=en":                  publicGuide + "?version=v1&lang=en",
		publicGuide + "?hl=zh-CN&lang=en":                    publicGuide + "?hl=zh-CN&lang=en",
		"https://source.android.com/docs/?title=Guide&hl=en": "https://source.android.com/docs/?title=Guide&hl=en",
		"https://partners.google.com/manual/":                "https://partners.google.com/manual/",
	} {
		if actual, err := core.CanonicalURL(raw); err != nil || actual != expected {
			t.Errorf("canonical %q = %q, %v; want %q", raw, actual, err, expected)
		}
	}
	for _, raw := range []string{
		"https://127.0.0.1/docs", "https://[::1]/docs", "https://0x7f.0x0.0x0.0x1/docs", "https://router.home.arpa/docs",
		"https://docs.corp/guide", "https://user:pass@docs.example.org/guide", "https://docs.example.org:8443/guide",
		publicGuide + "?token=secret", publicGuide + "?authuser=1", publicGuide + "?version=v1&version=v2",
		publicGuide + "?page=../private", publicGuide + "?page=%2Fprivate", publicGuide + "#/private", publicGuide + "#!/private",
	} {
		if actual, err := core.CanonicalURL(raw); err == nil {
			t.Errorf("accepted unsafe/ambiguous public URL %q as %q", raw, actual)
		}
	}
}

func grantedPoll(t *testing.T, e *core.Engine, home string, origins []string) protocol.Response {
	t.Helper()
	advance(t, home, "UPDATE settings SET value='0' WHERE key='next_dispatch'; UPDATE jobs SET available_at=0 WHERE state='pending'")
	return e.Handle(context.Background(), protocol.Request{V: 1, ID: "public-poll", Type: "poll", ClientID: "qa-worker", Origins: origins})
}

func TestExplicitPublicOriginsAndManagedDocumentsSurviveRestart(t *testing.T) {
	ctx := context.Background()
	c := config(architecture)
	c.Collections = append(c.Collections, core.CollectionConfig{ID: "reference", Name: "Reference", Interval: "24h"})
	home := t.TempDir()
	e, err := core.Open(home, c)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = e.Close() }()
	if err = e.AddDocument(ctx, "reference", publicGuide); err != nil {
		t.Fatal(err)
	}
	if err = e.AddDocument(ctx, "aosp", publicGuide); err == nil {
		t.Fatal("same exact URL silently moved to another collection")
	}
	if err = e.AddDocument(ctx, "missing", "https://docs.example.org/guide/other"); err == nil {
		t.Fatal("unknown collection accepted")
	}
	origins, err := e.Origins(ctx)
	if err != nil || len(origins) != 2 || !slices.Contains(origins, "https://source.android.com") || !slices.Contains(origins, "https://docs.example.org") {
		t.Fatalf("configured source discovery: %v, %v", origins, err)
	}
	if got := e.Handle(ctx, protocol.Request{V: 1, ID: "sources", Type: "sources", ClientID: "qa-public"}); got.Type != "sources" || len(got.Origins) != 2 {
		t.Fatalf("sources contract: %+v", got)
	}
	syncNow(t, e)
	for _, grants := range [][]string{{}, {"https://unconfigured.example.net"}} {
		if got := grantedPoll(t, e, home, grants); got.Type != "idle" {
			t.Fatalf("ungranted work dispatched for %v: %+v", grants, got)
		}
	}
	if got := grantedPoll(t, e, home, nil); got.Type != "idle" {
		t.Fatalf("missing grants supplied implicit publisher access: %+v", got)
	}
	first := grantedPoll(t, e, home, []string{"https://source.android.com"})
	if first.Type != "job" || first.Job == nil || first.Job.URL != architecture {
		t.Fatalf("explicit grant did not lease configured document: %+v", first)
	}
	if got := submit(e, *first.Job, content(architecture, "AOSP reference")); got.Type != "ack" {
		t.Fatal(got)
	}
	if got := grantedPoll(t, e, home, nil); got.Type != "idle" {
		t.Fatalf("legacy client received new public origin: %+v", got)
	}
	granted := grantedPoll(t, e, home, []string{"https://docs.example.org"})
	if granted.Type != "job" || granted.Job == nil || granted.Job.URL != publicGuide {
		t.Fatalf("explicit public grant did not lease exact configured URL: %+v", granted)
	}
	if got := submit(e, *granted.Job, content(publicGuide, "Public reference content")); got.Type != "ack" {
		t.Fatal(got)
	}
	for _, doc := range snapshot(t, e).Documents {
		if doc.URL != publicGuide {
			continue
		}
		if doc.Collection != "reference" || doc.Revision != 1 {
			t.Fatalf("wrong collection/revision: %+v", doc)
		}
		data, readErr := os.ReadFile(filepath.Join(home, "library", filepath.FromSlash(doc.Filename)))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if !strings.Contains(string(data), publicGuide) || strings.Contains(string(data), "https://source.android.com/license") {
			t.Fatal("generic export has missing provenance or false AOSP license attribution")
		}
	}
	if err = e.Close(); err != nil {
		t.Fatal(err)
	}
	// The original configuration does not contain the added URL, and this
	// restart also omits its collection: dashboard-managed state must survive.
	e, err = core.Open(home, config(architecture))
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, doc := range snapshot(t, e).Documents {
		if doc.URL == publicGuide {
			found = doc.Revision == 1 && doc.Collection == "reference"
		}
	}
	if !found {
		t.Fatal("dashboard-managed document or collection lost after restart")
	}
	if err = e.Sync(ctx, "reference"); err != nil {
		t.Fatal(err)
	}
	repeated := grantedPoll(t, e, home, []string{"https://docs.example.org"})
	if repeated.Job == nil || repeated.Job.URL != publicGuide {
		t.Fatalf("managed document cannot be synchronized: %+v", repeated)
	}
	if got := submit(e, *repeated.Job, content(publicGuide, "Public reference content")); got.Type != "ack" {
		t.Fatal(got)
	}
	for _, doc := range snapshot(t, e).Documents {
		if doc.URL == publicGuide && doc.Revision != 1 {
			t.Fatal("unchanged managed document created extra revision")
		}
	}
}

func TestPublicRestrictionDoesNotBlockAnotherConfiguredOrigin(t *testing.T) {
	e, home := engine(t, architecture, publicGuide)
	syncNow(t, e)
	first := grantedPoll(t, e, home, []string{"https://docs.example.org"})
	if first.Job == nil || first.Job.URL != publicGuide {
		t.Fatalf("public lease: %+v", first)
	}
	if got := submit(e, *first.Job, protocol.Result{OK: false, URL: publicGuide, ErrorCode: "access_denied", Error: "Public fixture denied acquisition"}); got.Type != "ack" {
		t.Fatal(got)
	}
	if got := grantedPoll(t, e, home, []string{"https://docs.example.org"}); got.Type != "idle" {
		t.Fatalf("blocked source still dispatched: %+v", got)
	}
	next := grantedPoll(t, e, home, []string{"https://source.android.com", "https://docs.example.org"})
	if next.Job == nil || next.Job.URL != architecture {
		t.Fatalf("unrelated configured source blocked: %+v", next)
	}
	if got := submit(e, *next.Job, content(architecture, "Unrelated origin remains available")); got.Type != "ack" {
		t.Fatal(got)
	}
}

func TestWireEmptyOriginsDoesNotBecomeLegacyGrant(t *testing.T) {
	e, home := engine(t, architecture)
	syncNow(t, e)
	var request protocol.Request
	if err := json.Unmarshal([]byte(`{"v":1,"id":"empty","type":"poll","client_id":"qa","origins":[]}`), &request); err != nil {
		t.Fatal(err)
	}
	if request.Origins == nil {
		t.Fatal("explicit empty permissions became legacy omission")
	}
	if got := e.Handle(context.Background(), request); got.Type != "idle" {
		t.Fatalf("empty capability set leased work: %+v", got)
	}
	if got := grantedPoll(t, e, home, nil); got.Type != "idle" {
		t.Fatalf("omitted permissions supplied implicit access: %+v", got)
	}
	if got := grantedPoll(t, e, home, []string{"https://source.android.com"}); got.Job == nil || got.Job.URL != architecture {
		t.Fatalf("explicit permission did not lease configured work: %+v", got)
	}
}

func TestStoppingManagedPublicDocumentFencesWorkAndRetainsExport(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	e, err := core.Open(home, core.DesktopConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = e.Close() }()
	if err = e.AddDocument(ctx, "docs", publicGuide); err != nil {
		t.Fatal(err)
	}
	first := grantedPoll(t, e, home, []string{"https://docs.example.org"})
	if first.Job == nil {
		t.Fatalf("new managed document not pending: %+v", first)
	}
	if got := submit(e, *first.Job, content(publicGuide, "Retained public reference")); got.Type != "ack" {
		t.Fatal(got)
	}
	doc := snapshot(t, e).Documents[0]
	filename := filepath.Join(home, "library", filepath.FromSlash(doc.Filename))
	before, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	syncNow(t, e)
	leased := grantedPoll(t, e, home, []string{"https://docs.example.org"})
	if leased.Job == nil {
		t.Fatalf("expected active acquisition: %+v", leased)
	}
	if err = e.StopDocument(ctx, doc.ID); err != nil {
		t.Fatal(err)
	}
	if got := submit(e, *leased.Job, content(publicGuide, "Late replacement must not commit")); got.Type != "error" {
		t.Fatalf("stopped document accepted active result: %+v", got)
	}
	if err = e.Close(); err != nil {
		t.Fatal(err)
	}
	e, err = core.Open(home, core.DesktopConfig())
	if err != nil {
		t.Fatal(err)
	}
	if got := snapshot(t, e); got.Counts.Total != 0 {
		t.Fatalf("stopped source silently reactivated: %+v", got.Documents)
	}
	origins, err := e.Origins(ctx)
	if err != nil || len(origins) != 0 {
		t.Fatalf("stopped source remains in permission discovery: %v %v", origins, err)
	}
	after, err := os.ReadFile(filename)
	if err != nil || string(after) != string(before) {
		t.Fatalf("stopping deleted or changed retained export: %v", err)
	}
	if err = e.AddDocument(ctx, "docs", publicGuide); err != nil {
		t.Fatal(err)
	}
	restored := snapshot(t, e).Documents[0]
	if restored.ID != doc.ID || restored.Revision != 1 {
		t.Fatalf("reenabling lost identity/history: %+v", restored)
	}
}

func TestLanguageSelectorIdentityCannotReplaceBareDocument(t *testing.T) {
	const bare = "https://source.android.com/docs/compatibility/overview"
	const translated = bare + "?hl=zh-CN"
	if got, err := core.CanonicalURL(translated); err != nil || got != translated {
		t.Fatalf("explicit language identity changed: %q %v", got, err)
	}
	e, home := engine(t, bare, translated)
	pollGranted := func() protocol.Response {
		return grantedPoll(t, e, home, []string{"https://source.android.com"})
	}
	if response := e.Handle(context.Background(), protocol.Request{V: 1, ID: "locale-sources", Type: "sources", ClientID: "qa-worker"}); response.Type != "sources" {
		t.Fatalf("server did not advertise configured origin: %+v", response)
	}
	syncNow(t, e)
	if got := grantedPoll(t, e, home, nil); got.Type != "idle" {
		t.Fatal("omitted origin grants leased work", got)
	}
	first := pollGranted()
	if first.Job == nil || first.Job.URL != bare {
		t.Fatalf("expected first configured identity: %+v", first)
	}
	if got := submit(e, *first.Job, content(bare, "English compatibility reference")); got.Type != "ack" {
		t.Fatal(got)
	}
	if got := grantedPoll(t, e, home, nil); got.Type != "idle" {
		t.Fatalf("legacy client received translated identity: %+v", got)
	}
	current := pollGranted()
	if current.Job == nil || current.Job.URL != translated {
		t.Fatalf("translated lease not available to current client: %+v", current)
	}
	if got := submit(e, *current.Job, content(translated, "Explicitly selected translated compatibility reference")); got.Type != "ack" {
		t.Fatal(got)
	}
	syncNow(t, e)
	first = pollGranted()
	if first.Job == nil || first.Job.URL != bare {
		t.Fatal("bare identity lost on repeated scheduling")
	}
	if got := submit(e, *first.Job, content(bare, "English compatibility reference")); got.Type != "ack" {
		t.Fatal(got)
	}
	current = pollGranted()
	if current.Job == nil || current.Job.URL != translated {
		t.Fatal("translated identity lost on repeated scheduling")
	}
	if got := submit(e, *current.Job, content(bare, "Wrong bare response must not overwrite translation")); got.Type != "ack" {
		t.Fatal(got)
	}
	for _, doc := range snapshot(t, e).Documents {
		if doc.Revision != 1 {
			t.Fatalf("language mismatch changed stored revision: %+v", doc)
		}
		if doc.URL == bare && doc.Status != "current" {
			t.Fatalf("translation failure altered bare document: %+v", doc)
		}
		if doc.URL == translated && (doc.Status != "failed" || doc.Error == "") {
			t.Fatalf("language mismatch was not diagnosed: %+v", doc)
		}
	}
}
