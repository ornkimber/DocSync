package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSectionExportLinksStayWithinAccount(t *testing.T) {
	engine, _ := testEngine(t)
	const origin = "https://docs.example.org"
	for _, account := range []string{"team-a", "team-b"} {
		_, err := engine.db.Exec("INSERT INTO collections(id,name,source_id,kind) VALUES(?,?,'aosp','section')", account, account)
		if err != nil {
			t.Fatal(err)
		}
		for _, page := range []string{"guide", "chapter"} {
			id := account + "-" + page
			_, err = engine.db.Exec(`INSERT INTO documents(id,collection_id,url,identity_key,filename,revision)
				VALUES(?,?,?,?,?,1)`, id, account, origin+"/"+page, id, account+"/"+id+".md")
			if err != nil {
				t.Fatal(err)
			}
			_, err = engine.db.Exec(`INSERT INTO revisions(document_id,number,title,markdown,content_hash,extracted_at,created_at,diagnostics,metrics)
				VALUES(?,1,'Guide',?,'hash','2026-01-01T00:00:00Z',0,'[]','{}')`, id, "[Chapter]("+origin+"/chapter#intro)")
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := engine.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, account := range []string{"team-a", "team-b"} {
		body, err := os.ReadFile(filepath.Join(engine.Home(), "library", account, account+"-guide.md"))
		if err != nil || !strings.Contains(string(body), "[Chapter]("+account+"-chapter.md#intro)") {
			t.Fatalf("%s guide did not resolve the link inside its account collection: %v", account, err)
		}
	}
}
