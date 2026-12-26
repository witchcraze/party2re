package database

import (
	"context"
	"database/sql"
	"errors"
)

const replayCopyInSlot = `EXISTS (SELECT 1 FROM replay_latest_slots l WHERE l.recipient_id=c.recipient_id AND l.copy_id=c.id)`

// neededReplayScenes is the longest prefix a reachable copy of source s holds, or -1 without one.
const neededReplayScenes = `COALESCE((SELECT MAX(c.prefix_len) FROM replay_archive_copies c WHERE c.run_id=s.run_id
                AND (c.status='pending' OR ` + replayCopyInSlot + `)), -1)`

// unusedReplayScenes matches sources with scenes no live run can extend and no reader can reach. A
// disposed run keeps its row for receipts, which do not need them.
const unusedReplayScenes = `NOT EXISTS (SELECT 1 FROM runs r WHERE r.run_id=s.run_id AND r.state_json IS NOT NULL)
AND s.scene_count > ` + neededReplayScenes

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

	ids, err := r.runIDs(ctx, `SELECT s.run_id FROM replay_scene_sources s WHERE `+unusedReplayScenes+` ORDER BY s.run_id LIMIT ?`, limit)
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
			var needed int
			err = e.QueryRowContext(ctx, `SELECT `+unusedReplayScenes+`, `+neededReplayScenes+` FROM replay_scene_sources s WHERE s.run_id=?`, runID).Scan(&unused, &needed)
			if err != nil || !unused {
				return err
			}
			if _, err := e.ExecContext(ctx, `DELETE FROM replay_scenes WHERE run_id=? AND seq>?`, runID, needed); err != nil {
				return err
			}
			if needed > 0 {
				_, err = e.ExecContext(ctx, `UPDATE replay_scene_sources SET scene_count=? WHERE run_id=?`, needed, runID)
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
