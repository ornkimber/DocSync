// Package protocol defines the versioned browser acquisition contract.
package protocol

const (
	Version     = 1
	MaxRequest  = 8 << 20
	MaxResponse = 256 << 10
	MaxMarkdown = 4 << 20
)

type Request struct {
	V        int    `json:"v"`
	ID       string `json:"id"`
	Type     string `json:"type"`
	ClientID string `json:"client_id"`
	// Omit only nil. An explicit empty list means the browser has granted no sites.
	Origins []string `json:"origins,omitzero"`
	// Deprecated compatibility field; publisher-independent policy ignores it.
	SupportsAOSPLocales bool    `json:"supports_aosp_locales,omitempty"`
	SupportsSections    bool    `json:"supports_sections,omitempty"`
	BrowserID           string  `json:"browser_id,omitempty"`
	JobID               string  `json:"job_id,omitempty"`
	LeaseToken          string  `json:"lease_token,omitempty"`
	Result              *Result `json:"result,omitempty"`
}

type Response struct {
	V                   int      `json:"v"`
	ID                  string   `json:"id"`
	Type                string   `json:"type"`
	Error               string   `json:"error,omitempty"`
	RetryAfterMS        int      `json:"retry_after_ms,omitempty"`
	Job                 *Job     `json:"job,omitempty"`
	Origins             []string `json:"origins,omitzero"`
	SupportsAOSPLocales bool     `json:"supports_aosp_locales,omitempty"`
	SupportsSections    bool     `json:"supports_sections,omitempty"`
}

type Job struct {
	ID         string   `json:"id"`
	LeaseToken string   `json:"lease_token"`
	URL        string   `json:"url"`
	TimeoutMS  int      `json:"timeout_ms"`
	Section    *Section `json:"section,omitempty"`
}
type Section struct {
	Root     string `json:"root"`
	Discover bool   `json:"discover"`
}

type Result struct {
	OK             bool     `json:"ok"`
	URL            string   `json:"url"`
	Title          string   `json:"title,omitempty"`
	Markdown       string   `json:"markdown,omitempty"`
	ExtractedAt    string   `json:"extracted_at,omitempty"`
	ErrorCode      string   `json:"error_code,omitempty"`
	Error          string   `json:"error,omitempty"`
	Diagnostics    []string `json:"diagnostics,omitempty"`
	Links          []Link   `json:"links,omitempty"`
	Assets         []Asset  `json:"assets,omitempty"`
	Metrics        Metrics  `json:"metrics,omitempty"`
	DiscoveredURLs []string `json:"discovered_urls,omitempty"`
}

type Link struct {
	URL  string `json:"url"`
	Text string `json:"text"`
}
type Asset struct {
	URL  string `json:"url"`
	Alt  string `json:"alt"`
	Kind string `json:"kind"`
}
type Metrics struct {
	TextChars  int `json:"text_chars"`
	Headings   int `json:"headings"`
	CodeBlocks int `json:"code_blocks"`
	Tables     int `json:"tables"`
	Images     int `json:"images"`
}
