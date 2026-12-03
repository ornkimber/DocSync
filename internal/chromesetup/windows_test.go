//go:build windows

package chromesetup

import (
	"crypto/rand"
	"fmt"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestRegisterPreservesOtherInstallations(t *testing.T) {
	var suffix [16]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}
	// Exercise the registry operation without touching any browser's host key.
	keyPath := fmt.Sprintf(`Software\DocSyncTest-%x`, suffix)
	manifest := filepath.Join(t.TempDir(), "native-host.json")
	if err := register(keyPath, manifest); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := registry.DeleteKey(registry.CURRENT_USER, keyPath); err != nil {
			t.Error(err)
		}
	})
	if err := register(keyPath, manifest); err != nil {
		t.Fatal(err)
	}
	if err := register(keyPath, filepath.Join(t.TempDir(), "another.json")); err == nil {
		t.Fatal("overwrote another installation")
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, keyPath, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	got, _, err := k.GetStringValue("")
	if err != nil || got != manifest {
		t.Fatalf("registered %q, %v", got, err)
	}
}
