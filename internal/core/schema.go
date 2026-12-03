package core

import (
	"context"
	"database/sql"
	"fmt"
)

const schemaV1 = `
CREATE TABLE settings (key TEXT PRIMARY KEY,value TEXT NOT NULL);
INSERT INTO settings VALUES('paused','0'),('next_dispatch','0');
CREATE TABLE sources (id TEXT PRIMARY KEY,origin TEXT NOT NULL UNIQUE,blocked_reason TEXT NOT NULL DEFAULT '',blocked_until INTEGER NOT NULL DEFAULT 0);
INSERT INTO sources(id,origin) VALUES('aosp','https://source.android.com');
CREATE TABLE collections (id TEXT PRIMARY KEY,name TEXT NOT NULL,source_id TEXT NOT NULL REFERENCES sources(id),active INTEGER NOT NULL DEFAULT 1);
CREATE TABLE schedules (collection_id TEXT PRIMARY KEY REFERENCES collections(id),interval_ms INTEGER NOT NULL,next_run INTEGER NOT NULL,last_run INTEGER NOT NULL DEFAULT 0);
CREATE TABLE documents (
 id TEXT PRIMARY KEY,collection_id TEXT NOT NULL REFERENCES collections(id),url TEXT NOT NULL UNIQUE,filename TEXT NOT NULL UNIQUE,
 active INTEGER NOT NULL DEFAULT 1,title TEXT NOT NULL DEFAULT '',revision INTEGER NOT NULL DEFAULT 0,content_hash TEXT NOT NULL DEFAULT '',
 status TEXT NOT NULL DEFAULT 'pending',last_attempt INTEGER NOT NULL DEFAULT 0,last_success INTEGER NOT NULL DEFAULT 0,last_changed INTEGER NOT NULL DEFAULT 0,
 last_error TEXT NOT NULL DEFAULT '',diagnostics TEXT NOT NULL DEFAULT '[]');
CREATE TABLE revisions (
 document_id TEXT NOT NULL REFERENCES documents(id),number INTEGER NOT NULL,title TEXT NOT NULL,markdown TEXT NOT NULL,content_hash TEXT NOT NULL,
 extracted_at TEXT NOT NULL,created_at INTEGER NOT NULL,diagnostics TEXT NOT NULL,metrics TEXT NOT NULL,
 PRIMARY KEY(document_id,number));
CREATE TABLE document_links(document_id TEXT NOT NULL REFERENCES documents(id),url TEXT NOT NULL,label TEXT NOT NULL,PRIMARY KEY(document_id,url));
CREATE TABLE asset_references(document_id TEXT NOT NULL REFERENCES documents(id),url TEXT NOT NULL,alt TEXT NOT NULL,kind TEXT NOT NULL,PRIMARY KEY(document_id,url));
CREATE TABLE runs (id TEXT PRIMARY KEY,collection_id TEXT NOT NULL REFERENCES collections(id),trigger TEXT NOT NULL,started_at INTEGER NOT NULL,finished_at INTEGER NOT NULL DEFAULT 0,state TEXT NOT NULL DEFAULT 'pending');
CREATE TABLE jobs (
 id TEXT PRIMARY KEY,run_id TEXT NOT NULL REFERENCES runs(id),document_id TEXT NOT NULL REFERENCES documents(id),state TEXT NOT NULL DEFAULT 'pending',
 attempts INTEGER NOT NULL DEFAULT 0,available_at INTEGER NOT NULL,lease_until INTEGER NOT NULL DEFAULT 0,lease_token TEXT NOT NULL DEFAULT '',client_id TEXT NOT NULL DEFAULT '',
 created_at INTEGER NOT NULL,finished_at INTEGER NOT NULL DEFAULT 0,error_code TEXT NOT NULL DEFAULT '',error TEXT NOT NULL DEFAULT '',outcome TEXT NOT NULL DEFAULT '');
CREATE UNIQUE INDEX one_active_document_job ON jobs(document_id) WHERE state IN ('pending','running');
CREATE UNIQUE INDEX one_global_running_job ON jobs((1)) WHERE state='running';
CREATE INDEX jobs_dispatch ON jobs(state,available_at,created_at);
CREATE TABLE export_state(document_id TEXT PRIMARY KEY REFERENCES documents(id),revision INTEGER NOT NULL DEFAULT 0,exported_at INTEGER NOT NULL DEFAULT 0,error TEXT NOT NULL DEFAULT '');
PRAGMA user_version=1;
`

// collections.source_id remains as a legacy compatibility column. Source policy
// now belongs to each document so a collection may contain unrelated origins.
const schemaV2 = `
ALTER TABLE documents ADD COLUMN source_id TEXT REFERENCES sources(id);
ALTER TABLE documents ADD COLUMN managed INTEGER NOT NULL DEFAULT 0;
UPDATE documents SET source_id='aosp';
CREATE INDEX documents_source ON documents(source_id,active);
PRAGMA user_version=2;
`

const schemaV3 = `
CREATE TABLE sources_v3(id TEXT PRIMARY KEY,origin TEXT NOT NULL,blocked_reason TEXT NOT NULL DEFAULT '',blocked_until INTEGER NOT NULL DEFAULT 0,scope TEXT NOT NULL DEFAULT '',paused INTEGER NOT NULL DEFAULT 0,UNIQUE(scope,origin));
INSERT INTO sources_v3(id,origin,blocked_reason,blocked_until) SELECT id,origin,blocked_reason,blocked_until FROM sources;
DROP TABLE sources;
ALTER TABLE sources_v3 RENAME TO sources;
ALTER TABLE collections ADD COLUMN kind TEXT NOT NULL DEFAULT 'documents';
CREATE TABLE documents_v3 (
 id TEXT PRIMARY KEY,collection_id TEXT NOT NULL REFERENCES collections(id),url TEXT NOT NULL,filename TEXT NOT NULL UNIQUE,
 active INTEGER NOT NULL DEFAULT 1,title TEXT NOT NULL DEFAULT '',revision INTEGER NOT NULL DEFAULT 0,content_hash TEXT NOT NULL DEFAULT '',
 status TEXT NOT NULL DEFAULT 'pending',last_attempt INTEGER NOT NULL DEFAULT 0,last_success INTEGER NOT NULL DEFAULT 0,last_changed INTEGER NOT NULL DEFAULT 0,
 last_error TEXT NOT NULL DEFAULT '',diagnostics TEXT NOT NULL DEFAULT '[]',source_id TEXT REFERENCES sources(id),managed INTEGER NOT NULL DEFAULT 0,
 identity_key TEXT NOT NULL UNIQUE,UNIQUE(collection_id,url));
INSERT INTO documents_v3 SELECT id,collection_id,url,filename,active,title,revision,content_hash,status,last_attempt,last_success,last_changed,last_error,diagnostics,source_id,managed,url FROM documents;
DROP TABLE documents;
ALTER TABLE documents_v3 RENAME TO documents;
CREATE INDEX documents_source ON documents(source_id,active);
CREATE TABLE sections(id TEXT PRIMARY KEY,collection_id TEXT NOT NULL UNIQUE REFERENCES collections(id),label TEXT NOT NULL,root TEXT NOT NULL,source_id TEXT NOT NULL REFERENCES sources(id),browser_id TEXT NOT NULL,state TEXT NOT NULL DEFAULT 'previewing',error TEXT NOT NULL DEFAULT '',created_at INTEGER NOT NULL,last_discovery INTEGER NOT NULL DEFAULT 0);
CREATE TABLE section_members(section_id TEXT NOT NULL REFERENCES sections(id),url TEXT NOT NULL,document_id TEXT REFERENCES documents(id),first_seen INTEGER NOT NULL,last_seen INTEGER NOT NULL,PRIMARY KEY(section_id,url));
CREATE TABLE jobs_v3 (
 id TEXT PRIMARY KEY,run_id TEXT NOT NULL REFERENCES runs(id),document_id TEXT REFERENCES documents(id),state TEXT NOT NULL DEFAULT 'pending',
 attempts INTEGER NOT NULL DEFAULT 0,available_at INTEGER NOT NULL,lease_until INTEGER NOT NULL DEFAULT 0,lease_token TEXT NOT NULL DEFAULT '',client_id TEXT NOT NULL DEFAULT '',
 created_at INTEGER NOT NULL,finished_at INTEGER NOT NULL DEFAULT 0,error_code TEXT NOT NULL DEFAULT '',error TEXT NOT NULL DEFAULT '',outcome TEXT NOT NULL DEFAULT '',
 section_id TEXT REFERENCES sections(id),kind TEXT NOT NULL DEFAULT 'acquire',CHECK((kind='acquire' AND document_id IS NOT NULL) OR (kind='discover' AND section_id IS NOT NULL AND document_id IS NULL)));
INSERT INTO jobs_v3(id,run_id,document_id,state,attempts,available_at,lease_until,lease_token,client_id,created_at,finished_at,error_code,error,outcome) SELECT id,run_id,document_id,state,attempts,available_at,lease_until,lease_token,client_id,created_at,finished_at,error_code,error,outcome FROM jobs;
DROP TABLE jobs;
ALTER TABLE jobs_v3 RENAME TO jobs;
CREATE UNIQUE INDEX one_active_document_job ON jobs(document_id) WHERE state IN ('pending','running') AND document_id IS NOT NULL;
CREATE UNIQUE INDEX one_active_discovery_job ON jobs(section_id) WHERE state IN ('pending','running') AND kind='discover';
CREATE UNIQUE INDEX one_global_running_job ON jobs((1)) WHERE state='running';
CREATE INDEX jobs_dispatch ON jobs(state,available_at,created_at);
PRAGMA user_version=3;
`

const schemaV4 = `
ALTER TABLE section_members ADD COLUMN current INTEGER NOT NULL DEFAULT 1;
PRAGMA user_version=4;
`

func migrate(ctx context.Context, db *sql.DB) error {
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > 4 {
		return fmt.Errorf("database schema %d is newer than this application", version)
	}
	if version == 4 {
		return nil
	}
	// Rebuild referenced tables without changing their established names or IDs.
	// Exclusive daemon ownership and the single connection prevent concurrent use.
	if _, err := db.ExecContext(ctx, "PRAGMA foreign_keys=OFF"); err != nil {
		return err
	}
	defer db.ExecContext(context.Background(), "PRAGMA foreign_keys=ON")
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if version == 0 {
		if _, err = tx.ExecContext(ctx, schemaV1); err != nil {
			return fmt.Errorf("schema migration v1: %w", err)
		}
	}
	if version < 2 {
		if _, err = tx.ExecContext(ctx, schemaV2); err != nil {
			return fmt.Errorf("schema migration v2: %w", err)
		}
	}
	if version < 3 {
		if _, err = tx.ExecContext(ctx, schemaV3); err != nil {
			return fmt.Errorf("schema migration v3: %w", err)
		}
	}
	if _, err = tx.ExecContext(ctx, schemaV4); err != nil {
		return fmt.Errorf("schema migration v4: %w", err)
	}
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	bad := rows.Next()
	checkErr := rows.Err()
	rows.Close()
	if checkErr != nil {
		return checkErr
	}
	if bad {
		return fmt.Errorf("schema migration foreign key check failed")
	}
	return tx.Commit()
}
