package core

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"docsync/internal/protocol"
)

func TestDeleteSectionRemovesOnlyItsDataAndFencesLease(t *testing.T) {
	e, clock := sectionEngine(t)
	id := previewSection(t, e, "My section")
	discoveryResult(t, e, sectionJob(t, e, clock, sectionBrowser), sectionOne, sectionTwo)
	if err := e.ApproveSection(testContext, id); err != nil {
		t.Fatal(err)
	}
	articleResult(t, e, sectionJob(t, e, clock, sectionBrowser), 40)
	inFlight := sectionJob(t, e, clock, sectionBrowser)
	state := snapshot(t, e)
	var managed string
	for _, document := range state.Documents {
		if document.Revision > 0 {
			managed = filepath.Join(state.LibraryPath, document.Filename)
		}
	}
	if managed == "" {
		t.Fatal("fixture did not save a document")
	}
	unmanaged := filepath.Join(filepath.Dir(managed), "personal.md")
	if err := os.WriteFile(unmanaged, []byte("personal note"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := e.AddDocument(testContext, "docs", testURL); err != nil {
		t.Fatal(err)
	}
	if _, err := e.DeleteCollection(testContext, id, "Wrong label"); err == nil {
		t.Fatal("accepted a different name")
	}
	if pending, err := e.DeleteCollection(testContext, id, "My section"); err != nil || pending {
		t.Fatalf("pending=%v, error=%v", pending, err)
	}
	if _, err := os.Stat(managed); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("managed export remains", err)
	}
	note, err := os.ReadFile(unmanaged)
	if err != nil || string(note) != "personal note" {
		t.Fatal("unmanaged note changed", err)
	}
	if reply := sectionResult(e, sectionBrowser, inFlight, protocol.Result{OK: true, Title: "Late result", Markdown: content(40)}); reply.Type != "error" {
		t.Fatal("accepted a deleted lease", reply)
	}
	state = snapshot(t, e)
	if len(state.Sections) != 0 || len(state.Documents) != 1 || state.Documents[0].Collection != "docs" ||
		len(state.Runs) != 1 || len(state.Jobs) != 1 || state.Counts.Pending != 1 {
		t.Fatal("deletion failed to isolate collection data", state)
	}
}

func TestDeleteCollectionRetriesExportsAndStaysDeletedAfterRestart(t *testing.T) {
	e, _ := testEngine(t)
	if reply := submit(e, acquire(t, e), content(40)); reply.Type != "ack" {
		t.Fatal(reply)
	}
	state := snapshot(t, e)
	filename := filepath.Join(state.LibraryPath, state.Documents[0].Filename)
	original, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, []byte("unrecognized file"), 0600); err != nil {
		t.Fatal(err)
	}
	if pending, err := e.DeleteCollection(testContext, "aosp", "AOSP"); err != nil || !pending {
		t.Fatalf("pending=%v, error=%v", pending, err)
	}
	untouched, err := os.ReadFile(filename)
	if err != nil || string(untouched) != "unrecognized file" {
		t.Fatal("cleanup touched an unrecognized file", err)
	}
	if err := os.WriteFile(filename, original, 0600); err != nil {
		t.Fatal(err)
	}
	home := e.Home()
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(home, testConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	state = snapshot(t, reopened)
	if len(state.Collections) != 0 || len(state.Documents) != 0 || state.ExportError != "" {
		t.Fatal("configuration restored deleted records or cleanup failed", state)
	}
	if _, err := os.Stat(filename); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("startup did not finish export cleanup", err)
	}
}

func TestDesktopCanAddPublicPageAfterDeletingDefaultCollection(t *testing.T) {
	e, _ := sectionEngine(t)
	if pending, err := e.DeleteCollection(testContext, "docs", "Documentation"); err != nil || pending {
		t.Fatalf("pending=%v, error=%v", pending, err)
	}
	if err := e.AddDocument(testContext, "docs", testURL); err != nil {
		t.Fatal(err)
	}
	state := snapshot(t, e)
	if len(state.Collections) != 1 || state.Collections[0].ID != "docs" || len(state.Documents) != 1 {
		t.Fatal("explicit add did not recreate the default collection", state)
	}
}
