package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const maxAttempts = 3
const leaseDuration = 120 * time.Second

type Engine struct {
	mu                 sync.Mutex
	db                 *sql.DB
	home               string
	cfg                Config
	now                func() time.Time
	browserSeen        time.Time
	browserClient      string
	browserGrantClient string
	browserGrantSeen   time.Time
	browserGrants      map[string]bool
	browserLegacy      bool
	browsers           map[string]browserPresence
	exportError        string
	// beforeReplace permits deterministic crash-window tests without production switches.
	beforeReplace func(string) error
}

func Open(home string, cfg Config) (*Engine, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(home)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(abs, 0700); err != nil {
		return nil, err
	}
	for _, dir := range []string{"data", "library", "logs", "backups"} {
		if err = managedDirectory(abs, filepath.Join(abs, dir)); err != nil {
			return nil, err
		}
	}
	databasePath := filepath.Join(abs, "data", "docsync.db")
	db, err := sql.Open("sqlite", databasePath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	e := &Engine{db: db, home: abs, cfg: cfg, now: time.Now}
	ctx := context.Background()
	for _, p := range []string{"PRAGMA busy_timeout=5000", "PRAGMA foreign_keys=ON", "PRAGMA journal_mode=WAL", "PRAGMA synchronous=FULL"} {
		if _, err = db.ExecContext(ctx, p); err != nil {
			db.Close()
			return nil, err
		}
	}
	if err = migrate(ctx, db); err == nil {
		err = e.configure(ctx)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	if err = e.recover(ctx, true, e.now()); err != nil {
		db.Close()
		return nil, err
	}
	// Export failures are recoverable operational state, not database startup failures.
	if err = e.reconcileLocked(ctx); err != nil {
		e.exportError = err.Error()
	}
	return e, nil
}

func (e *Engine) Close() error { e.mu.Lock(); defer e.mu.Unlock(); return e.db.Close() }
func (e *Engine) Home() string { return e.home }

func randomID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
func documentID(u string) string { h := sha256.Sum256([]byte(u)); return hex.EncodeToString(h[:16]) }

var nonFilename = regexp.MustCompile(`[^a-z0-9-]+`)

func (e *Engine) configure(ctx context.Context) error {
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if !e.cfg.preserveExisting {
		if _, err = tx.ExecContext(ctx, "UPDATE collections SET active=0 WHERE kind='documents'; UPDATE documents SET active=0 WHERE managed=0"); err != nil {
			return err
		}
	}
	now := e.now().UnixMilli()
	// This required column is retained from schema v1 for compatibility only;
	// actual source ownership belongs to documents and section records.
	var legacyCollectionSource string
	if err = tx.QueryRowContext(ctx, "SELECT id FROM sources ORDER BY id LIMIT 1").Scan(&legacyCollectionSource); err != nil {
		return err
	}
	for _, c := range e.cfg.Collections {
		var removed bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM settings WHERE key=?)", deletedCollectionKey+c.ID).Scan(&removed); err != nil {
			return err
		}
		if removed {
			continue
		}
		var existingKind string
		err = tx.QueryRowContext(ctx, "SELECT kind FROM collections WHERE id=?", c.ID).Scan(&existingKind)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if existingKind == "section" {
			return fmt.Errorf("configuration collection ID belongs to an existing section")
		}
		if err = ensureConfiguredCollection(ctx, tx, c, legacyCollectionSource, now); err != nil {
			return err
		}
		for _, u := range c.Documents {
			if _, err = ensureDocument(ctx, tx, c.ID, u, false); err != nil {
				return err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE collections SET active=1 WHERE id IN(SELECT collection_id FROM documents WHERE active=1)"); err != nil {
		return err
	}
	var total int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM documents d JOIN collections c ON c.id=d.collection_id WHERE d.active=1 AND c.kind='documents'").Scan(&total); err != nil {
		return err
	}
	if total > 100 {
		return fmt.Errorf("at most 100 configured and dashboard-added documents are supported")
	}
	if _, err = tx.ExecContext(ctx, `UPDATE jobs SET state='cancelled',finished_at=?,error_code='configuration_removed',error='Document removed from explicit configuration' WHERE state IN ('pending','running') AND document_id IN(SELECT id FROM documents WHERE active=0)`, now); err != nil {
		return err
	}
	if err = finishRuns(ctx, tx, now); err != nil {
		return err
	}
	return tx.Commit()
}

func ensureConfiguredCollection(ctx context.Context, tx *sql.Tx, c CollectionConfig, source string, now int64) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO collections(id,name,source_id,active) VALUES(?,?,?,1) ON CONFLICT(id) DO UPDATE SET name=excluded.name,active=1`, c.ID, c.Name, source); err != nil {
		return err
	}
	interval, _ := time.ParseDuration(c.Interval)
	_, err := tx.ExecContext(ctx, `INSERT INTO schedules(collection_id,interval_ms,next_run) VALUES(?,?,?) ON CONFLICT(collection_id) DO UPDATE SET interval_ms=excluded.interval_ms`, c.ID, interval.Milliseconds(), now)
	return err
}

func ensureDocument(ctx context.Context, tx *sql.Tx, collection, u string, managed bool) (string, error) {
	var kind string
	if err := tx.QueryRowContext(ctx, "SELECT kind FROM collections WHERE id=?", collection).Scan(&kind); err != nil {
		return "", err
	}
	identity := u
	scope := ""
	if kind == "section" {
		scope = collection
		identity = "section:" + collection + "\n" + u
	}
	id := documentID(identity)
	var existingCollection string
	err := tx.QueryRowContext(ctx, "SELECT collection_id FROM documents WHERE id=?", id).Scan(&existingCollection)
	if err == nil && existingCollection != collection {
		return "", fmt.Errorf("document collection relocation requires explicit migration: %s", u)
	}
	if err != nil && err != sql.ErrNoRows {
		return "", err
	}
	origin := originOf(u)
	source := documentID(origin)
	if scope != "" {
		source = documentID(scope + "\n" + origin)
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO sources(id,origin,scope) VALUES(?,?,?) ON CONFLICT(scope,origin) DO NOTHING", source, origin, scope); err != nil {
		return "", err
	}
	// Reuse historical source IDs without assigning any special publisher policy.
	if err = tx.QueryRowContext(ctx, "SELECT id FROM sources WHERE scope=? AND origin=?", scope, origin).Scan(&source); err != nil {
		return "", err
	}
	parsed, _ := url.Parse(u)
	base := path.Base(parsed.Path)
	if parsed.Path == "/" {
		base = parsed.Host
	}
	slug := nonFilename.ReplaceAllString(stringsLower(base), "-")
	if len(slug) > 60 {
		slug = slug[:60]
	}
	if slug == "" {
		slug = "document"
	}
	filename := filepath.ToSlash(filepath.Join(collection, slug+"-"+id[:8]+".md"))
	if _, err = tx.ExecContext(ctx, `INSERT INTO documents(id,collection_id,url,filename,active,source_id,managed,identity_key) VALUES(?,?,?,?,1,?,?,?) ON CONFLICT(id) DO UPDATE SET active=1,managed=MAX(documents.managed,excluded.managed),source_id=excluded.source_id`, id, collection, u, filename, source, managed, identity); err != nil {
		return "", err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO export_state(document_id) VALUES(?) ON CONFLICT DO NOTHING", id); err != nil {
		return "", err
	}
	return id, nil
}

// AddDocument records an explicit operator choice independently of YAML config.
// It queues only this document, and never discovers linked documents.
func (e *Engine) AddDocument(ctx context.Context, collection, rawURL string) error {
	u, err := CanonicalURL(rawURL)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var active int
	var kind string
	err = tx.QueryRowContext(ctx, "SELECT active,kind FROM collections WHERE id=?", collection).Scan(&active, &kind)
	if err == sql.ErrNoRows && e.cfg.preserveExisting && collection == "docs" {
		defaultCollection := DesktopConfig().Collections[0]
		var source string
		if err = tx.QueryRowContext(ctx, "SELECT id FROM sources WHERE scope='' ORDER BY id LIMIT 1").Scan(&source); err != nil {
			return err
		}
		if err = ensureConfiguredCollection(ctx, tx, defaultCollection, source, e.now().UnixMilli()); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM settings WHERE key=?", deletedCollectionKey+collection); err != nil {
			return err
		}
		active, kind = 1, "documents"
	}
	if err != nil || active != 1 {
		return fmt.Errorf("unknown active collection")
	}
	if kind == "section" {
		return fmt.Errorf("section members are managed through section discovery and approval")
	}
	var total, existing int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM documents d JOIN collections c ON c.id=d.collection_id WHERE d.active=1 AND c.kind='documents'").Scan(&total); err != nil {
		return err
	}
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM documents WHERE identity_key=? AND active=1", u).Scan(&existing); err != nil {
		return err
	}
	if total >= 100 && existing == 0 {
		return fmt.Errorf("at most 100 active documents are supported")
	}
	id, err := ensureDocument(ctx, tx, collection, u, true)
	if err != nil {
		return err
	}
	var pending int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM jobs WHERE document_id=? AND state IN('pending','running')", id).Scan(&pending); err != nil {
		return err
	}
	if pending == 0 {
		now := e.now().UnixMilli()
		run := randomID()
		if _, err = tx.ExecContext(ctx, "INSERT INTO runs(id,collection_id,trigger,started_at) VALUES(?,?,'add_document',?)", run, collection, now); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO jobs(id,run_id,document_id,available_at,created_at) VALUES(?,?,?,?,?)", randomID(), run, id, now, now); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE documents SET status='pending',last_error='' WHERE id=?", id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// StopDocument revokes acquisition work but preserves authoritative content and
// exports. Desktop restarts preserve this choice; an explicit YAML entry can
// re-enable it because that file remains an operator-authored configuration.
func (e *Engine) StopDocument(ctx context.Context, id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM documents WHERE id=?", id).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return fmt.Errorf("unknown document")
	}
	var section int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM documents d JOIN collections c ON c.id=d.collection_id WHERE d.id=? AND c.kind='section'", id).Scan(&section); err != nil {
		return err
	}
	if section > 0 {
		return fmt.Errorf("stop the section to stop discovery-managed documents")
	}
	if _, err = tx.ExecContext(ctx, "UPDATE documents SET active=0,status=CASE WHEN revision>0 THEN 'outdated' ELSE 'cancelled' END WHERE id=?", id); err != nil {
		return err
	}
	now := e.now().UnixMilli()
	if _, err = tx.ExecContext(ctx, "UPDATE jobs SET state='cancelled',finished_at=?,lease_token='',lease_until=0,client_id='',error_code='stopped',error='Document stopped by operator' WHERE document_id=? AND state IN('pending','running')", now, id); err != nil {
		return err
	}
	if err = finishRuns(ctx, tx, now); err != nil {
		return err
	}
	return tx.Commit()
}

func (e *Engine) Origins(ctx context.Context) ([]string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.origins(ctx)
}
func (e *Engine) origins(ctx context.Context) ([]string, error) {
	rows, err := e.db.QueryContext(ctx, "SELECT DISTINCT origin FROM sources WHERE id IN(SELECT d.source_id FROM documents d JOIN collections c ON c.id=d.collection_id WHERE d.active=1 AND c.active=1 UNION SELECT source_id FROM sections WHERE state<>'stopped') ORDER BY origin")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	origins := []string{}
	for rows.Next() {
		var origin string
		if err = rows.Scan(&origin); err != nil {
			return nil, err
		}
		origins = append(origins, origin)
	}
	return origins, rows.Err()
}

// Keep filename normalization deliberately ASCII and predictable on Windows.
func stringsLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

func finishRuns(ctx context.Context, tx *sql.Tx, now int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE runs SET finished_at=?,state=CASE
 WHEN EXISTS(SELECT 1 FROM jobs WHERE run_id=runs.id AND state='failed') THEN 'failed'
 WHEN EXISTS(SELECT 1 FROM jobs WHERE run_id=runs.id AND state='cancelled') THEN 'cancelled' ELSE 'succeeded' END
 WHERE finished_at=0 AND NOT EXISTS(SELECT 1 FROM jobs WHERE run_id=runs.id AND state IN('pending','running'))`, now)
	return err
}

func (e *Engine) recover(ctx context.Context, startup bool, now time.Time) error {
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	condition := "lease_until<=?"
	if startup {
		condition = "1=1 OR lease_until<=?"
	}
	if _, err = tx.ExecContext(ctx, `UPDATE jobs SET state=CASE WHEN attempts>=? THEN 'failed' ELSE 'pending' END,
 available_at=?,lease_until=0,lease_token='',client_id='',error_code='lease_expired',error='Acquisition interrupted; browser lease expired',
 finished_at=CASE WHEN attempts>=? THEN ? ELSE 0 END WHERE state='running' AND (`+condition+`)`, maxAttempts, now.UnixMilli(), maxAttempts, now.UnixMilli(), now.UnixMilli()); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE documents SET status='failed',last_error='Acquisition interrupted after maximum attempts' WHERE status='running' AND id IN(SELECT document_id FROM jobs WHERE state='failed' AND error_code='lease_expired') AND NOT EXISTS(SELECT 1 FROM jobs WHERE document_id=documents.id AND state IN('pending','running'))`); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE documents SET status='pending' WHERE id IN(SELECT document_id FROM jobs WHERE state='pending')`); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE sections SET state='failed',error='Section discovery interrupted after maximum attempts' WHERE state='previewing' AND EXISTS(SELECT 1 FROM jobs WHERE section_id=sections.id AND kind='discover' AND state='failed' AND error_code='lease_expired') AND NOT EXISTS(SELECT 1 FROM jobs WHERE section_id=sections.id AND kind='discover' AND state IN('pending','running'))`); err != nil {
		return err
	}
	if err = finishRuns(ctx, tx, now.UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

func (e *Engine) Sync(ctx context.Context, collection string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.enqueue(ctx, collection, "manual", e.now())
}

func (e *Engine) enqueue(ctx context.Context, collection, trigger string, now time.Time) error {
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "SELECT id FROM collections WHERE active=1 AND (?='' OR id=?)", collection, collection)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return fmt.Errorf("unknown collection")
	}
	for _, id := range ids {
		var kind string
		if err = tx.QueryRowContext(ctx, "SELECT kind FROM collections WHERE id=?", id).Scan(&kind); err != nil {
			return err
		}
		if kind == "section" {
			if err = enqueueDiscovery(ctx, tx, id, trigger, now.UnixMilli()); err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, "UPDATE schedules SET last_run=?,next_run=?+interval_ms WHERE collection_id=?", now.UnixMilli(), now.UnixMilli(), id); err != nil {
				return err
			}
		}
		var count int
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM documents WHERE collection_id=? AND active=1", id).Scan(&count); err != nil {
			return err
		}
		if count == 0 {
			continue
		}
		if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM jobs j JOIN documents d ON d.id=j.document_id WHERE d.collection_id=? AND j.state IN('pending','running')`, id).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		run := randomID()
		if _, err = tx.ExecContext(ctx, "INSERT INTO runs(id,collection_id,trigger,started_at) VALUES(?,?,?,?)", run, id, trigger, now.UnixMilli()); err != nil {
			return err
		}
		docs, err := tx.QueryContext(ctx, "SELECT id FROM documents WHERE active=1 AND collection_id=? ORDER BY url", id)
		if err != nil {
			return err
		}
		var docIDs []string
		for docs.Next() {
			var d string
			if err = docs.Scan(&d); err != nil {
				docs.Close()
				return err
			}
			docIDs = append(docIDs, d)
		}
		err = docs.Err()
		docs.Close()
		if err != nil {
			return err
		}
		for _, d := range docIDs {
			var sectionID any
			if kind == "section" {
				sectionID = id
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO jobs(id,run_id,document_id,section_id,available_at,created_at) VALUES(?,?,?,?,?,?)", randomID(), run, d, sectionID, now.UnixMilli(), now.UnixMilli()); err != nil {
				return err
			}
		}
		if _, err = tx.ExecContext(ctx, "UPDATE documents SET status='pending',last_error='' WHERE collection_id=? AND active=1", id); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE schedules SET last_run=?,next_run=?+interval_ms WHERE collection_id=?", now.UnixMilli(), now.UnixMilli(), id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (e *Engine) Tick(ctx context.Context, now time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.recover(ctx, false, now); err != nil {
		return err
	}
	var paused string
	if err := e.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='paused'").Scan(&paused); err != nil {
		return err
	}
	if paused == "1" {
		return nil
	}
	rows, err := e.db.QueryContext(ctx, `SELECT s.collection_id FROM schedules s JOIN collections c ON c.id=s.collection_id WHERE c.active=1 AND s.next_run<=?`, now.UnixMilli())
	if err != nil {
		return err
	}
	var due []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		due = append(due, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, id := range due {
		if err = e.enqueue(ctx, id, "schedule", now); err != nil {
			return err
		}
		// Coalesce missed runs even when an older pending run already exists.
		if _, err = e.db.ExecContext(ctx, "UPDATE schedules SET next_run=?+interval_ms WHERE collection_id=?", now.UnixMilli(), id); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) Pause(ctx context.Context, paused bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	value := "0"
	if paused {
		value = "1"
	}
	if _, err = tx.ExecContext(ctx, "UPDATE settings SET value=? WHERE key='paused'", value); err != nil {
		return err
	}
	if !paused {
		if _, err = tx.ExecContext(ctx, "UPDATE sources SET blocked_reason='',blocked_until=0 WHERE scope=''"); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (e *Engine) Cancel(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := e.now().UnixMilli()
	if _, err = tx.ExecContext(ctx, "UPDATE documents SET status=CASE WHEN revision>0 THEN 'outdated' ELSE 'cancelled' END WHERE id IN(SELECT document_id FROM jobs WHERE state IN('pending','running'))"); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE jobs SET state='cancelled',finished_at=?,lease_token='',error_code='cancelled',error='Cancelled by operator' WHERE state IN('pending','running')", now); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE sections SET state='failed',error='Discovery cancelled by operator' WHERE state='previewing'"); err != nil {
		return err
	}
	if err = finishRuns(ctx, tx, now); err != nil {
		return err
	}
	return tx.Commit()
}

func settingInt(ctx context.Context, tx *sql.Tx, key string) (int64, error) {
	var s string
	if err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=?", key).Scan(&s); err != nil {
		return 0, err
	}
	return strconv.ParseInt(s, 10, 64)
}
