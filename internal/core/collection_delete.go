package core

import (
	"bufio"
	"context"
	"database/sql"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const deletedCollectionKey = "deleted_collection:"
const pendingExportKey = "delete_collection_export:"

// DeleteCollection permanently removes one confirmed collection. The boolean
// reports that export cleanup will need to be retried after the database commit.
func (e *Engine) DeleteCollection(ctx context.Context, id, confirmation string) (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	var name, kind string
	err = tx.QueryRowContext(ctx, "SELECT name,kind FROM collections WHERE id=?", id).Scan(&name, &kind)
	if err == sql.ErrNoRows {
		return false, ErrCollectionNotFound
	}
	if err != nil {
		return false, err
	}
	if confirmation == "" || confirmation != name {
		return false, fmt.Errorf("enter the exact collection name to confirm deletion")
	}
	if kind != "section" {
		if _, err := tx.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES(?, '1') ON CONFLICT(key) DO NOTHING", deletedCollectionKey+id); err != nil {
			return false, err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO settings(key,value)
		SELECT ?||filename,id FROM documents WHERE collection_id=?
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, pendingExportKey, id); err != nil {
		return false, err
	}

	statements := []string{
		"DELETE FROM jobs WHERE run_id IN(SELECT id FROM runs WHERE collection_id=?)",
		"DELETE FROM runs WHERE collection_id=?",
		"DELETE FROM section_members WHERE section_id IN(SELECT id FROM sections WHERE collection_id=?)",
		"DELETE FROM document_links WHERE document_id IN(SELECT id FROM documents WHERE collection_id=?)",
		"DELETE FROM asset_references WHERE document_id IN(SELECT id FROM documents WHERE collection_id=?)",
		"DELETE FROM revisions WHERE document_id IN(SELECT id FROM documents WHERE collection_id=?)",
		"DELETE FROM export_state WHERE document_id IN(SELECT id FROM documents WHERE collection_id=?)",
		"DELETE FROM documents WHERE collection_id=?",
		"DELETE FROM sections WHERE collection_id=?",
		"DELETE FROM schedules WHERE collection_id=?",
		"DELETE FROM collections WHERE id=?",
		"DELETE FROM sources WHERE scope=? AND NOT EXISTS(SELECT 1 FROM collections WHERE source_id=sources.id) AND NOT EXISTS(SELECT 1 FROM documents WHERE source_id=sources.id) AND NOT EXISTS(SELECT 1 FROM sections WHERE source_id=sources.id)",
	}
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement, id); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	// A stale browser result can no longer find its lease. Reconciliation
	// removes the exact exports and refreshes links from surviving collections.
	if err := e.reconcileLocked(ctx); err != nil {
		e.exportError = err.Error()
		return true, nil
	}
	return false, nil
}

func (e *Engine) removePendingCollectionExports(ctx context.Context) error {
	rows, err := e.db.QueryContext(ctx, `SELECT s.key,s.value,EXISTS(
		SELECT 1 FROM documents WHERE ?||filename=s.key)
		FROM settings s WHERE substr(s.key,1,?)=?`, pendingExportKey, len(pendingExportKey), pendingExportKey)
	if err != nil {
		return err
	}
	type pendingExport struct {
		key, id string
		reused  bool
	}
	var pending []pendingExport
	for rows.Next() {
		var p pendingExport
		if err := rows.Scan(&p.key, &p.id, &p.reused); err != nil {
			rows.Close()
			return err
		}
		pending = append(pending, p)
	}
	err = rows.Err()
	rows.Close()
	if err != nil || len(pending) == 0 {
		return err
	}
	home, err := os.OpenRoot(e.home)
	if err != nil {
		return err
	}
	defer home.Close()
	library, err := home.Lstat("library")
	if err != nil {
		return err
	}
	if !library.IsDir() || library.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("the Markdown repository must be an ordinary directory")
	}
	root, err := home.OpenRoot("library")
	if err != nil {
		return err
	}
	defer root.Close()
	var firstErr error
	for _, p := range pending {
		relative := strings.TrimPrefix(p.key, pendingExportKey)
		var err error
		if !p.reused {
			err = removeOwnedExport(root, relative, p.id)
		}
		if err == nil {
			_, err = e.db.ExecContext(ctx, "DELETE FROM settings WHERE key=?", p.key)
		}
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("collection export cleanup for %s: %w", relative, err)
		}
	}
	return firstErr
}

func removeOwnedExport(root *os.Root, relative, documentID string) error {
	collection, filename, hasFolder := strings.Cut(relative, "/")
	if !fs.ValidPath(relative) || !hasFolder || !collectionID.MatchString(collection) ||
		path.Base(filename) != filename || len(documentID) != 32 ||
		!strings.HasSuffix(filename, "-"+documentID[:8]+".md") || strings.ContainsAny(relative, "\\:") {
		return fmt.Errorf("invalid managed export path")
	}
	name := filepath.FromSlash(relative)
	info, err := root.Lstat(name)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("expected an ordinary Markdown file")
	}
	file, err := root.Open(name)
	if err != nil {
		return err
	}
	scanner := bufio.NewScanner(io.LimitReader(file, 1024))
	isOwned := scanner.Scan() && scanner.Text() == "---" && scanner.Scan() &&
		strings.Trim(strings.TrimPrefix(scanner.Text(), "document_id: "), `"'`) == documentID
	readErr := scanner.Err()
	closeErr := file.Close()
	if readErr != nil {
		return readErr
	}
	if closeErr != nil {
		return closeErr
	}
	if !isOwned {
		return fmt.Errorf("file does not have the matching DocSync document ID")
	}
	err = root.Remove(name)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
