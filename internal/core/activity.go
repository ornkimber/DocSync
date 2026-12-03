package core

import (
	"context"
	"database/sql"
	"errors"
)

var ErrCollectionNotFound = errors.New("collection not found")

// ClearCompletedActivity removes a collection's finished job logs and runs.
func (e *Engine) ClearCompletedActivity(ctx context.Context, collection string) (int64, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	var exists bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM collections WHERE id=?)", collection).Scan(&exists); err != nil {
		return 0, err
	}
	if !exists {
		return 0, ErrCollectionNotFound
	}
	const finished = `collection_id=? AND finished_at>0 AND NOT EXISTS(
		SELECT 1 FROM jobs WHERE run_id=runs.id AND state IN('pending','running'))`
	if _, err := tx.ExecContext(ctx, "DELETE FROM jobs WHERE run_id IN(SELECT id FROM runs WHERE "+finished+")", collection); err != nil {
		return 0, err
	}
	deleted, err := tx.ExecContext(ctx, "DELETE FROM runs WHERE "+finished, collection)
	if err != nil {
		return 0, err
	}
	count, err := deleted.RowsAffected()
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return count, nil
}

type ActivityPage struct {
	Runs     []RunStatus
	Run      *RunStatus
	Jobs     []JobStatus
	RunCount int
	JobCount int
	Page     int
}

const runColumns = `r.id,r.collection_id,r.trigger,r.state,r.started_at,r.finished_at,
	(SELECT count(*) FROM jobs WHERE run_id=r.id),
	(SELECT count(*) FROM jobs WHERE run_id=r.id AND state IN('succeeded','failed','cancelled')),
	(SELECT count(*) FROM jobs WHERE run_id=r.id AND state='failed')`

func scanRun(row interface{ Scan(...any) error }) (RunStatus, error) {
	var r RunStatus
	var started, finished int64
	err := row.Scan(&r.ID, &r.Collection, &r.Trigger, &r.State, &started, &finished, &r.Total, &r.Completed, &r.Failed)
	r.StartedAt, r.FinishedAt = date(started), date(finished)
	return r, err
}

// Activity reads one page of runs or one page of jobs from the selected run.
func (e *Engine) Activity(ctx context.Context, collection, runID string, page, size int) (ActivityPage, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	size = max(1, min(size, 100))
	var result ActivityPage
	if runID == "" {
		if err := e.db.QueryRowContext(ctx, `SELECT count(*) FROM runs WHERE ?='' OR collection_id=?`, collection, collection).Scan(&result.RunCount); err != nil {
			return result, err
		}
		result.Page = max(1, min(page, (result.RunCount+size-1)/size))
		rows, err := e.db.QueryContext(ctx, `WITH page AS (
			SELECT * FROM runs WHERE ?='' OR collection_id=? ORDER BY started_at DESC,id DESC LIMIT ? OFFSET ?
			) SELECT `+runColumns+` FROM page r ORDER BY r.started_at DESC,r.id DESC`, collection, collection, size, (result.Page-1)*size)
		if err != nil {
			return result, err
		}
		defer rows.Close()
		for rows.Next() {
			run, err := scanRun(rows)
			if err != nil {
				return result, err
			}
			result.Runs = append(result.Runs, run)
		}
		return result, rows.Err()
	}

	run, err := scanRun(e.db.QueryRowContext(ctx, `SELECT `+runColumns+` FROM runs r WHERE r.id=?`, runID))
	if errors.Is(err, sql.ErrNoRows) {
		result.Page = 1
		return result, nil
	}
	if err != nil {
		return result, err
	}
	result.Run, result.JobCount = &run, run.Total
	result.Page = max(1, min(page, (result.JobCount+size-1)/size))
	rows, err := e.db.QueryContext(ctx, `SELECT j.id,COALESCE(d.url,sec.root,''),j.state,j.attempts,
		j.outcome,j.error_code,j.error,j.created_at,j.finished_at,COALESCE(j.section_id,''),j.kind
		FROM jobs j LEFT JOIN documents d ON d.id=j.document_id LEFT JOIN sections sec ON sec.id=j.section_id
		WHERE j.run_id=? ORDER BY j.created_at DESC,j.id DESC LIMIT ? OFFSET ?`, runID, size, (result.Page-1)*size)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var j JobStatus
		var created, finished int64
		if err := rows.Scan(&j.ID, &j.URL, &j.State, &j.Attempts, &j.Outcome, &j.ErrorCode, &j.Error, &created, &finished, &j.SectionID, &j.Kind); err != nil {
			return result, err
		}
		j.CreatedAt, j.FinishedAt = date(created), date(finished)
		result.Jobs = append(result.Jobs, j)
	}
	return result, rows.Err()
}
