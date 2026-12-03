//go:build windows

package chromesetup

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const Supported = true
const hostKey = `Software\Google\Chrome\NativeMessagingHosts\com.docsync.bridge`

// Connect is called only by the user's authenticated Set up Chrome button.
func (s *Setup) Connect(extensionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	manifest, err := s.stage(extensionID)
	if err != nil {
		return err
	}
	return register(hostKey, manifest)
}

func register(keyPath, manifest string) error {
	key, exists, err := registry.CreateKey(registry.CURRENT_USER, keyPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("register Chrome for your Windows account: %w", err)
	}
	defer key.Close()
	if exists {
		current, _, err := key.GetStringValue("")
		if err != nil {
			return fmt.Errorf("inspect existing Chrome registration: %w", err)
		}
		if !strings.EqualFold(filepath.Clean(current), manifest) {
			return errors.New("Chrome already uses another DocSync installation on this Windows account")
		}
		return nil
	}
	err = key.SetStringValue("", manifest)
	if err != nil {
		_ = registry.DeleteKey(registry.CURRENT_USER, keyPath)
	}
	return err
}
