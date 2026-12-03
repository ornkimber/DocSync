package core

import (
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

type Config struct {
	DashboardAddress string             `yaml:"dashboard_address"`
	PaceSeconds      int                `yaml:"pace_seconds"`
	Collections      []CollectionConfig `yaml:"collections"`
	// Desktop startup preserves prior durable configuration during upgrades.
	preserveExisting bool
}
type CollectionConfig struct {
	ID        string   `yaml:"id"`
	Name      string   `yaml:"name"`
	Interval  string   `yaml:"interval"`
	Documents []string `yaml:"documents"`
}

func DefaultConfig() Config {
	return Config{DashboardAddress: "127.0.0.1:39393", PaceSeconds: 10, Collections: []CollectionConfig{{ID: "aosp", Name: "AOSP public documentation", Interval: "24h", Documents: []string{
		"https://source.android.com/docs/core/architecture",
		"https://source.android.com/docs/compatibility/overview",
		"https://source.android.com/docs/security/overview",
	}}}}
}

// DesktopConfig starts new installations empty. Existing configured documents
// remain active when an older desktop installation upgrades to this default.
func DesktopConfig() Config {
	return Config{DashboardAddress: "127.0.0.1:39393", PaceSeconds: 10, preserveExisting: true, Collections: []CollectionConfig{{ID: "docs", Name: "Documentation", Interval: "24h", Documents: []string{}}}}
}

func LoadConfig(filename string) (Config, error) {
	f, err := os.Open(filename)
	if err != nil {
		return Config{}, err
	}
	defer f.Close()
	d := yaml.NewDecoder(io.LimitReader(f, 1<<20))
	d.KnownFields(true)
	var c Config
	if err = d.Decode(&c); err != nil {
		return c, fmt.Errorf("configuration: %w", err)
	}
	var extra any
	if err = d.Decode(&extra); err != io.EOF {
		return c, fmt.Errorf("configuration must contain one YAML document")
	}
	return c, c.Validate()
}

var collectionID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)
var windowsDevice = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[1-9]|lpt[1-9])$`)

func (c *Config) Validate() error {
	if c.DashboardAddress == "" {
		c.DashboardAddress = "127.0.0.1:39393"
	}
	if c.PaceSeconds == 0 {
		c.PaceSeconds = 10
	}
	if c.PaceSeconds < 10 || c.PaceSeconds > 3600 {
		return fmt.Errorf("pace_seconds must be between 10 and 3600")
	}
	if len(c.Collections) == 0 || len(c.Collections) > 20 {
		return fmt.Errorf("configure 1–20 collections")
	}
	ids := map[string]bool{}
	urls := map[string]bool{}
	for i := range c.Collections {
		col := &c.Collections[i]
		if !collectionID.MatchString(col.ID) || windowsDevice.MatchString(col.ID) || ids[col.ID] {
			return fmt.Errorf("invalid, reserved or duplicate collection id %q", col.ID)
		}
		ids[col.ID] = true
		if col.Name == "" {
			col.Name = col.ID
		}
		if len(col.Name) > 200 {
			return fmt.Errorf("collection name too long")
		}
		if col.Interval == "" {
			col.Interval = "24h"
		}
		interval, err := time.ParseDuration(col.Interval)
		if err != nil || interval < time.Minute || interval > 365*24*time.Hour {
			return fmt.Errorf("collection %s interval must be between 1m and 8760h", col.ID)
		}
		if len(col.Documents) > 100 {
			return fmt.Errorf("collection %s supports at most 100 explicit documents", col.ID)
		}
		for j, raw := range col.Documents {
			canonical, err := CanonicalURL(raw)
			if err != nil {
				return fmt.Errorf("collection %s: %w", col.ID, err)
			}
			if urls[canonical] {
				return fmt.Errorf("duplicate document URL: %s", canonical)
			}
			urls[canonical] = true
			col.Documents[j] = canonical
		}
	}
	if len(urls) > 100 {
		return fmt.Errorf("initial release supports at most 100 explicitly configured documents")
	}
	return nil
}

var publicDNSLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
var asciiLetter = regexp.MustCompile(`[a-z]`)
var whatwgHexNumber = regexp.MustCompile(`^0x[0-9a-f]*$`)
var publicSelectorValue = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,199}$`)

func publicHost(host string) bool {
	if len(host) > 253 || net.ParseIP(host) != nil || strings.ContainsAny(host, ":[]") || strings.HasSuffix(host, ".") {
		return false
	}
	if host == "home.arpa" || strings.HasSuffix(host, ".home.arpa") {
		return false
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 || !asciiLetter.MatchString(labels[len(labels)-1]) || whatwgHexNumber.MatchString(labels[len(labels)-1]) {
		return false
	}
	for _, label := range labels {
		if !publicDNSLabel.MatchString(label) {
			return false
		}
	}
	for _, suffix := range []string{"localhost", "local", "localdomain", "internal", "intranet", "home", "lan", "corp", "private", "test", "invalid", "example", "onion"} {
		if labels[len(labels)-1] == suffix {
			return false
		}
	}
	return true
}

// A bounded set of public document selectors supports wiki/documentation
// systems without admitting auth/session/search/tracking parameters. Do not
// decode or re-encode: exact query spelling and order are document identity.
func validDocumentQuery(raw string) bool {
	allowed := map[string]bool{"title": true, "id": true, "page": true, "topic": true, "version": true, "lang": true, "hl": true}
	seen := map[string]bool{}
	for _, part := range strings.Split(raw, "&") {
		key, value, found := strings.Cut(part, "=")
		if !found || !allowed[key] || seen[key] || !publicSelectorValue.MatchString(value) {
			return false
		}
		seen[key] = true
	}
	return len(seen) > 0
}

// CanonicalURL accepts explicitly configured, public-looking HTTPS URLs. DNS
// names are syntax checked; this does not establish publisher authorization.
func CanonicalURL(raw string) (string, error) {
	if len(raw) > 2048 || strings.ContainsAny(raw, "\\\r\n\t") {
		return "", fmt.Errorf("unauthorized source URL")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.ForceQuery || u.Opaque != "" || strings.Contains(u.EscapedPath(), "%") {
		return "", fmt.Errorf("only public HTTPS documentation URLs without credentials are allowed")
	}
	u.Host = strings.ToLower(u.Host)
	if !publicHost(u.Host) {
		return "", fmt.Errorf("expected a public ASCII DNS hostname without an explicit port")
	}
	if u.RawQuery != "" {
		if !validDocumentQuery(u.RawQuery) {
			return "", fmt.Errorf("unsupported document query; only unique public title/id/page/topic/version/lang/hl selectors are allowed")
		}
	}
	if strings.HasPrefix(u.Fragment, "/") || strings.HasPrefix(u.Fragment, "!") {
		return "", fmt.Errorf("hash-router URLs are not supported")
	}
	if u.Path == "" {
		u.Path = "/"
	}
	cleanTarget := u.Path
	if cleanTarget != "/" {
		cleanTarget = strings.TrimSuffix(cleanTarget, "/")
	}
	if strings.Contains(u.Path, "//") || path.Clean(u.Path) != cleanTarget || !strings.HasPrefix(u.Path, "/") {
		return "", fmt.Errorf("expected a normalized documentation path without traversal")
	}
	u.Fragment = ""
	u.RawFragment = ""
	return u.String(), nil
}

func CanonicalSectionURL(raw string) (string, error) { return CanonicalURL(raw) }

func CanonicalSectionRoot(raw string) (string, error) {
	if strings.Contains(raw, "#") {
		return "", fmt.Errorf("section root must not contain a fragment")
	}
	root, err := CanonicalSectionURL(raw)
	if err != nil {
		return "", err
	}
	u, _ := url.Parse(root)
	if u.RawQuery != "" {
		return "", fmt.Errorf("section root must not contain document selectors")
	}
	return root, nil
}
func SectionContains(root, target string) bool {
	valid, err := CanonicalSectionRoot(root)
	if err != nil {
		return false
	}
	r, _ := url.Parse(valid)
	canonical, err := CanonicalSectionURL(target)
	if err != nil {
		return false
	}
	u, _ := url.Parse(canonical)
	if r.Scheme != u.Scheme || r.Host != u.Host {
		return false
	}
	base := sectionScopePath(r.Path)
	return base == "" || u.Path == base || u.Path == base+"/" || strings.HasPrefix(u.Path, base+"/")
}
func sectionScopePath(p string) string {
	base := strings.TrimSuffix(p, "/")
	switch strings.ToLower(path.Base(base)) {
	case "index.html", "index.htm":
		base = path.Dir(base)
	}
	return strings.TrimSuffix(base, "/")
}

func originOf(raw string) string { u, _ := url.Parse(raw); return u.Scheme + "://" + u.Host }

// canonicalOrigin validates browser permission capabilities. Origins have no
// path, wildcard or query and are distinct from document URLs.
func canonicalOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return "", fmt.Errorf("invalid browser origin capability")
	}
	u.Host = strings.ToLower(u.Host)
	if !publicHost(u.Host) {
		return "", fmt.Errorf("invalid browser origin capability")
	}
	return "https://" + u.Host, nil
}
