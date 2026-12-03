package core

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"docsync/internal/protocol"
)

func (e *Engine) Handle(ctx context.Context, r protocol.Request) protocol.Response {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := protocol.Response{V: protocol.Version, ID: r.ID, Type: "error"}
	if r.V != protocol.Version {
		out.Error = "unsupported protocol version"
		return out
	}
	if len(r.ID) == 0 || len(r.ID) > 128 || len(r.ClientID) == 0 || len(r.ClientID) > 128 {
		out.Error = "invalid request identifiers"
		return out
	}
	if r.SupportsSections && (r.Type != "poll" || r.Origins == nil || len(r.BrowserID) < 16 || len(r.BrowserID) > 128) {
		out.Error = "section support requires explicit site grants and browser identity"
		return out
	}
	now := e.now()
	if r.Type != "poll" {
		e.observeSectionBrowser(r, now)
	}
	var err error
	switch r.Type {
	case "heartbeat":
		e.browserSeen = now
		e.browserClient = r.ClientID
		out.Type = "ack"
	case "poll":
		e.browserSeen = now
		e.browserClient = r.ClientID
		if err = e.recover(ctx, false, now); err == nil {
			out.Job, err = e.lease(ctx, r.ClientID, r.Origins, r.SupportsSections, r.BrowserID, now)
		}
		if err == nil {
			e.observeSectionBrowser(r, now)
			out.SupportsSections = true
			// Permission hints are volatile and describe this client's last valid
			// poll, never a durable authorization or a document failure.
			grants := r.Origins
			e.browserGrants = make(map[string]bool, len(grants))
			for _, raw := range grants {
				origin, _ := canonicalOrigin(raw)
				e.browserGrants[origin] = true
			}
			e.browserGrantClient = r.ClientID
			e.browserGrantSeen = now
			e.browserLegacy = r.Origins == nil
			out.Type = "idle"
			out.RetryAfterMS = 5000
			if out.Job != nil {
				out.Type = "job"
			}
		}
	case "sources":
		e.browserSeen = now
		e.browserClient = r.ClientID
		out.Origins, err = e.origins(ctx)
		if err == nil {
			out.Type = "sources"
			out.SupportsAOSPLocales = true
			out.SupportsSections = true
		}
	case "result":
		e.browserSeen = now
		e.browserClient = r.ClientID
		err = e.accept(ctx, r, now)
		if err == nil {
			out.Type = "ack"
			if xerr := e.reconcileLocked(ctx); xerr != nil {
				e.exportError = xerr.Error()
			}
		}
	default:
		err = fmt.Errorf("unknown request type")
	}
	if err != nil {
		out.Type = "error"
		out.Error = err.Error()
	}
	return out
}

func (e *Engine) lease(ctx context.Context, client string, origins []string, supportsSections bool, browserID string, now time.Time) (*protocol.Job, error) {
	if len(origins) > 100 {
		return nil, fmt.Errorf("too many browser origin capabilities")
	}
	if len(origins) == 0 {
		return nil, nil
	}
	grants := []string{}
	seen := map[string]bool{}
	for _, raw := range origins {
		origin, err := canonicalOrigin(raw)
		if err != nil {
			return nil, err
		}
		if !seen[origin] {
			seen[origin] = true
			grants = append(grants, origin)
		}
	}
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	paused, err := settingInt(ctx, tx, "paused")
	if err != nil {
		return nil, err
	}
	dispatch, err := settingInt(ctx, tx, "next_dispatch")
	if err != nil {
		return nil, err
	}
	if paused == 1 || dispatch > now.UnixMilli() {
		return nil, nil
	}
	if _, err = tx.ExecContext(ctx, "UPDATE sources SET blocked_reason='',blocked_until=0 WHERE blocked_until>0 AND blocked_until<=?", now.UnixMilli()); err != nil {
		return nil, err
	}
	var running int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM jobs WHERE state='running'").Scan(&running); err != nil {
		return nil, err
	}
	if running > 0 {
		return nil, nil
	}
	var id, doc, u, run, section, root, kind string
	placeholders := make([]string, len(grants))
	args := []any{now.UnixMilli(), supportsSections, browserID}
	for i, origin := range grants {
		placeholders[i] = "?"
		args = append(args, origin)
	}
	// All publisher origins use the same permission and document policy.
	err = tx.QueryRowContext(ctx, `SELECT j.id,COALESCE(j.document_id,''),COALESCE(d.url,sec.root),j.run_id,COALESCE(sec.id,''),COALESCE(sec.root,''),j.kind
		FROM jobs j LEFT JOIN documents d ON d.id=j.document_id LEFT JOIN sections sec ON sec.id=j.section_id
		JOIN collections c ON c.id=COALESCE(d.collection_id,sec.collection_id) JOIN sources s ON s.id=COALESCE(d.source_id,sec.source_id)
		WHERE j.state='pending' AND j.available_at<=? AND ((j.section_id IS NULL AND d.active=1) OR
		(j.section_id IS NOT NULL AND ?=1 AND sec.browser_id=? AND sec.state<>'stopped' AND (j.kind='discover' OR
		(sec.state='active' AND d.active=1 AND NOT EXISTS(SELECT 1 FROM jobs scan WHERE scan.section_id=sec.id AND scan.kind='discover' AND scan.state IN('pending','running'))))))
		AND c.active=1 AND s.paused=0 AND s.blocked_reason='' AND s.origin IN (`+strings.Join(placeholders, ",")+`)
		ORDER BY j.created_at,CASE j.kind WHEN 'discover' THEN 0 ELSE 1 END,COALESCE(d.url,sec.root) LIMIT 1`, args...).Scan(&id, &doc, &u, &run, &section, &root, &kind)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// Recheck the hard boundary even if an old database was modified externally.
	canonical, xerr := CanonicalURL(u)
	if section != "" {
		canonical, xerr = CanonicalSectionURL(u)
		if xerr == nil && !SectionContains(root, u) {
			xerr = fmt.Errorf("outside section")
		}
	}
	if xerr != nil || canonical != u {
		return nil, fmt.Errorf("stored URL violates public source policy")
	}
	token := randomID()
	if _, err = tx.ExecContext(ctx, "UPDATE jobs SET state='running',attempts=attempts+1,lease_until=?,lease_token=?,client_id=? WHERE id=?", now.Add(leaseDuration).UnixMilli(), token, client, id); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE documents SET status='running',last_attempt=?,last_error='' WHERE id=?", now.UnixMilli(), doc); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE runs SET state='running' WHERE id=?", run); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE settings SET value=? WHERE key='next_dispatch'", strconv.FormatInt(now.Add(time.Duration(e.cfg.PaceSeconds)*time.Second).UnixMilli(), 10)); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	job := &protocol.Job{ID: id, LeaseToken: token, URL: u, TimeoutMS: 45000}
	if section != "" {
		job.Section = &protocol.Section{Root: root, Discover: kind == "discover"}
	}
	return job, nil
}

func (e *Engine) accept(ctx context.Context, r protocol.Request, now time.Time) error {
	if r.Result == nil || len(r.JobID) > 128 || len(r.LeaseToken) > 128 {
		return fmt.Errorf("invalid result envelope")
	}
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var state, token, client, doc, u, oldHash, oldMarkdown, section, root, browserID, kind, source string
	var until int64
	var attempts, revision int
	err = tx.QueryRowContext(ctx, `SELECT j.state,j.lease_token,j.client_id,j.lease_until,j.attempts,COALESCE(j.document_id,''),COALESCE(d.url,sec.root),COALESCE(d.revision,0),COALESCE(d.content_hash,''),COALESCE(rev.markdown,''),COALESCE(sec.id,''),COALESCE(sec.root,''),COALESCE(sec.browser_id,''),j.kind,COALESCE(d.source_id,sec.source_id) FROM jobs j LEFT JOIN documents d ON d.id=j.document_id LEFT JOIN sections sec ON sec.id=j.section_id LEFT JOIN revisions rev ON rev.document_id=d.id AND rev.number=d.revision WHERE j.id=?`, r.JobID).Scan(&state, &token, &client, &until, &attempts, &doc, &u, &revision, &oldHash, &oldMarkdown, &section, &root, &browserID, &kind, &source)
	if err == sql.ErrNoRows {
		return fmt.Errorf("unknown job")
	}
	if err != nil {
		return err
	}
	if token == "" || token != r.LeaseToken || client != r.ClientID {
		return fmt.Errorf("stale or invalid acquisition lease")
	}
	if section != "" && r.BrowserID != browserID {
		return fmt.Errorf("result belongs to another browser installation")
	}
	if state == "succeeded" {
		return nil
	}
	if state != "running" || until <= now.UnixMilli() {
		return fmt.Errorf("expired or cancelled acquisition lease")
	}
	result := *r.Result
	canonical, xerr := CanonicalURL(result.URL)
	if section != "" {
		canonical, xerr = CanonicalSectionURL(result.URL)
	}
	if xerr != nil || canonical != u {
		result.OK = false
		result.ErrorCode = "unsupported_url"
		result.Error = "Acquisition navigated outside the configured canonical document"
	}
	result.Markdown = normalizeMarkdown(result.Markdown)
	result.Title = strings.TrimSpace(result.Title)
	if result.OK && kind != "discover" {
		if reason := invalidExtraction(result, oldMarkdown); reason != "" {
			result.OK = false
			result.ErrorCode = "incomplete"
			result.Error = reason
		}
	}
	if result.OK && section != "" {
		if xerr := recordDiscovered(ctx, tx, section, result.DiscoveredURLs, kind == "discover", now.UnixMilli()); xerr != nil {
			if !errors.Is(xerr, errDiscovery) {
				return xerr
			}
			result.OK = false
			result.ErrorCode = "incomplete"
			result.Error = xerr.Error()
		}
	}
	if !result.OK {
		if err = e.fail(ctx, tx, r.JobID, doc, source, section, attempts, result, now); err != nil {
			return err
		}
		if err = finishRuns(ctx, tx, now.UnixMilli()); err != nil {
			return err
		}
		return tx.Commit()
	}
	if kind == "discover" {
		if _, err = tx.ExecContext(ctx, "UPDATE jobs SET state='succeeded',finished_at=?,outcome='discovered',error='',error_code='' WHERE id=?", now.UnixMilli(), r.JobID); err != nil {
			return err
		}
		if err = finishRuns(ctx, tx, now.UnixMilli()); err != nil {
			return err
		}
		return tx.Commit()
	}
	diagnostics := boundedDiagnostics(result.Diagnostics)
	if len(result.Assets) > 0 {
		diagnostics = append(diagnostics, "remote_assets: images and diagrams remain remote URLs; offline media is incomplete")
	}
	diagJSON, _ := json.Marshal(diagnostics)
	metricsJSON, _ := json.Marshal(result.Metrics)
	hashBytes := sha256.Sum256([]byte(result.Title + "\n" + result.Markdown))
	hash := hex.EncodeToString(hashBytes[:])
	changed := hash != oldHash
	extracted := result.ExtractedAt
	if t, xerr := time.Parse(time.RFC3339Nano, extracted); xerr != nil || t.After(now.Add(5*time.Minute)) || t.Before(now.Add(-24*time.Hour)) {
		extracted = now.UTC().Format(time.RFC3339Nano)
	}
	outcome := "unchanged"
	if changed {
		revision++
		outcome = "changed"
		if revision == 1 {
			outcome = "created"
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO revisions(document_id,number,title,markdown,content_hash,extracted_at,created_at,diagnostics,metrics) VALUES(?,?,?,?,?,?,?,?,?)", doc, revision, result.Title, result.Markdown, hash, extracted, now.UnixMilli(), string(diagJSON), string(metricsJSON)); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE documents SET title=?,revision=?,content_hash=?,status='current',last_success=?,last_changed=CASE WHEN ? THEN ? ELSE last_changed END,last_error='',diagnostics=? WHERE id=?`, result.Title, revision, hash, now.UnixMilli(), changed, now.UnixMilli(), string(diagJSON), doc); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM document_links WHERE document_id=?", doc); err != nil {
		return err
	}
	for _, l := range result.Links {
		if validReference(l.URL) {
			if _, err = tx.ExecContext(ctx, "INSERT INTO document_links(document_id,url,label) VALUES(?,?,?) ON CONFLICT DO NOTHING", doc, l.URL, truncate(l.Text, 500)); err != nil {
				return err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM asset_references WHERE document_id=?", doc); err != nil {
		return err
	}
	for _, a := range result.Assets {
		if validReference(a.URL) {
			if _, err = tx.ExecContext(ctx, "INSERT INTO asset_references(document_id,url,alt,kind) VALUES(?,?,?,?) ON CONFLICT DO NOTHING", doc, a.URL, truncate(a.Alt, 500), truncate(a.Kind, 30)); err != nil {
				return err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE jobs SET state='succeeded',finished_at=?,outcome=?,error='',error_code='' WHERE id=?", now.UnixMilli(), outcome, r.JobID); err != nil {
		return err
	}
	if err = finishRuns(ctx, tx, now.UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

func invalidExtraction(r protocol.Result, old string) string {
	if !utf8.ValidString(r.Markdown) || strings.ContainsRune(r.Markdown, 0) {
		return "Invalid text encoding"
	}
	if len(r.Markdown) > protocol.MaxMarkdown {
		return "Markdown exceeds application size limit"
	}
	if len(r.Title) == 0 || len(r.Title) > 500 || len(strings.Fields(r.Markdown)) < 30 || len(r.Markdown) < 200 || r.Metrics.TextChars < 100 {
		return "Extraction is empty or below minimum document size"
	}
	if len(r.Links) > 5000 || len(r.Assets) > 1000 || len(r.Diagnostics) > 100 {
		return "Extraction metadata exceeds application limits"
	}
	title := strings.ToLower(r.Title)
	for _, marker := range []string{"access denied", "sign in", "sign-in", "too many requests", "404", "page not found", "verify you are human", "captcha", "error 403"} {
		if strings.Contains(title, marker) {
			return "Unexpected error or authentication document"
		}
	}
	if len(old) > 500 && len(r.Markdown)*2 < len(old) {
		return "Extraction shrank by more than 50%; previous revision retained for operator review"
	}
	return ""
}

func (e *Engine) fail(ctx context.Context, tx *sql.Tx, job, doc, source, section string, attempts int, r protocol.Result, now time.Time) error {
	code := r.ErrorCode
	allowed := map[string]bool{"access_denied": true, "auth_required": true, "rate_limited": true, "unexpected_document": true, "incomplete": true, "timeout": true, "navigation_failed": true, "unsupported_url": true, "unsupported_browser": true, "extraction_failed": true}
	if !allowed[code] {
		code = "extraction_failed"
	}
	// Error strings are diagnostics only, never copied document text.
	message := truncate(strings.ReplaceAll(strings.ReplaceAll(r.Error, "\r", " "), "\n", " "), 500)
	if message == "" {
		message = code
	}
	retryable := code == "timeout" || code == "navigation_failed" || code == "extraction_failed" || code == "rate_limited"
	state := "failed"
	finished := now.UnixMilli()
	available := now.Add(time.Duration(attempts) * time.Minute).UnixMilli()
	if retryable && attempts < maxAttempts {
		state = "pending"
		finished = 0
	}
	if code == "rate_limited" {
		available = now.Add(15 * time.Minute).UnixMilli()
		if _, err := tx.ExecContext(ctx, "UPDATE sources SET blocked_reason=?,blocked_until=? WHERE id=?", "Rate limited; source deferred for 15 minutes", available, source); err != nil {
			return err
		}
	}
	if code == "access_denied" || code == "auth_required" {
		if _, err := tx.ExecContext(ctx, "UPDATE sources SET blocked_reason=?,blocked_until=0 WHERE id=?", "Source returned "+code+"; review authorization before explicit resume", source); err != nil {
			return err
		}
	}
	if section != "" && doc == "" {
		if _, err := tx.ExecContext(ctx, "UPDATE sections SET error=?,state=CASE WHEN state IN('previewing','ready','failed') THEN ? ELSE state END WHERE id=?", message, map[bool]string{true: "previewing", false: "failed"}[state == "pending"], section); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE jobs SET state=?,available_at=?,finished_at=?,error_code=?,error=?,lease_until=0,lease_token='',client_id='' WHERE id=?", state, available, finished, code, message, job); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE documents SET status=?,last_error=? WHERE id=?", state, message, doc)
	return err
}

func normalizeMarkdown(s string) string {
	return strings.Trim(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n"), "\n") + "\n"
}
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	b := s[:n]
	for !utf8.ValidString(b) {
		b = b[:len(b)-1]
	}
	return b
}
func boundedDiagnostics(in []string) []string {
	out := make([]string, 0, len(in))
	for i, s := range in {
		if i >= 100 {
			break
		}
		out = append(out, truncate(s, 500))
	}
	return out
}
func validReference(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && len(raw) <= 4096 && u.User == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && !strings.ContainsAny(raw, "\r\n")
}
