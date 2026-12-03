package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateHomeRefusesUnrelatedDirectory(t *testing.T) {
	home := t.TempDir()
	name := filepath.Join(home, "unrelated.txt")
	if err := os.WriteFile(name, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := PrivateHome(home); err == nil {
		t.Fatal("accepted unrelated nonempty directory")
	}
	b, err := os.ReadFile(name)
	if err != nil || string(b) != "keep" {
		t.Fatal("changed unrelated data")
	}
}
func TestPrivateHomeReusable(t *testing.T) {
	home := t.TempDir()
	if err := PrivateHome(home); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "state"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := PrivateHome(home); err != nil {
		t.Fatal(err)
	}
}
