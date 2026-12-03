package platform

import (
	"errors"
	"os"
	"path/filepath"
)

const markerText = "DocSync runtime v1\n"

// Never alter ACLs on an arbitrary preexisting directory. A dedicated empty
// directory or a previously marked DocSync runtime is required.
func checkHome(home string) error {
	if err := os.MkdirAll(home, 0700); err != nil {
		return err
	}
	marker := filepath.Join(home, ".docsync-home")
	body, err := os.ReadFile(marker)
	if err == nil && string(body) == markerText {
		return nil
	}
	entries, err := os.ReadDir(home)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return errors.New("runtime home must be empty or an existing marked DocSync runtime; choose a dedicated directory")
	}
	return nil
}
func markHome(home string) error {
	return os.WriteFile(filepath.Join(home, ".docsync-home"), []byte(markerText), 0600)
}
