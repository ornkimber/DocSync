package chromesetup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestUnpackedIDMatchesRecordedChromium(t *testing.T) {
	// Captured from the installed extension in an isolated Native Messaging run.
	path := `c:\dev\doc-downloader\.runtime\qa-native-fixture-1796222262966\extension`
	if got := unpackedID(path); got != "lfpagccfalohdoeofigekkjgnokklgjg" {
		t.Fatal(got)
	}
}

func TestStagePrivateHost(t *testing.T) {
	bin, home := t.TempDir(), t.TempDir()
	s := New(bin, home)
	if _, err := s.stage(""); err == nil {
		t.Fatal("accepted missing bundle")
	}
	if err := os.Mkdir(s.Folder, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	manifest := filepath.Join(s.Folder, "manifest.json")
	write(manifest, `{"name":"DocSync","manifest_version":3}`)
	write(filepath.Join(bin, "docsync-host.exe"), "test binary")
	path, err := s.stage("")
	if err != nil {
		t.Fatal(err)
	}
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	var m struct {
		Name, Path, Type string
		Origins          []string `json:"allowed_origins"`
	}
	if err := json.Unmarshal(read(path), &m); err != nil {
		t.Fatal(err)
	}
	origin := "chrome-extension://" + unpackedID(s.Folder) + "/"
	if m.Name != "com.docsync.bridge" || m.Type != "stdio" || len(m.Origins) != 1 || m.Origins[0] != origin ||
		filepath.Dir(filepath.Dir(m.Path)) != filepath.Join(home, "chrome-bridge") || string(read(m.Path)) != "test binary" {
		t.Fatalf("invalid manifest: %+v", m)
	}
	var settings struct {
		Home   string
		Origin string `json:"allowed_origin"`
	}
	if err := json.Unmarshal(read(filepath.Join(filepath.Dir(m.Path), "docsync-host.json")), &settings); err != nil {
		t.Fatal(err)
	}
	if settings.Home != home || settings.Origin != origin {
		t.Fatalf("invalid host settings: %+v", settings)
	}
	if again, err := s.stage(""); err != nil || again != path {
		t.Fatalf("second setup: %q %v", again, err)
	}
	if s.BridgeNeedsUpdate() {
		t.Fatal("newly staged bridge reported as outdated")
	}
	write(filepath.Join(bin, "docsync-host.exe"), "updated test binary")
	if !s.BridgeNeedsUpdate() {
		t.Fatal("older staged bridge not detected")
	}
	chosenID := "aaaabbbbccccddddeeeeffffgggghhhh"
	if _, err := s.stage(chosenID); err != nil {
		t.Fatal(err)
	}
	if s.BridgeNeedsUpdate() {
		t.Fatal("reconnecting did not clear the update notice")
	}
	if err := json.Unmarshal(read(path), &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Origins) != 1 || m.Origins[0] != "chrome-extension://"+chosenID+"/" {
		t.Fatalf("unexpected chosen origin: %v", m.Origins)
	}
	if _, err := s.stage("*"); err == nil {
		t.Fatal("accepted wildcard extension ID")
	}
	write(manifest, `{"name":"another extension","manifest_version":3}`)
	if _, err := s.stage(""); err == nil {
		t.Fatal("accepted unrelated extension")
	}
}
