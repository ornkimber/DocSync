// Package chromesetup connects the packaged extension to the selected runtime.
package chromesetup

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"unicode/utf16"
)

// Setup is scoped to paths chosen by the desktop app, never by an HTTP request.
type Setup struct {
	Folder    string
	bin, home string
	mu        sync.Mutex
}

func New(bin, home string) *Setup {
	return &Setup{Folder: filepath.Join(bin, "DocSync Extension"), bin: bin, home: home}
}

// BridgeNeedsUpdate checks the manifest generated for this runtime.
func (s *Setup) BridgeNeedsUpdate() bool {
	dir := filepath.Join(s.home, "chrome-bridge")
	data, err := os.ReadFile(filepath.Join(dir, "native-host.json"))
	if err != nil {
		return false
	}
	var manifest struct{ Path string }
	if json.Unmarshal(data, &manifest) != nil || !strings.EqualFold(filepath.Dir(filepath.Dir(manifest.Path)), dir) {
		return false
	}
	host, err := os.ReadFile(filepath.Join(s.bin, "docsync-host.exe"))
	if err != nil {
		return false
	}
	digest := sha256.Sum256(host)
	pair := filepath.Base(filepath.Dir(manifest.Path))
	return !strings.HasPrefix(pair, fmt.Sprintf("%x-", digest[:12]))
}

// Chromium's GenerateIdForPath hashes the native path bytes after normalizing
// the drive letter. This works for unpacked extensions without a manifest key.
func unpackedID(path string) string {
	if len(path) >= 2 && path[1] == ':' {
		path = strings.ToUpper(path[:1]) + path[1:]
	}
	units := utf16.Encode([]rune(path))
	buf := make([]byte, len(units)*2)
	for i, unit := range units {
		binary.LittleEndian.PutUint16(buf[i*2:], unit)
	}
	hash := sha256.Sum256(buf)
	var id [32]byte
	for i, b := range hash[:16] {
		id[2*i], id[2*i+1] = 'a'+b/16, 'a'+b%16
	}
	return string(id[:])
}

var extensionID = regexp.MustCompile(`^[a-p]{32}$`)

func (s *Setup) pairedID(selectedID string) (string, error) {
	id := strings.TrimSpace(selectedID)
	if id != "" {
		if !extensionID.MatchString(id) {
			return "", errors.New("copy the 32-letter DocSync extension ID from Chrome’s Manage extensions page")
		}
		return id, nil
	}
	bundle, err := os.ReadFile(filepath.Join(s.Folder, "manifest.json"))
	if err != nil {
		return "", fmt.Errorf("open the desktop package containing the DocSync Extension folder: %w", err)
	}
	var ext struct {
		Key, Name string
		Version   int `json:"manifest_version"`
	}
	if err := json.Unmarshal(bundle, &ext); err != nil || ext.Key != "" || ext.Version != 3 || ext.Name != "DocSync" {
		return "", errors.New("the bundled DocSync extension manifest is missing or incompatible")
	}
	return unpackedID(s.Folder), nil
}

// Stage the bridge before publishing its manifest to Chrome.
func (s *Setup) stage(selectedID string) (string, error) {
	id, err := s.pairedID(selectedID)
	if err != nil {
		return "", err
	}
	host, err := os.ReadFile(filepath.Join(s.bin, "docsync-host.exe"))
	if err != nil {
		return "", fmt.Errorf("read bundled DocSync bridge: %w", err)
	}
	dir := filepath.Join(s.home, "chrome-bridge")
	origin := "chrome-extension://" + id + "/"
	// Publish a new manifest only after its exact executable/sidecar pair is
	// ready. A running host can finish using its old files during re-pairing.
	digest := sha256.Sum256(host)
	pair := filepath.Join(dir, fmt.Sprintf("%x-%s", digest[:12], id))
	if err := os.MkdirAll(pair, 0700); err != nil {
		return "", err
	}
	exe := filepath.Join(pair, "docsync-host.exe")
	settings := struct {
		Home   string `json:"home"`
		Origin string `json:"allowed_origin"`
	}{s.home, origin}
	manifest := struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Path        string   `json:"path"`
		Type        string   `json:"type"`
		Origins     []string `json:"allowed_origins"`
	}{"com.docsync.bridge", "DocSync local documentation bridge", exe, "stdio", []string{origin}}
	settingsJSON, err := json.Marshal(settings)
	if err != nil {
		return "", err
	}
	manifestJSON, err := json.Marshal(manifest)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "native-host.json")
	for _, file := range []struct {
		path string
		data []byte
	}{
		{exe, host}, {filepath.Join(pair, "docsync-host.json"), settingsJSON}, {path, manifestJSON},
	} {
		if err := installFile(file.path, file.data); err != nil {
			return "", err
		}
	}
	return path, nil
}

func installFile(path string, data []byte) error {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, data) {
		return nil
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".prepare-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
