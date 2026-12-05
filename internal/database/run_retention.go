package database

import (
	"context"
	"strings"
	"time"
)

// retirable matches a run disposed more than ? microseconds ago that keeps no enrollment.
const retirable = `disposed_at < UTC_TIMESTAMP(6) - INTERVAL ? MICROSECOND AND NOT EXISTS (SELECT 1 FROM run_enrollments e WHERE e.run_id=runs.run_id)`

// claimableEarnings matches a recipient row FindRetainedEarnings could still pay.
const claimableEarnings = `(COALESCE(JSON_EXTRACT(recipient_json,'$.pending.experience'),0)>0 OR COALESCE(JSON_EXTRACT(recipient_json,'$.pending.gold'),0)>0 OR COALESCE(JSON_EXTRACT(recipient_json,'$.pending.crystals'),0)>0)`

// RetireDisposedRuns removes the oldest runs disposed more than retention ago that
// keep no enrollment. One call deletes at most limit receipts; once a batch has none
// left it deletes the batch's recipient rows without claimable earnings or a penalty
// in effect, then the run rows. Surviving recipient rows are deleted by the claim that
// pays them. The tables are shared, so any kind's sweep retires any kind's run.
// Transaction: RunInTx. Lock Order: runs(0, ascending) -> recipients(8).
func (r *RunRepository[R, P]) RetireDisposedRuns(ctx context.Context, retention time.Duration, limit int) error {
	return RunInTx(ctx, r.db, func(ctx context.Context) error {
		e := ExecutorFromContext(ctx, r.db)
		ids, err := r.runIDs(ctx, `SELECT run_id FROM runs WHERE `+retirable+` ORDER BY disposed_at, run_id LIMIT ?`, retention.Microseconds(), limit)
		if err != nil || len(ids) == 0 {
			return err
		}
		// Another sweep may retire a candidate and a start reuse its ID before this lock,
		// so the locking read re-checks the conditions on the row it locks.
		in := "?" + strings.Repeat(",?", len(ids)-1)
		if ids, err = r.runIDs(ctx, `SELECT run_id FROM runs WHERE run_id IN (`+in+`) AND `+retirable+` ORDER BY run_id FOR UPDATE`, append(ids, retention.Microseconds())...); err != nil || len(ids) == 0 {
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
