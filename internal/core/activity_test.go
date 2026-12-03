package core

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestClearCompletedActivityKeepsDataAndPendingWork(t *testing.T) {
	e, _ := testEngine(t)
	job := acquire(t, e)
	if reply := submit(e, job, content(40)); reply.Type != "ack" {
		t.Fatal(reply)
	}
	state := snapshot(t, e)
	filename := filepath.Join(state.LibraryPath, state.Documents[0].Filename)
	before, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Sync(testContext, "aosp"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`INSERT INTO collections(id,name,source_id)
		SELECT 'other','Other',source_id FROM collections WHERE id='aosp'`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`INSERT INTO runs(id,collection_id,trigger,state,started_at,finished_at)
		VALUES('other-run','other','manual','succeeded',1,2)`); err != nil {
		t.Fatal(err)
	}

	if _, err := e.ClearCompletedActivity(testContext, ""); !errors.Is(err, ErrCollectionNotFound) {
		t.Fatalf("empty target: %v", err)
	}
	if count, err := e.ClearCompletedActivity(testContext, "aosp"); err != nil || count != 1 {
		t.Fatalf("deleted %d runs, error %v", count, err)
	}
	if count, err := e.ClearCompletedActivity(testContext, "aosp"); err != nil || count != 0 {
		t.Fatalf("second request deleted %d runs, error %v", count, err)
	}
	latest := snapshot(t, e)
	if latest.Documents[0].Revision != 1 || latest.Counts.Pending != 1 ||
		len(latest.Jobs) != 1 || len(latest.Runs) != 2 || latest.Jobs[0].State != "pending" {
		t.Fatal("clearing history changed the document, pending job, or other collection")
	}
	other, err := e.Activity(testContext, "other", "", 1, 10)
	if err != nil || other.RunCount != 1 {
		t.Fatalf("other collection: %+v, %v", other, err)
	}
	after, err := os.ReadFile(filename)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("clearing history changed the Markdown export", err)
	}
}
