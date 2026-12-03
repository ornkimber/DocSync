package tests

import (
	"testing"

	"docsync/internal/core"
)

func TestSectionBoundaryValidatesRootAndDocumentScope(t *testing.T) {
	for _, raw := range []string{"https://source.android.com/", "https://docs.example.org/manual/"} {
		canonical, err := core.CanonicalSectionRoot(raw)
		if err != nil || canonical != raw {
			t.Fatalf("section root %q = %q, %v", raw, canonical, err)
		}
	}
	if canonical, err := core.CanonicalURL("https://source.android.com/"); err != nil || canonical != "https://source.android.com/" {
		t.Fatal("explicit individual Android root URL must remain admissible", canonical, err)
	}
	root := "https://docs.example.org/manual/"
	for _, candidate := range []string{root, "https://docs.example.org/manual", root + "first", root + "nested/second#anchor"} {
		if !core.SectionContains(root, candidate) {
			t.Errorf("in-scope document refused: %s", candidate)
		}
	}
	for _, candidate := range []string{
		"https://docs.example.org/manual-other/first", "https://other.example.org/manual/first",
		"http://docs.example.org/manual/first", "https://127.0.0.1/manual/first",
		root + "../outside", root + "%2e%2e/outside", root + "first?token=synthetic",
	} {
		if core.SectionContains(root, candidate) {
			t.Errorf("out-of-scope or unsafe document admitted: %s", candidate)
		}
	}
	for _, root := range []string{
		"https://docs.example.org/manual/#navigation", "https://docs.example.org/manual/?lang=en",
		"https://user:password@docs.example.org/manual/", "https://docs.example.org:443/manual/",
		"https://127.0.0.1/manual/", "https://router.home.arpa/manual/",
	} {
		if _, err := core.CanonicalSectionRoot(root); err == nil {
			t.Errorf("ambiguous or unsafe section root admitted: %s", root)
		}
	}
}
