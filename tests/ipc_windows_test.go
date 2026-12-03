//go:build windows

package tests

import (
	"strings"
	"testing"

	"docsync/internal/ipc"
)

func TestRuntimeOwnershipTreatsWindowsPathCaseAsIdentical(t *testing.T) {
	home := t.TempDir()
	listener, err := ipc.Listen(home)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	duplicate, err := ipc.Listen(strings.ToUpper(home))
	if err == nil {
		duplicate.Close()
		t.Fatal("equivalent Windows paths obtained two runtime owners; second daemon could invalidate active leases")
	}
}
