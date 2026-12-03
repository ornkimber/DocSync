package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"docsync/internal/protocol"
)

const MaxSectionDocuments = 1000

var errDiscovery = errors.New("invalid section discovery")

type browserPresence struct {
	ClientID  string
	Seen      time.Time
	Grants    map[string]bool
	GrantSeen time.Time
}
type BrowserStatus struct {
	ID        string `json:"id"`
	LastSeen  string `json:"last_seen"`
	Connected bool   `json:"connected"`
}
type SectionStatus struct {
	ID            string               `json:"id"`
	Label         string               `json:"label"`
	Root          string               `json:"root"`
	ScopeURL      string               `json:"scope_url"`
	BrowserID     string               `json:"browser_id"`
	State         string               `json:"state"`
	Error         string               `json:"error"`
	CreatedAt     string               `json:"created_at"`
	LastDiscovery string               `json:"last_discovery"`
	CandidateURLs []string             `json:"candidate_urls"`
	Discovered    int                  `json:"discovered"`
	Selected      int                  `json:"selected"`
	Completed     int                  `json:"completed"`
	Saved         int                  `json:"saved"`
	Unchanged     int                  `json:"unchanged"`
	Pending       int                  `json:"pending"`
	Running       int                  `json:"running"`
	Failed        int                  `json:"failed"`
	Failures      []SectionPageFailure `json:"failures,omitempty"`
}

type SectionPageFailure struct {
	URL   string `json:"url"`
	Error string `json:"error"`
}

func (e *Engine) observeSectionBrowser(r protocol.Request, now time.Time) {
	if r.BrowserID == "" {
		return
	}
	if e.browsers == nil {
		e.browsers = map[string]browserPresence{}
	}
	if r.Type == "poll" {
		if r.SupportsSections {
			grants := map[string]bool{}
			for _, raw := range r.Origins {
				origin, _ := canonicalOrigin(raw)
				grants[origin] = true
			}
			e.browsers[r.BrowserID] = browserPresence{ClientID: r.ClientID, Seen: now, Grants: grants, GrantSeen: now}
		} else {
			delete(e.browsers, r.BrowserID)
		}
		return
	}
	if b, ok := e.browsers[r.BrowserID]; ok && b.ClientID == r.ClientID {
		b.Seen = now
		e.browsers[r.BrowserID] = b
	}
}
func (e *Engine) freshBrowsers(now time.Time) []BrowserStatus {
	out := []BrowserStatus{}
	for id, b := range e.browsers {
		if age := now.Sub(b.Seen); age >= 0 && age < 30*time.Second {
			out = append(out, BrowserStatus{id, date(b.Seen.UnixMilli()), true})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (e *Engine) PreviewSection(ctx context.Context, label, rawRoot string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	browsers := e.freshBrowsers(e.now())
	switch len(browsers) {
	case 0:
		return "", fmt.Errorf("open DocSync in the Chrome profile you use for this site. Click Enable rendered section capture, or Reconnect if it is already enabled")
	case 1:
		return e.previewSection(ctx, label, rawRoot, browsers[0].ID)
	default:
		return "", fmt.Errorf("more than one Chrome profile is ready. Choose the profile whose Browser ID matches the DocSync popup")
	}
}
func (e *Engine) PreviewSectionForBrowser(ctx context.Context, label, rawRoot, browserID string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.previewSection(ctx, label, rawRoot, browserID)
}
func (e *Engine) previewSection(ctx context.Context, label, rawRoot, browserID string) (string, error) {
	root, err := CanonicalSectionRoot(rawRoot)
	if err != nil {
		return "", err
	}
	label = strings.TrimSpace(label)
	if label == "" || len(label) > 160 {
		return "", fmt.Errorf("enter a section/account label of 1–160 bytes")
	}
	bound := false
	for _, b := range e.freshBrowsers(e.now()) {
		if b.ID == browserID {
			bound = true
		}
	}
	if !bound {
		return "", fmt.Errorf("the selected Chrome profile disconnected. Open DocSync in that profile and click Reconnect, then try the preview again")
	}
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var existing string
	err = tx.QueryRowContext(ctx, "SELECT id FROM sections WHERE label=? AND root=? AND browser_id=? AND state<>'stopped'", label, root, browserID).Scan(&existing)
	if err == nil {
		return existing, nil
	}
	if err != sql.ErrNoRows {
		return "", err
	}
	err = tx.QueryRowContext(ctx, "SELECT id FROM sections WHERE label=? AND root=? AND browser_id=? AND state='stopped' LIMIT 1", label, root, browserID).Scan(&existing)
	if err == nil {
		return "", fmt.Errorf("this section already exists. Open Stopped sections and click Restart section")
	}
	if err != sql.ErrNoRows {
		return "", err
	}
	var count int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM sections WHERE state<>'stopped'").Scan(&count); err != nil {
		return "", err
	}
	if count >= 20 {
		return "", fmt.Errorf("at most 20 active section configurations are supported")
	}
	id := "section-" + randomID()[:12]
	origin := originOf(root)
	source := documentID(id + "\n" + origin)
	now := e.now().UnixMilli()
	if _, err = tx.ExecContext(ctx, "INSERT INTO sources(id,origin,scope) VALUES(?,?,?)", source, origin, id); err != nil {
		return "", err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO collections(id,name,source_id,active,kind) VALUES(?,?,?,1,'section')", id, label, source); err != nil {
		return "", err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO schedules(collection_id,interval_ms,next_run) VALUES(?,86400000,?)", id, now+86400000); err != nil {
		return "", err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO sections(id,collection_id,label,root,source_id,browser_id,created_at) VALUES(?,?,?,?,?,?,?)", id, id, label, root, source, browserID, now); err != nil {
		return "", err
	}
	if err = enqueueDiscovery(ctx, tx, id, "section_preview", now); err != nil {
		return "", err
	}
	return id, tx.Commit()
}

func enqueueDiscovery(ctx context.Context, tx *sql.Tx, section, trigger string, now int64) error {
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM jobs WHERE section_id=? AND kind='discover' AND state IN('pending','running')", section).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	run := randomID()
	if _, err := tx.ExecContext(ctx, "INSERT INTO runs(id,collection_id,trigger,started_at) SELECT ?,collection_id,?,? FROM sections WHERE id=?", run, trigger, now, section); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO jobs(id,run_id,section_id,kind,available_at,created_at) VALUES(?,?,?,'discover',?,?)", randomID(), run, section, now, now)
	return err
}

func (e *Engine) ApproveSection(ctx context.Context, id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var state string
	if err = tx.QueryRowContext(ctx, "SELECT state FROM sections WHERE id=?", id).Scan(&state); err != nil {
		return fmt.Errorf("unknown section")
	}
	if state != "ready" {
		return fmt.Errorf("section must have a successful preview before approval")
	}
	var count int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM section_members WHERE section_id=? AND current=1", id).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		return fmt.Errorf("preview contains no documentation candidates")
	}
	if _, err = tx.ExecContext(ctx, "UPDATE sections SET state='active',error='' WHERE id=?", id); err != nil {
		return err
	}
	if err = activateSectionMembers(ctx, tx, id, e.now().UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

func activateSectionMembers(ctx context.Context, tx *sql.Tx, id string, now int64) error {
	rows, err := tx.QueryContext(ctx, "SELECT m.url FROM section_members m LEFT JOIN documents d ON d.id=m.document_id WHERE m.section_id=? AND m.current=1 AND (m.document_id IS NULL OR d.active=0) ORDER BY m.url", id)
	if err != nil {
		return err
	}
	var urls []string
	for rows.Next() {
		var u string
		if err = rows.Scan(&u); err != nil {
			rows.Close()
			return err
		}
		urls = append(urls, u)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if len(urls) == 0 {
		return nil
	}
	run := randomID()
	if _, err = tx.ExecContext(ctx, "INSERT INTO runs(id,collection_id,trigger,started_at) VALUES(?,?,'section_members',?)", run, id, now); err != nil {
		return err
	}
	for _, u := range urls {
		doc, err := ensureDocument(ctx, tx, id, u, true)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE section_members SET document_id=? WHERE section_id=? AND url=?", doc, id, u); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO jobs(id,run_id,document_id,section_id,kind,available_at,created_at) VALUES(?,?,?,?,'acquire',?,?)", randomID(), run, doc, id, now, now); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE documents SET status='pending',last_error='' WHERE id=?", doc); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) RefreshSection(ctx context.Context, id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	var state string
	if err := e.db.QueryRowContext(ctx, "SELECT state FROM sections WHERE id=?", id).Scan(&state); err != nil {
		return fmt.Errorf("unknown section")
	}
	if state == "stopped" {
		return fmt.Errorf("open Stopped sections and click Restart section")
	}
	if state == "active" {
		return e.enqueue(ctx, id, "section_refresh", e.now())
	}
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "UPDATE sections SET state='previewing',error='' WHERE id=?", id); err != nil {
		return err
	}
	if err = enqueueDiscovery(ctx, tx, id, "section_preview", e.now().UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

func (e *Engine) RestartSection(ctx context.Context, id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var state string
	var duplicate, approved bool
	err = tx.QueryRowContext(ctx, `SELECT s.state, EXISTS(
		SELECT 1 FROM sections p WHERE p.id<>s.id AND p.state<>'stopped'
		AND p.label=s.label AND p.root=s.root AND p.browser_id=s.browser_id
	), EXISTS(SELECT 1 FROM section_members m WHERE m.section_id=s.id AND m.document_id IS NOT NULL)
	FROM sections s WHERE s.id=?`, id).Scan(&state, &duplicate, &approved)
	if err != nil {
		return err
	}
	if state != "stopped" {
		return nil
	}
	if duplicate {
		return fmt.Errorf("this section is already listed under Sources. Use the existing section to refresh or retry")
	}
	var active int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM sections WHERE state<>'stopped'").Scan(&active); err != nil {
		return err
	}
	if active >= 20 {
		return fmt.Errorf("at most 20 active section configurations are supported")
	}
	state = "previewing"
	if approved {
		state = "active"
	}
	if _, err = tx.ExecContext(ctx, "UPDATE sections SET state=?,error='' WHERE id=?", state, id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE collections SET active=1 WHERE id=?", id); err != nil {
		return err
	}
	if approved {
		if _, err = tx.ExecContext(ctx, `UPDATE documents SET active=1 WHERE id IN(
			SELECT document_id FROM section_members WHERE section_id=? AND current=1
		)`, id); err != nil {
			return err
		}
	}
	if err = resumeSectionWork(ctx, tx, id, "section_restart", e.now().UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

func (e *Engine) RetryFailedSectionPages(ctx context.Context, id string) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var state string
	if err = tx.QueryRowContext(ctx, "SELECT state FROM sections WHERE id=?", id).Scan(&state); err != nil {
		return 0, err
	}
	if state != "active" {
		return 0, fmt.Errorf("restart the section before retrying its pages")
	}
	count, err := queueSectionPages(ctx, tx, id, "section_retry", true, e.now().UnixMilli())
	if err != nil {
		return 0, err
	}
	return count, tx.Commit()
}

func (e *Engine) StopSection(ctx context.Context, id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "UPDATE sections SET state='stopped' WHERE id=?", id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("unknown section")
	}
	if _, err = tx.ExecContext(ctx, "UPDATE collections SET active=0 WHERE id=?", id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE documents SET active=0,status=CASE WHEN revision>0 THEN 'outdated' ELSE 'cancelled' END WHERE collection_id=?", id); err != nil {
		return err
	}
	now := e.now().UnixMilli()
	if _, err = tx.ExecContext(ctx, "UPDATE jobs SET state='cancelled',finished_at=?,lease_token='',lease_until=0,client_id='',error_code='section_stopped',error='Section stopped by operator' WHERE section_id=? AND state IN('pending','running')", now, id); err != nil {
		return err
	}
	if err = finishRuns(ctx, tx, now); err != nil {
		return err
	}
	return tx.Commit()
}

func (e *Engine) PauseSource(ctx context.Context, source string, paused bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if paused {
		result, err := tx.ExecContext(ctx, "UPDATE sources SET paused=1 WHERE id=? OR origin=?", source, source)
		if err != nil {
			return err
		}
		if n, _ := result.RowsAffected(); n == 0 {
			return fmt.Errorf("unknown source")
		}
		return tx.Commit()
	}
	rows, err := tx.QueryContext(ctx, "SELECT id,scope,blocked_reason,blocked_until FROM sources WHERE id=? OR origin=?", source, source)
	if err != nil {
		return err
	}
	type blockedSource struct {
		id, scope, reason string
		until             int64
	}
	var sources []blockedSource
	for rows.Next() {
		var s blockedSource
		if err = rows.Scan(&s.id, &s.scope, &s.reason, &s.until); err != nil {
			rows.Close()
			return err
		}
		sources = append(sources, s)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if len(sources) == 0 {
		return fmt.Errorf("unknown source")
	}
	now := e.now().UnixMilli()
	for _, s := range sources {
		// Resume acknowledges an authorization review, but does not shorten a
		// publisher's timed cooldown or reset an already queued retry deadline.
		if _, err = tx.ExecContext(ctx, "UPDATE sources SET paused=0,blocked_reason=CASE WHEN blocked_until<=? THEN '' ELSE blocked_reason END,blocked_until=CASE WHEN blocked_until<=? THEN 0 ELSE blocked_until END WHERE id=?", now, now, s.id); err != nil {
			return err
		}
		if s.scope != "" && s.reason != "" && s.until == 0 {
			if err = resumeSectionWork(ctx, tx, s.scope, "source_resume", now); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// A source-level authorization failure is terminal for the affected attempt.
// Explicit source resume starts fresh work without replaying its fenced lease.
func resumeSectionWork(ctx context.Context, tx *sql.Tx, section, trigger string, now int64) error {
	var state string
	if err := tx.QueryRowContext(ctx, "SELECT state FROM sections WHERE id=?", section).Scan(&state); err != nil {
		return err
	}
	if state == "stopped" {
		return nil
	}
	if _, err := tx.ExecContext(ctx, "UPDATE sections SET state=CASE WHEN state='active' THEN state ELSE 'previewing' END,error='' WHERE id=?", section); err != nil {
		return err
	}
	if err := enqueueDiscovery(ctx, tx, section, trigger, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE schedules SET last_run=?,next_run=?+interval_ms WHERE collection_id=?", now, now, section); err != nil {
		return err
	}
	if state != "active" {
		return nil
	}
	_, err := queueSectionPages(ctx, tx, section, trigger, false, now)
	return err
}

func queueSectionPages(ctx context.Context, tx *sql.Tx, section, trigger string, failedOnly bool, now int64) (int, error) {
	rows, err := tx.QueryContext(ctx, `SELECT d.id FROM documents d WHERE d.collection_id=? AND d.active=1
		AND (?=0 OR d.status='failed') AND NOT EXISTS(
			SELECT 1 FROM jobs j WHERE j.document_id=d.id AND j.state IN('pending','running')
		) ORDER BY d.url`, section, failedOnly)
	if err != nil {
		return 0, err
	}
	var documents []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		documents = append(documents, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil || len(documents) == 0 {
		return 0, err
	}
	run := randomID()
	if _, err = tx.ExecContext(ctx, "INSERT INTO runs(id,collection_id,trigger,started_at) VALUES(?,?,?,?)", run, section, trigger, now); err != nil {
		return 0, err
	}
	for _, id := range documents {
		if _, err = tx.ExecContext(ctx, "INSERT INTO jobs(id,run_id,document_id,section_id,available_at,created_at) VALUES(?,?,?,?,?,?)", randomID(), run, id, section, now, now); err != nil {
			return 0, err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE documents SET status='pending',last_error='' WHERE id=?", id); err != nil {
			return 0, err
		}
	}
	return len(documents), nil
}

func recordDiscovered(ctx context.Context, tx *sql.Tx, section string, urls []string, fullScan bool, now int64) error {
	if len(urls) > MaxSectionDocuments {
		return fmt.Errorf("%w: exceeds 1000 candidates", errDiscovery)
	}
	if fullScan && len(urls) == 0 {
		return fmt.Errorf("%w: navigation contains no candidates; previous membership retained", errDiscovery)
	}
	if !fullScan && len(urls) == 0 {
		return nil
	}
	var root, state string
	if err := tx.QueryRowContext(ctx, "SELECT root,state FROM sections WHERE id=?", section).Scan(&root, &state); err != nil {
		return err
	}
	if state == "stopped" {
		return fmt.Errorf("%w: section is stopped", errDiscovery)
	}
	unique := map[string]bool{}
	for _, raw := range urls {
		u, err := CanonicalSectionURL(raw)
		if err != nil || !SectionContains(root, u) {
			return fmt.Errorf("%w: URL outside the approved section", errDiscovery)
		}
		unique[u] = true
	}
	var existing int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM section_members WHERE section_id=? AND current=1", section).Scan(&existing); err != nil {
		return err
	}
	for u := range unique {
		var present int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM section_members WHERE section_id=? AND url=? AND current=1", section, u).Scan(&present); err != nil {
			return err
		}
		if !fullScan && present == 0 {
			existing++
			if existing > MaxSectionDocuments {
				return fmt.Errorf("%w: membership exceeds 1000 documents", errDiscovery)
			}
		}
	}
	if fullScan {
		if _, err := tx.ExecContext(ctx, "UPDATE section_members SET current=0 WHERE section_id=?", section); err != nil {
			return err
		}
	}
	for u := range unique {
		if _, err := tx.ExecContext(ctx, "INSERT INTO section_members(section_id,url,first_seen,last_seen) VALUES(?,?,?,?) ON CONFLICT(section_id,url) DO UPDATE SET last_seen=excluded.last_seen,current=1", section, u, now, now); err != nil {
			return err
		}
	}
	if fullScan {
		if _, err := tx.ExecContext(ctx, "UPDATE documents SET active=0,status=CASE WHEN revision>0 THEN 'outdated' ELSE 'cancelled' END WHERE id IN(SELECT document_id FROM section_members WHERE section_id=? AND current=0)", section); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE jobs SET state='cancelled',finished_at=?,lease_token='',lease_until=0,client_id='',error_code='section_member_removed',error='Document absent from latest successful section navigation' WHERE state IN('pending','running') AND document_id IN(SELECT document_id FROM section_members WHERE section_id=? AND current=0)", now, section); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE sections SET last_discovery=?,error='',state=CASE WHEN state IN('previewing','failed') THEN 'ready' ELSE state END WHERE id=?", now, section); err != nil {
		return err
	}
	if state == "active" {
		return activateSectionMembers(ctx, tx, section, now)
	}
	return nil
}

func (e *Engine) sectionSnapshot(ctx context.Context) ([]SectionStatus, error) {
	rows, err := e.db.QueryContext(ctx, `SELECT s.id,s.label,s.root,s.browser_id,s.state,
		CASE WHEN s.state='active' THEN COALESCE(
			(SELECT error FROM jobs WHERE section_id=s.id AND kind='discover' ORDER BY created_at DESC,id DESC LIMIT 1),s.error
		) ELSE s.error END,s.created_at,s.last_discovery FROM sections s ORDER BY s.created_at DESC`)
	if err != nil {
		return nil, err
	}
	out := []SectionStatus{}
	for rows.Next() {
		var s SectionStatus
		var created, discovered int64
		if err = rows.Scan(&s.ID, &s.Label, &s.Root, &s.BrowserID, &s.State, &s.Error, &created, &discovered); err != nil {
			rows.Close()
			return nil, err
		}
		s.CreatedAt = date(created)
		s.LastDiscovery = date(discovered)
		root, _ := url.Parse(s.Root)
		s.ScopeURL = root.Scheme + "://" + root.Host + sectionScopePath(root.Path) + "/"
		s.CandidateURLs = []string{}
		out = append(out, s)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	for i := range out {
		s := &out[i]
		members, err := e.db.QueryContext(ctx, `SELECT m.url,COALESCE(d.status,''),COALESCE(d.revision,0),COALESCE(d.last_error,''),COALESCE((SELECT outcome FROM jobs WHERE document_id=d.id ORDER BY created_at DESC,id DESC LIMIT 1),'') FROM section_members m LEFT JOIN documents d ON d.id=m.document_id WHERE m.section_id=? AND m.current=1 ORDER BY m.url`, s.ID)
		if err != nil {
			return nil, err
		}
		for members.Next() {
			var u, status, outcome, message string
			var revision int
			if err = members.Scan(&u, &status, &revision, &message, &outcome); err != nil {
				members.Close()
				return nil, err
			}
			s.CandidateURLs = append(s.CandidateURLs, u)
			s.Discovered++
			if status != "" {
				s.Selected++
			}
			if revision > 0 {
				s.Saved++
			}
			switch status {
			case "current":
				s.Completed++
			case "pending":
				s.Pending++
			case "running":
				s.Running++
			case "failed":
				s.Failed++
				s.Failures = append(s.Failures, SectionPageFailure{URL: u, Error: message})
			}
			if outcome == "unchanged" {
				s.Unchanged++
			}
		}
		err = members.Err()
		members.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
