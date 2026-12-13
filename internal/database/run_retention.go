package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/runhost"
)

// retirable matches an empty coordination row or disposed run past retention with no enrollment.
const retirable = `state_json IS NULL AND disposed_at < UTC_TIMESTAMP(6) - INTERVAL ? MICROSECOND AND NOT EXISTS (SELECT 1 FROM run_enrollments e WHERE e.run_id=runs.run_id)`

// claimableEarnings matches a recipient row FindRetainedEarnings could still pay.
const claimableEarnings = `(COALESCE(JSON_EXTRACT(recipient_json,'$.pending.experience'),0)>0 OR COALESCE(JSON_EXTRACT(recipient_json,'$.pending.gold'),0)>0 OR COALESCE(JSON_EXTRACT(recipient_json,'$.pending.crystals'),0)>0)`

// RetireDisposedRuns removes the oldest empty coordination rows and runs disposed
// more than retention ago that keep no enrollment. One call deletes at most limit
// receipts; once a batch has none left it deletes the batch's recipient rows without
// claimable earnings or a penalty in effect, then the run rows. Surviving recipient
// rows are deleted by the claim that pays them. The tables are shared, so any kind's
// sweep retires any kind's run and prunes retired Replay data.
// Transaction: RunInTx for runs, then separate Replay cleanup. Lock Order: runs(0, ascending) -> recipients(8).
func (r *RunRepository[R, P]) RetireDisposedRuns(ctx context.Context, retention time.Duration, limit int) error {
	if err := r.retireRunRows(ctx, retention, limit); err != nil {
		return err
	}
	return r.retireReplay(ctx, limit)
}

func (r *RunRepository[R, P]) retireRunRows(ctx context.Context, retention time.Duration, limit int) error {
	return RunInTx(ctx, r.db, func(ctx context.Context) error {
		e := ExecutorFromContext(ctx, r.db)
		ids, err := r.runIDs(ctx, `SELECT run_id FROM runs WHERE `+retirable+` ORDER BY disposed_at, run_id LIMIT ?`, retention.Microseconds(), limit)
		if err != nil || len(ids) == 0 {
			return err
		}
		// Recheck reused IDs under lock and force the same primary-index order as deletion.
		in := "?" + strings.Repeat(",?", len(ids)-1)
		if ids, err = r.runIDs(ctx, `SELECT run_id FROM runs FORCE INDEX (PRIMARY) WHERE run_id IN (`+in+`) AND `+retirable+` ORDER BY run_id FOR UPDATE`, append(ids, retention.Microseconds())...); err != nil || len(ids) == 0 {
			return err
		}
		in = "?" + strings.Repeat(",?", len(ids)-1)
		res, err := e.ExecContext(ctx, `DELETE FROM run_receipts WHERE run_id IN (`+in+`) LIMIT ?`, append(ids, limit)...)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == int64(limit) {
			return err // more receipts may remain; the next tick continues this batch
		}
		// Holding every recipient row makes a racing claim wait, then see the run gone.
		if _, err := r.runIDs(ctx, `SELECT run_id FROM run_recipients WHERE run_id IN (`+in+`) FOR UPDATE`, ids...); err != nil {
			return err
		}
		if _, err := e.ExecContext(ctx, `DELETE FROM run_recipients WHERE run_id IN (`+in+`)
AND (penalty_until IS NULL OR penalty_until <= UTC_TIMESTAMP(6)) AND NOT `+claimableEarnings, ids...); err != nil {
			return err
		}
		_, err = e.ExecContext(ctx, `DELETE FROM runs WHERE run_id IN (`+in+`)`, ids...)
		return err
	})
}

func (r *RunRepository[R, P]) runIDs(ctx context.Context, query string, args ...any) ([]any, error) {
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []any
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

const idleCutoffLayout = "2006-01-02T15:04:05.000000000"

func formatIdleCursor(timedOut bool, activity, runID string) string {
	phase := "0"
	if timedOut {
		phase = "1"
	}
	return phase + "|" + activity + "|" + runID
}

func parseIdleCursor(cursor string) (timedOut bool, activity, runID string, ok bool) {
	phase, rest, found := strings.Cut(cursor, "|")
	if !found || (phase != "0" && phase != "1") {
		return false, "", "", false
	}
	activity, runID, found = strings.Cut(rest, "|")
	if !found {
		return false, "", "", false
	}
	return phase == "1", activity, runID, true
}

// ListIdleCandidates streams up to limit due runs of kind after afterCursor in
// index order without decoding state_json or triggering a filesort.
func (r *RunRepository[R, P]) ListIdleCandidates(ctx context.Context, kind string, cutoff time.Time, afterCursor string, limit int) ([]runhost.IdleCandidate, error) {
	if limit <= 0 {
		return nil, nil
	}
	timedOutCursor, actCursor, idCursor, hasCursor := parseIdleCursor(afterCursor)
	var candidates []runhost.IdleCandidate
	if !hasCursor || timedOutCursor {
		query := `SELECT run_id, COALESCE(last_activity_utc, ''), has_members, retained FROM runs
WHERE run_kind=? AND timed_out=1 AND has_members=1`
		args := []any{kind}
		if hasCursor {
			if actCursor == "" {
				query += ` AND ((last_activity_utc IS NULL AND run_id>?) OR last_activity_utc IS NOT NULL)`
				args = append(args, idCursor)
			} else {
				query += ` AND (last_activity_utc, run_id) > (?, ?)`
				args = append(args, actCursor, idCursor)
			}
		}
		query += ` ORDER BY last_activity_utc, run_id LIMIT ?`
		args = append(args, limit)
		phase1, err := r.scanIdleCandidates(ctx, true, query, args...)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, phase1...)
		if len(candidates) == limit {
			return candidates, nil
		}
	}

	rem := limit - len(candidates)
	query := `SELECT run_id, last_activity_utc, has_members, retained FROM runs
WHERE run_kind=? AND timed_out=0 AND last_activity_utc<? AND (has_members=1 OR retained=1)`
	args := []any{kind, cutoff.UTC().Format(idleCutoffLayout)}
	if hasCursor && !timedOutCursor {
		query += ` AND (last_activity_utc, run_id) > (?, ?)`
		args = append(args, actCursor, idCursor)
	}
	query += ` ORDER BY last_activity_utc, run_id LIMIT ?`
	args = append(args, rem)
	phase0, err := r.scanIdleCandidates(ctx, false, query, args...)
	if err != nil {
		return nil, err
	}
	return append(candidates, phase0...), nil
}

func (r *RunRepository[R, P]) scanIdleCandidates(ctx context.Context, timedOut bool, query string, args ...any) ([]runhost.IdleCandidate, error) {
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []runhost.IdleCandidate
	for rows.Next() {
		var c runhost.IdleCandidate
		var activity string
		if err := rows.Scan(&c.ID, &activity, &c.HasMembers, &c.Retained); err != nil {
			return nil, err
		}
		c.Cursor = formatIdleCursor(timedOut, activity, c.ID)
		out = append(out, c)
	}
	return out, rows.Err()
}

// WithSoloStartForUpdate locks the existing run for startKey (including a
// pre-migration row whose run_id equals startKey with NULL start_key), or
// creates a new coordination row (newRunID, startKey) so concurrent starts
// with the same key serialize on uq_runs_start_key and share the winner's run ID.
// Transaction: RunInTx. Lock Order: runs(0) -> callback assets(2+).
func (r *RunRepository[R, P]) WithSoloStartForUpdate(ctx context.Context, startKey, newRunID string, fn func(context.Context, string) error) error {
	if TxFromContext(ctx) != nil {
		return fmt.Errorf("run coordination must precede ambient asset locks")
	}
	return RunInTx(ctx, r.db, func(ctx context.Context) error {
		e := ExecutorFromContext(ctx, r.db)
		var runID string
		err := e.QueryRowContext(ctx, `SELECT run_id FROM runs WHERE run_id=? AND start_key IS NULL FOR UPDATE`, startKey).Scan(&runID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil {
			return fn(context.WithValue(ctx, runLock{}, runID), runID)
		}
		if _, err := e.ExecContext(ctx, `INSERT INTO runs (run_id,start_key,disposed_at) VALUES (?,?,UTC_TIMESTAMP(6)) ON DUPLICATE KEY UPDATE run_id=run_id`, newRunID, startKey); err != nil {
			return err
		}
		if err := e.QueryRowContext(ctx, `SELECT run_id FROM runs WHERE start_key=? FOR UPDATE`, startKey).Scan(&runID); err != nil {
			return err
		}
		return fn(context.WithValue(ctx, runLock{}, runID), runID)
	})
}

// FindStartKey returns the retained run ID for startKey, falling back to a
// pre-migration solo row whose run_id equals startKey with NULL start_key.
func (r *RunRepository[R, P]) FindStartKey(ctx context.Context, startKey string) (string, error) {
	e := ExecutorFromContext(ctx, r.db)
	var runID string
	err := e.QueryRowContext(ctx, `SELECT run_id FROM runs WHERE start_key=?`, startKey).Scan(&runID)
	if err == nil {
		return runID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	err = e.QueryRowContext(ctx, `SELECT run_id FROM runs WHERE run_id=? AND start_key IS NULL`, startKey).Scan(&runID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return runID, err
}

// IsLobbyTimedOut reports whether the waiting lobby's idle timeout already
// committed on its coordination row.
func (r *RunRepository[R, P]) IsLobbyTimedOut(ctx context.Context, id string) (bool, error) {
	var timedOutAt sql.NullTime
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `SELECT lobby_timed_out_at FROM runs WHERE run_id=?`, id).Scan(&timedOutAt)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return timedOutAt.Valid, nil
}

// MarkLobbyTimedOut records waiting-lobby timeout settlement on the locked
// coordination row and refreshes disposed_at so retention outlives the frozen
// Valkey lobby's retry lifetime.
func (r *RunRepository[R, P]) MarkLobbyTimedOut(ctx context.Context, id string) error {
	if ctx.Value(runLock{}) != id {
		return runhost.ErrConflict
	}
	res, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `UPDATE runs SET lobby_timed_out_at=UTC_TIMESTAMP(6),disposed_at=UTC_TIMESTAMP(6) WHERE run_id=? AND version=0 AND admission_json IS NULL AND lobby_timed_out_at IS NULL`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return runhost.ErrConflict
	}
	return nil
}
