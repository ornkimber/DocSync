package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"docsync/internal/protocol"
)

func TestLanguageSelectorsUseOnePublisherIndependentPolicy(t *testing.T) {
	for _, origin := range []string{"https://source.android.com", "https://docs.example.com", "https://partners.google.com"} {
		for _, query := range []string{"hl=en", "hl=zh-CN", "lang=pt_BR", "hl=en&lang=ja", "lang=en&hl=en", "title=Guide&hl=en", "hl=en-123456789"} {
			for _, path := range []string{"/", "/guide", "/guide/"} {
				want := origin + path + "?" + query
				if got, err := CanonicalURL(want + "#intro"); err != nil || got != want {
					t.Fatal("publisher-specific policy changed identity", got, err, want)
				}
			}
		}
		for _, query := range []string{"hl=", "hl=%65n", "hl=en+US", "hl=en&hl=ja", "HL=en", "hl=en&authuser=1", "hl=../../secret", "hl=en&"} {
			if _, err := CanonicalURL(origin + "/guide?" + query); err == nil {
				t.Fatal("accepted unsafe selector", origin, query)
			}
		}
	}
}

func TestOriginlessPollCannotAcquireAnyDocument(t *testing.T) {
	e, err := Open(t.TempDir(), DesktopConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	now := time.Now()
	e.now = func() time.Time { return now }
	localized := testURL + "?hl=zh-CN"
	if err = e.AddDocument(testContext, "docs", localized); err != nil {
		t.Fatal(err)
	}
	legacy := request("poll")
	legacy.Origins = nil
	if response := e.Handle(testContext, legacy); response.Type != "idle" {
		t.Fatal("legacy worker leased locale", response)
	}
	s := snapshot(t, e)
	if !s.LegacyBrowser || s.Counts.Pending != 1 || s.Jobs[0].Attempts != 0 {
		t.Fatal("localized wait consumed an attempt", s)
	}
	now = now.Add(time.Second)
	if err = e.AddDocument(testContext, "docs", testURL); err != nil {
		t.Fatal(err)
	}
	response := e.Handle(testContext, legacy)
	if response.Type != "idle" {
		t.Fatal("origin-less worker received an implicit publisher grant", response)
	}
	modern := request("poll")
	modern.Origins = []string{}
	if response = e.Handle(testContext, modern); response.Type != "idle" {
		t.Fatal(response)
	}
	if snapshot(t, e).LegacyBrowser {
		t.Fatal("explicit empty grants marked legacy")
	}
	modern.Origins = []string{"https://source.android.com"}
	response = e.Handle(testContext, modern)
	if response.Type != "job" || response.Job.URL != localized || snapshot(t, e).LegacyBrowser {
		t.Fatal("explicitly granted document required a publisher capability", response)
	}
}

func TestLegacyBrowserHintExpiresAndDoesNotCrossClients(t *testing.T) {
	e, err := Open(t.TempDir(), DesktopConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	now := time.Now()
	e.now = func() time.Time { return now }
	if s := snapshot(t, e); s.LegacyBrowser {
		t.Fatal("new daemon marked legacy")
	}
	e.Handle(testContext, request("heartbeat"))
	if snapshot(t, e).LegacyBrowser {
		t.Fatal("heartbeat without poll marked legacy")
	}
	legacy := request("poll")
	legacy.Origins = nil
	e.Handle(testContext, legacy)
	if !snapshot(t, e).LegacyBrowser {
		t.Fatal("nil origins not marked legacy")
	}
	heartbeat := request("heartbeat")
	heartbeat.ClientID = "unrelated-client"
	e.Handle(testContext, heartbeat)
	if snapshot(t, e).LegacyBrowser {
		t.Fatal("unrelated client inherited legacy hint")
	}
	modern := request("poll")
	modern.Origins = []string{}
	e.Handle(testContext, modern)
	if snapshot(t, e).LegacyBrowser {
		t.Fatal("latest modern poll did not clear hint")
	}
	e.Handle(testContext, legacy)
	now = now.Add(31 * time.Second)
	if snapshot(t, e).LegacyBrowser {
		t.Fatal("disconnected legacy hint remained active")
	}
	e.Handle(testContext, request("heartbeat"))
	if !snapshot(t, e).LegacyBrowser {
		t.Fatal("fresh same-client heartbeat lost recent legacy hint")
	}
	now = now.Add(100 * time.Second)
	e.Handle(testContext, request("heartbeat"))
	if snapshot(t, e).LegacyBrowser {
		t.Fatal("legacy poll hint did not expire")
	}
	if err = e.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(e.home, DesktopConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if snapshot(t, reopened).LegacyBrowser {
		t.Fatal("legacy hint survived daemon restart")
	}
}

func TestLocalizedRevisionsExportsAndLinksRemainSeparate(t *testing.T) {
	e, err := Open(t.TempDir(), DesktopConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	now := time.Now()
	e.now = func() time.Time { return now }
	urls := []string{testURL, testURL + "?hl=zh-CN", testURL + "?hl=zh-cn"}
	for _, u := range urls {
		if err = e.AddDocument(testContext, "docs", u); err != nil {
			t.Fatal(err)
		}
		now = now.Add(time.Second)
	}
	poll := request("poll")
	poll.Origins = []string{"https://source.android.com"}
	poll.SupportsAOSPLocales = true
	md := content(20) + "\n[English](" + urls[0] + "#intro)\n[中文](" + urls[1] + "#intro)\n[Locale case](" + urls[2] + ")\n"
	accept := func(job *protocol.Job, source, markdown string) {
		t.Helper()
		r := request("result")
		r.JobID = job.ID
		r.LeaseToken = job.LeaseToken
		r.Result = &protocol.Result{OK: true, URL: source, Title: "Architecture overview", Markdown: markdown, Metrics: protocol.Metrics{TextChars: len(markdown)}}
		if response := e.Handle(testContext, r); response.Type != "ack" {
			t.Fatal(response)
		}
	}
	for _, u := range urls {
		response := e.Handle(testContext, poll)
		if response.Type != "job" || response.Job.URL != u {
			t.Fatal(response)
		}
		accept(response.Job, u, md)
		now = now.Add(20 * time.Second)
	}
	s := snapshot(t, e)
	byURL := map[string]DocumentStatus{}
	filenames := map[string]bool{}
	for _, doc := range s.Documents {
		byURL[doc.URL] = doc
		filenames[doc.Filename] = true
		if doc.Revision != 1 {
			t.Fatal(doc)
		}
	}
	if len(byURL) != 3 || len(filenames) != 3 {
		t.Fatal("locale variants collided", s)
	}
	for _, u := range urls {
		data, err := os.ReadFile(filepath.Join(e.home, "library", byURL[u].Filename))
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if !strings.Contains(text, "source_url: "+u+"\n") {
			t.Fatal("locale identity missing from export", text)
		}
		if !strings.Contains(text, "[English]("+filepath.Base(byURL[urls[0]].Filename)+"#intro)") || !strings.Contains(text, "[中文]("+filepath.Base(byURL[urls[1]].Filename)+"#intro)") || !strings.Contains(text, "[Locale case]("+filepath.Base(byURL[urls[2]].Filename)+")") {
			t.Fatal("locale-specific links were conflated", text)
		}
	}
	if err = e.AddDocument(testContext, "docs", urls[1]); err != nil {
		t.Fatal(err)
	}
	response := e.Handle(testContext, poll)
	if response.Type != "job" || response.Job.URL != urls[1] {
		t.Fatal(response)
	}
	accept(response.Job, urls[1], md+"\nLocalized content changed.\n")
	now = now.Add(20 * time.Second)
	for _, doc := range snapshot(t, e).Documents {
		want := 1
		if doc.URL == urls[1] {
			want = 2
		}
		if doc.Revision != want {
			t.Fatal("a language change affected another identity", doc)
		}
	}
	if err = e.AddDocument(testContext, "docs", urls[2]); err != nil {
		t.Fatal(err)
	}
	response = e.Handle(testContext, poll)
	if response.Type != "job" || response.Job.URL != urls[2] {
		t.Fatal(response)
	}
	accept(response.Job, urls[1], md)
	for _, doc := range snapshot(t, e).Documents {
		if doc.URL == urls[2] && (doc.Revision != 1 || doc.Status != "failed") {
			t.Fatal("different locale result was committed", doc)
		}
	}
}

func TestLegacyLocaleFlagDoesNotChangeDispatchPolicy(t *testing.T) {
	for _, flag := range []bool{false, true} {
		e, err := Open(t.TempDir(), DesktopConfig())
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		e.now = func() time.Time { return now }
		urls := []string{testURL + "?hl=ja", "https://docs.example.com/index.php?title=Public_Guide&hl=en", testURL}
		for _, u := range urls {
			if err = e.AddDocument(testContext, "docs", u); err != nil {
				t.Fatal(err)
			}
			now = now.Add(time.Second)
		}
		poll := request("poll")
		poll.Origins = []string{"https://docs.example.com", "https://source.android.com"}
		poll.SupportsAOSPLocales = flag
		for _, want := range urls {
			response := e.Handle(testContext, poll)
			if response.Type != "job" || response.Job.URL != want {
				t.Fatal("legacy locale field changed eligible documents", flag, response)
			}
			r := request("result")
			r.JobID = response.Job.ID
			r.LeaseToken = response.Job.LeaseToken
			r.Result = &protocol.Result{OK: true, URL: want, Title: "Documentation", Markdown: content(20), Metrics: protocol.Metrics{TextChars: 1200}}
			if got := e.Handle(testContext, r); got.Type != "ack" {
				t.Fatal(got)
			}
			now = now.Add(20 * time.Second)
		}
		if s := snapshot(t, e); s.Counts.Indexed != 3 || s.Counts.Pending != 0 {
			t.Fatal(s)
		}
		if err = e.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
