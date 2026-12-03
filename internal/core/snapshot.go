package core

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"time"
)

type Counts struct {
	Total    int `json:"total"`
	Indexed  int `json:"indexed"`
	Current  int `json:"current"`
	Pending  int `json:"pending"`
	Running  int `json:"running"`
	Outdated int `json:"outdated"`
	Failed   int `json:"failed"`
}
type Snapshot struct {
	Now                     string             `json:"now"`
	Home                    string             `json:"home"`
	DatabasePath            string             `json:"database_path"`
	LibraryPath             string             `json:"library_path"`
	BrowserConnected        bool               `json:"browser_connected"`
	BrowserPermissionsKnown bool               `json:"browser_permissions_known"`
	LegacyBrowser           bool               `json:"legacy_browser"`
	BrowserLastSeen         string             `json:"browser_last_seen"`
	Paused                  bool               `json:"paused"`
	SourceBlocked           string             `json:"source_blocked"`
	SourceBlockedUntil      string             `json:"source_blocked_until"`
	Counts                  Counts             `json:"counts"`
	CurrentURL              string             `json:"current_url"`
	ExportError             string             `json:"export_error"`
	Collections             []CollectionStatus `json:"collections"`
	Documents               []DocumentStatus   `json:"documents"`
	Jobs                    []JobStatus        `json:"jobs"`
	Runs                    []RunStatus        `json:"runs"`
	Sources                 []SourceStatus     `json:"sources"`
	Sections                []SectionStatus    `json:"sections"`
	Browsers                []BrowserStatus    `json:"browsers"`
	InactiveCollections     []CollectionStatus `json:"-"`
	CanCreateDefault        bool               `json:"-"`
}
type SourceStatus struct {
	ID            string `json:"id"`
	Scope         string `json:"scope"`
	Label         string `json:"label"`
	Paused        bool   `json:"paused"`
	Origin        string `json:"origin"`
	BlockedReason string `json:"blocked_reason"`
	BlockedUntil  string `json:"blocked_until"`
	Documents     int    `json:"documents"`
	HasPermission bool   `json:"has_permission"`
}
type CollectionStatus struct {
	Active    bool   `json:"-"`
	Section   bool   `json:"section"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Interval  string `json:"interval"`
	LastRun   string `json:"last_run"`
	NextRun   string `json:"next_run"`
	Documents int    `json:"documents"`
}
type DocumentStatus struct {
	Section     bool     `json:"section"`
	ID          string   `json:"id"`
	URL         string   `json:"url"`
	Title       string   `json:"title"`
	Collection  string   `json:"collection"`
	Revision    int      `json:"revision"`
	Status      string   `json:"status"`
	LastAttempt string   `json:"last_attempt"`
	LastSuccess string   `json:"last_success"`
	LastChanged string   `json:"last_changed"`
	Error       string   `json:"error"`
	Diagnostics []string `json:"diagnostics"`
	Filename    string   `json:"filename"`
	ExportError string   `json:"export_error"`
}
type JobStatus struct {
	SectionID  string `json:"section_id,omitempty"`
	Kind       string `json:"kind"`
	ID         string `json:"id"`
	URL        string `json:"url"`
	State      string `json:"state"`
	Attempts   int    `json:"attempts"`
	Outcome    string `json:"outcome"`
	ErrorCode  string `json:"error_code"`
	Error      string `json:"error"`
	CreatedAt  string `json:"created_at"`
	FinishedAt string `json:"finished_at"`
}
type RunStatus struct {
	ID         string `json:"id"`
	Collection string `json:"collection"`
	Trigger    string `json:"trigger"`
	State      string `json:"state"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at"`
	Total      int    `json:"total"`
	Completed  int    `json:"completed"`
	Failed     int    `json:"failed"`
}

func date(ms int64) string {
	if ms == 0 {
		return "—"
	}
	return time.UnixMilli(ms).UTC().Format("2006-01-02 15:04:05 UTC")
}

func (e *Engine) Snapshot(ctx context.Context) (Snapshot, error) {
	return e.snapshot(ctx, true)
}

// DashboardSnapshot leaves out the recent history used by the status API.
// The dashboard reads its requested history page separately.
func (e *Engine) DashboardSnapshot(ctx context.Context) (Snapshot, error) {
	return e.snapshot(ctx, false)
}

func (e *Engine) snapshot(ctx context.Context, includeRecent bool) (Snapshot, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now()
	s := Snapshot{Now: date(now.UnixMilli()), Home: e.home, DatabasePath: filepath.Join(e.home, "data", "docsync.db"), LibraryPath: filepath.Join(e.home, "library"), BrowserConnected: !e.browserSeen.IsZero() && now.Sub(e.browserSeen) < 30*time.Second, ExportError: e.exportError, Collections: []CollectionStatus{}, Documents: []DocumentStatus{}, Jobs: []JobStatus{}, Runs: []RunStatus{}, CanCreateDefault: e.cfg.preserveExisting}
	grantAge := now.Sub(e.browserGrantSeen)
	s.BrowserPermissionsKnown = s.BrowserConnected && !e.browserGrantSeen.IsZero() && e.browserClient == e.browserGrantClient && grantAge >= 0 && grantAge <= leaseDuration
	s.LegacyBrowser = s.BrowserPermissionsKnown && e.browserLegacy
	s.Browsers = e.freshBrowsers(now)
	if !e.browserSeen.IsZero() {
		s.BrowserLastSeen = date(e.browserSeen.UnixMilli())
	} else {
		s.BrowserLastSeen = "—"
	}
	var paused string
	if err := e.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='paused'").Scan(&paused); err != nil {
		return s, err
	}
	s.Paused = paused == "1"
	s.Sources = []SourceStatus{}
	blocked := []string{}
	var earliest int64
	rows, err := e.db.QueryContext(ctx, `SELECT s.id,s.origin,s.scope,COALESCE((SELECT name FROM collections WHERE id=s.scope),''),s.paused,s.blocked_reason,s.blocked_until,(SELECT count(*) FROM documents d JOIN collections c ON c.id=d.collection_id WHERE d.source_id=s.id AND d.active=1 AND c.active=1),COALESCE((SELECT browser_id FROM sections WHERE collection_id=s.scope),'') FROM sources s WHERE s.id IN(SELECT d.source_id FROM documents d JOIN collections c ON c.id=d.collection_id WHERE d.active=1 AND c.active=1 UNION SELECT source_id FROM sections WHERE state<>'stopped') ORDER BY s.origin,s.scope`)
	if err != nil {
		return s, err
	}
	for rows.Next() {
		var source SourceStatus
		var until int64
		var browserID string
		if err = rows.Scan(&source.ID, &source.Origin, &source.Scope, &source.Label, &source.Paused, &source.BlockedReason, &until, &source.Documents, &browserID); err != nil {
			rows.Close()
			return s, err
		}
		if until > 0 && until <= now.UnixMilli() {
			source.BlockedReason = ""
			until = 0
		}
		source.BlockedUntil = date(until)
		source.HasPermission = s.BrowserPermissionsKnown && e.browserGrants[source.Origin]
		if browserID != "" {
			b := e.browsers[browserID]
			age, grantAge := now.Sub(b.Seen), now.Sub(b.GrantSeen)
			source.HasPermission = age >= 0 && age < 30*time.Second && grantAge >= 0 && grantAge <= leaseDuration && b.Grants[source.Origin]
		}
		if source.BlockedReason != "" {
			blocked = append(blocked, source.Origin+": "+source.BlockedReason)
			if until > 0 && (earliest == 0 || until < earliest) {
				earliest = until
			}
		}
		s.Sources = append(s.Sources, source)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return s, err
	}
	s.SourceBlocked = strings.Join(blocked, "; ")
	s.SourceBlockedUntil = date(earliest)
	rows, err = e.db.QueryContext(ctx, `SELECT c.id,c.name,s.interval_ms,s.last_run,s.next_run,(SELECT count(*) FROM documents WHERE collection_id=c.id AND (active=1 OR c.active=0)),c.kind='section',c.active FROM collections c JOIN schedules s ON s.collection_id=c.id WHERE c.active=1 OR ? ORDER BY c.id`, !includeRecent)
	if err != nil {
		return s, err
	}
	for rows.Next() {
		var c CollectionStatus
		var interval, last, next int64
		if err = rows.Scan(&c.ID, &c.Name, &interval, &last, &next, &c.Documents, &c.Section, &c.Active); err != nil {
			rows.Close()
			return s, err
		}
		c.Interval = (time.Duration(interval) * time.Millisecond).String()
		c.LastRun = date(last)
		c.NextRun = date(next)
		if c.Active {
			s.Collections = append(s.Collections, c)
		} else {
			s.InactiveCollections = append(s.InactiveCollections, c)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return s, err
	}
	rows, err = e.db.QueryContext(ctx, `SELECT d.id,d.url,d.title,d.collection_id,d.revision,d.status,d.last_attempt,d.last_success,d.last_changed,d.last_error,d.diagnostics,d.filename,x.error,c.kind='section' FROM documents d JOIN export_state x ON x.document_id=d.id JOIN collections c ON c.id=d.collection_id WHERE d.active=1 ORDER BY d.collection_id,d.url`)
	if err != nil {
		return s, err
	}
	for rows.Next() {
		var d DocumentStatus
		var attempted, success, changed int64
		var diagnostics string
		if err = rows.Scan(&d.ID, &d.URL, &d.Title, &d.Collection, &d.Revision, &d.Status, &attempted, &success, &changed, &d.Error, &diagnostics, &d.Filename, &d.ExportError, &d.Section); err != nil {
			rows.Close()
			return s, err
		}
		d.LastAttempt = date(attempted)
		d.LastSuccess = date(success)
		d.LastChanged = date(changed)
		_ = json.Unmarshal([]byte(diagnostics), &d.Diagnostics)
		s.Counts.Total++
		if d.Revision > 0 {
			s.Counts.Indexed++
		}
		switch d.Status {
		case "current":
			s.Counts.Current++
		case "pending":
			s.Counts.Pending++
		case "running":
			s.Counts.Running++
			s.CurrentURL = d.URL
		case "failed":
			s.Counts.Failed++
		}
		if d.Revision > 0 && d.Status != "current" {
			s.Counts.Outdated++
		}
		s.Documents = append(s.Documents, d)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return s, err
	}
	if !includeRecent {
		if s.CurrentURL == "" {
			if err := e.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT sec.root FROM jobs j JOIN sections sec ON sec.id=j.section_id WHERE j.state='running' AND j.kind='discover'),'')`).Scan(&s.CurrentURL); err != nil {
				return s, err
			}
		}
		s.Sections, err = e.sectionSnapshot(ctx)
		return s, err
	}
	rows, err = e.db.QueryContext(ctx, `SELECT j.id,COALESCE(d.url,sec.root),j.state,j.attempts,j.outcome,j.error_code,j.error,j.created_at,j.finished_at,COALESCE(j.section_id,''),j.kind FROM jobs j LEFT JOIN documents d ON d.id=j.document_id LEFT JOIN sections sec ON sec.id=j.section_id ORDER BY j.created_at DESC,j.id DESC LIMIT 50`)
	if err != nil {
		return s, err
	}
	for rows.Next() {
		var j JobStatus
		var created, finished int64
		if err = rows.Scan(&j.ID, &j.URL, &j.State, &j.Attempts, &j.Outcome, &j.ErrorCode, &j.Error, &created, &finished, &j.SectionID, &j.Kind); err != nil {
			rows.Close()
			return s, err
		}
		j.CreatedAt = date(created)
		j.FinishedAt = date(finished)
		if j.State == "running" && s.CurrentURL == "" {
			s.CurrentURL = j.URL
		}
		s.Jobs = append(s.Jobs, j)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return s, err
	}
	rows, err = e.db.QueryContext(ctx, `SELECT `+runColumns+` FROM runs r ORDER BY r.started_at DESC,r.id DESC LIMIT 10`)
	if err != nil {
		return s, err
	}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			rows.Close()
			return s, err
		}
		s.Runs = append(s.Runs, r)
	}
	err = rows.Err()
	rows.Close()
	if err == nil {
		s.Sections, err = e.sectionSnapshot(ctx)
	}
	return s, err
}
