package database

import (
	"context"
	"database/sql"
	"errors"
)

const replayCopyInSlot = `EXISTS (SELECT 1 FROM replay_latest_slots l WHERE l.recipient_id=c.recipient_id AND l.copy_id=c.id)`

// unusedReplaySource matches scenes no live run can extend and no reader can reach. A disposed run
// keeps its row for receipts, which do not need them.
const unusedReplaySource = `NOT EXISTS (SELECT 1 FROM runs r WHERE r.run_id=s.run_id AND r.state_json IS NOT NULL)
AND NOT EXISTS (SELECT 1 FROM replay_archive_copies c WHERE c.run_id=s.run_id
                AND (c.status='pending' OR ` + replayCopyInSlot + `))`

func (r *RunRepository[R, P]) retireReplay(ctx context.Context, limit int) error {
	e := ExecutorFromContext(ctx, r.db)
	// IDs of previously deleted characters are never reused.
	slots, err := r.runIDs(ctx, `SELECT l.recipient_id FROM replay_latest_slots l
WHERE NOT EXISTS (SELECT 1 FROM characters u WHERE u.id=l.recipient_id) ORDER BY l.recipient_id LIMIT ?`, limit)
	if err != nil {
		return err
	}
	for _, recipient := range slots {
		if _, err := e.ExecContext(ctx, `DELETE FROM replay_latest_slots WHERE recipient_id=?`, recipient); err != nil {
			return err
		}
	}
	// Read status and slot from one snapshot. A non-pending copy outside its slot cannot become reachable again.
	copies, err := r.runIDs(ctx, `SELECT c.id FROM replay_archive_copies c
WHERE NOT EXISTS (SELECT 1 FROM characters u WHERE u.id=c.recipient_id)
   OR (c.status<>'pending' AND NOT `+replayCopyInSlot+` AND NOT EXISTS (SELECT 1 FROM runs r WHERE r.run_id=c.run_id AND r.state_json IS NOT NULL))
ORDER BY c.seq LIMIT ?`, limit)
	if err != nil {
		return err
	}
	for _, copyID := range copies {
		if _, err := e.ExecContext(ctx, `DELETE FROM replay_archive_copies WHERE id=?`, copyID); err != nil {
			return err
		}
	}

	ids, err := r.runIDs(ctx, `SELECT s.run_id FROM replay_scene_sources s WHERE `+unusedReplaySource+` ORDER BY s.run_id LIMIT ?`, limit)
	if err != nil {
		return err
	}
	// Commit complete sources individually so a sweep deadline leaves completed reclamation in place.
	for _, runID := range ids {
		if err := RunInTx(ctx, r.db, func(ctx context.Context) error {
			e := ExecutorFromContext(ctx, r.db)
			var locked string
			err := e.QueryRowContext(ctx, `SELECT run_id FROM replay_scene_sources WHERE run_id=? FOR UPDATE`, runID).Scan(&locked)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			// StageCopy takes the same source lock. Recheck reachability after waiting for it.
			var unused bool
			err = e.QueryRowContext(ctx, `SELECT `+unusedReplaySource+` FROM replay_scene_sources s WHERE s.run_id=?`, runID).Scan(&unused)
			if err != nil || !unused {
				return err
			}
			if _, err := e.ExecContext(ctx, `DELETE FROM replay_scenes WHERE run_id=?`, runID); err != nil {
				return err
			}
			_, err = e.ExecContext(ctx, `DELETE FROM replay_scene_sources WHERE run_id=?`, runID)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}
