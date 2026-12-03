package dashboard

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestDashboardPaginationAndRuns(t *testing.T) {
	h, engine := testServer(t)
	ctx := context.Background()
	for i := range 52 {
		if err := engine.AddDocument(ctx, "aosp", fmt.Sprintf("https://docs.example.org/page-%02d", i)); err != nil {
			t.Fatal(err)
		}
	}
	headers := map[string]string{"Authorization": "Bearer " + testToken}
	get := func(path string) string {
		t.Helper()
		response := perform(h, http.MethodGet, path, "", headers)
		if response.Code != 200 || !strings.Contains(response.Body.String(), "</html>") {
			t.Fatalf("incomplete response for %s: %d", path, response.Code)
		}
		return response.Body.String()
	}

	library := get("/?view=library&collection=aosp&status=pending&page=99")
	if !strings.Contains(library, "Page 3 of 3") || !strings.Contains(library, "41–55 of 55") ||
		!strings.Contains(library, "collection=aosp&amp;page=2&amp;status=pending&amp;view=library") {
		t.Fatal("the Library did not clamp the page or retain its filters")
	}
	if strings.Contains(library, "https://docs.example.org/page-00") {
		t.Fatal("the last page includes a document from the first page")
	}
	if runs := get("/?view=activity&collection=aosp&page=3"); !strings.Contains(runs, "Page 3 of 3") {
		t.Fatal("historical runs were limited to the status feed")
	}
	if err := engine.Cancel(ctx); err != nil {
		t.Fatal(err)
	}
	if err := engine.Sync(ctx, "aosp"); err != nil {
		t.Fatal(err)
	}
	history, err := engine.Activity(ctx, "aosp", "", 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	var runID string
	for _, run := range history.Runs {
		if run.Trigger == "manual" {
			runID = run.ID
			break
		}
	}
	if runID == "" {
		t.Fatal("missing manual run")
	}
	jobs := get("/?view=activity&collection=aosp&run=" + url.QueryEscape(runID) + "&page=3&from=2")
	if !strings.Contains(jobs, "41–55 of 55") || !strings.Contains(jobs, "collection=aosp&amp;page=2&amp;view=activity") ||
		strings.Count(jobs, "<tr>") != 16 {
		t.Fatal("run details did not paginate only its own jobs or preserve the return page")
	}
	if missing := get("/?view=activity&run=missing"); !strings.Contains(missing, "could not be found") {
		t.Fatal("unknown run is missing its empty state")
	}
}

func TestCollectionHistoryRequiresConfirmation(t *testing.T) {
	h, engine := testServer(t)
	ctx := context.Background()
	if err := engine.Sync(ctx, "aosp"); err != nil {
		t.Fatal(err)
	}
	if err := engine.Cancel(ctx); err != nil {
		t.Fatal(err)
	}
	auth := map[string]string{"Authorization": "Bearer " + testToken, "Content-Type": "application/x-www-form-urlencoded"}
	page := perform(h, http.MethodGet, "/?view=collections&collection=aosp", "", auth)
	if page.Code != 200 || !strings.Contains(page.Body.String(), "Delete sync history for AOSP public documentation") {
		t.Fatal("missing collection-specific confirmation screen")
	}
	fields := url.Values{"action": {"clear-collection-activity"}, "collection": {"aosp"}}
	if response := perform(h, http.MethodPost, "/action", fields.Encode(), auth); response.Code != http.StatusForbidden {
		t.Fatal("missing CSRF was accepted")
	}
	fields.Set("csrf", h.(*server).csrf)
	response := perform(h, http.MethodPost, "/action", fields.Encode(), auth)
	if response.Code != 303 || !strings.Contains(response.Header().Get("Location"), "Operation+failed") {
		t.Fatal("unconfirmed deletion was accepted")
	}
	history, err := engine.Activity(ctx, "aosp", "", 1, 10)
	if err != nil || history.RunCount == 0 {
		t.Fatal("unconfirmed request changed history", err)
	}
	fields.Set("confirm", "yes")
	response = perform(h, http.MethodPost, "/action", fields.Encode(), auth)
	history, err = engine.Activity(ctx, "aosp", "", 1, 10)
	if response.Code != 303 || err != nil || history.RunCount != 0 {
		t.Fatal("confirmed deletion did not clear completed history", err)
	}
}
