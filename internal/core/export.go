package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

type exportDocument struct {
	ID, Title, URL, Collection, Filename, Hash, Markdown, ExtractedAt, Diagnostics string
	LinkScope                                                                      string
	Revision                                                                       int
}

func (e *Engine) Reconcile(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.reconcileLocked(ctx)
}

func (e *Engine) reconcileLocked(ctx context.Context) error {
	firstErr := e.removePendingCollectionExports(ctx)
	rows, err := e.db.QueryContext(ctx, `SELECT d.id,d.title,d.url,d.collection_id,d.filename,d.content_hash,r.markdown,r.extracted_at,d.diagnostics,d.revision,
		CASE WHEN c.kind='section' THEN c.id ELSE '' END
		FROM documents d JOIN collections c ON c.id=d.collection_id
		JOIN revisions r ON r.document_id=d.id AND r.number=d.revision ORDER BY d.id`)
	if err != nil {
		return err
	}
	var docs []exportDocument
	linksByScope := map[string]map[string]string{}
	for rows.Next() {
		var d exportDocument
		if err = rows.Scan(&d.ID, &d.Title, &d.URL, &d.Collection, &d.Filename, &d.Hash, &d.Markdown, &d.ExtractedAt, &d.Diagnostics, &d.Revision, &d.LinkScope); err != nil {
			rows.Close()
			return err
		}
		docs = append(docs, d)
		if linksByScope[d.LinkScope] == nil {
			linksByScope[d.LinkScope] = make(map[string]string)
		}
		linksByScope[d.LinkScope][d.URL] = d.Filename
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, d := range docs {
		data, xerr := renderDocument(d, linksByScope[d.LinkScope])
		if xerr == nil {
			xerr = e.writeExport(d.Filename, data)
		}
		if xerr != nil {
			message := "Export failed for " + d.Filename + ": " + xerr.Error()
			_, _ = e.db.ExecContext(ctx, "UPDATE export_state SET error=? WHERE document_id=?", truncate(message, 1000), d.ID)
			if firstErr == nil {
				firstErr = fmt.Errorf("%s", message)
			}
			continue
		}
		if _, xerr = e.db.ExecContext(ctx, "UPDATE export_state SET revision=?,exported_at=?,error='' WHERE document_id=?", d.Revision, e.now().UnixMilli(), d.ID); xerr != nil && firstErr == nil {
			firstErr = xerr
		}
	}
	e.exportError = ""
	if firstErr != nil {
		e.exportError = firstErr.Error()
	}
	return firstErr
}

func renderDocument(d exportDocument, links map[string]string) ([]byte, error) {
	diagnostics := []string{}
	if err := json.Unmarshal([]byte(d.Diagnostics), &diagnostics); err != nil {
		return nil, fmt.Errorf("invalid stored extraction diagnostics: %w", err)
	}
	sourceURL, err := url.Parse(d.URL)
	if err != nil {
		return nil, fmt.Errorf("invalid stored source URL")
	}
	sourceName := sourceURL.Hostname()
	licenseNotice := "Original publisher rights and page-specific notices apply; DocSync does not determine a license or permission to redistribute. "
	front := struct {
		DocumentID  string   `yaml:"document_id"`
		Title       string   `yaml:"title"`
		Source      string   `yaml:"source_url"`
		Collection  string   `yaml:"collection"`
		Revision    int      `yaml:"revision"`
		ContentHash string   `yaml:"content_hash"`
		ExtractedAt string   `yaml:"extracted_at"`
		Managed     bool     `yaml:"managed_output"`
		Diagnostics []string `yaml:"diagnostics"`
	}{d.ID, d.Title, d.URL, d.Collection, d.Revision, d.Hash, d.ExtractedAt, true, diagnostics}
	metadata, err := yaml.Marshal(front)
	if err != nil {
		return nil, err
	}
	canonicalize := CanonicalURL
	if d.LinkScope != "" {
		canonicalize = CanonicalSectionURL
	}
	md := rewriteLinks(d.Markdown, d.Filename, links, canonicalize)
	text := "---\n" + string(metadata) + "---\n\n" + md + "\n---\n\nSource: [" + sourceName + "](" + d.URL + "). Converted to Markdown by DocSync. " +
		licenseNotice +
		"This file is managed output; local edits are replaced on reconciliation. Images and attachments may require an internet connection.\n"
	return []byte(text), nil
}

var markdownURL = regexp.MustCompile(`\]\((https://[^\s)]+)\)`)

func rewriteLinks(markdown, filename string, known map[string]string, canonicalize func(string) (string, error)) string {
	lines := strings.Split(markdown, "\n")
	fence := ""
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " ")
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			marker := trimmed[0]
			n := 0
			for n < len(trimmed) && trimmed[n] == marker {
				n++
			}
			mark := trimmed[:n]
			if fence == "" {
				fence = mark
			} else if fence[0] == marker && len(mark) >= len(fence) && strings.TrimSpace(trimmed[n:]) == "" {
				fence = ""
			}
			continue
		}
		// Conservatively leave the whole line unchanged when inline code is present.
		if fence != "" || strings.Contains(line, "`") || strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t") {
			continue
		}
		lines[i] = markdownURL.ReplaceAllStringFunc(line, func(match string) string {
			raw := match[2 : len(match)-1]
			u, err := url.Parse(raw)
			if err != nil {
				return match
			}
			fragment := u.Fragment
			canonical, err := canonicalize(raw)
			if err != nil {
				return match
			}
			target, ok := known[canonical]
			if !ok {
				return match
			}
			rel, err := filepath.Rel(filepath.Dir(filepath.FromSlash(filename)), filepath.FromSlash(target))
			if err != nil {
				return match
			}
			suffix := ""
			if fragment != "" {
				suffix = "#" + url.PathEscape(fragment)
			}
			return "](" + filepath.ToSlash(rel) + suffix + ")"
		})
	}
	return strings.Join(lines, "\n")
}

func (e *Engine) writeExport(relative string, data []byte) error {
	root := filepath.Join(e.home, "library")
	target := filepath.Join(root, filepath.FromSlash(relative))
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("unsafe export path")
	}
	// Validate before creating descendants; MkdirAll would otherwise follow an
	// existing junction and create directories outside the managed repository.
	if err = managedDirectory(e.home, filepath.Dir(target)); err != nil {
		return err
	}
	if info, xerr := os.Lstat(target); xerr == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("symlink output is not allowed")
	}
	// A crash can leave a temporary file after its fsync and before replacement.
	// The daemon's single-instance lock and engine mutex mean none is live here.
	entries, err := os.ReadDir(filepath.Dir(target))
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 && strings.HasPrefix(entry.Name(), ".docsync-") && strings.HasSuffix(entry.Name(), ".tmp") {
			if err = os.Remove(filepath.Join(filepath.Dir(target), entry.Name())); err != nil {
				return err
			}
		}
	}
	if existing, xerr := os.ReadFile(target); xerr == nil && bytes.Equal(existing, data) {
		return nil
	}
	temp, err := os.CreateTemp(filepath.Dir(target), ".docsync-*.tmp")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if _, err = temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err = temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err = temp.Close(); err != nil {
		return err
	}
	if e.beforeReplace != nil {
		if err = e.beforeReplace(target); err != nil {
			return err
		}
	}
	// Go's Windows Rename uses MoveFileEx(REPLACE_EXISTING). A failed replacement
	// leaves the previous document intact; DB-driven reconciliation repairs it.
	if err = os.Rename(tempName, target); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(target))
}

func managedDirectory(home, target string) error {
	rel, err := filepath.Rel(home, target)
	if err != nil || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("unsafe managed directory")
	}
	current := home
	for _, part := range strings.Split(rel, string(os.PathSeparator)) {
		if part == "." {
			continue
		}
		current = filepath.Join(current, part)
		info, xerr := os.Lstat(current)
		if os.IsNotExist(xerr) {
			if xerr = os.Mkdir(current, 0700); xerr != nil {
				return xerr
			}
			continue
		}
		if xerr != nil {
			return xerr
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("managed path must be an ordinary directory: %s", current)
		}
	}
	return nil
}
