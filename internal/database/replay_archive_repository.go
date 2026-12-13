package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/replay"
)

// ReplayRepository stores Replay scenes and archive copies. Staging locks only the run's source row,
// after the caller's run/character locks. Publication runs after commit and locks the recipient
// character before touching its slot or copies.
type ReplayRepository struct {
	db *sql.DB
}

func NewReplayRepository(db *sql.DB) (*ReplayRepository, error) {
	if db == nil {
		return nil, errors.New("database is nil")
	}
	return &ReplayRepository{db: db}, nil
}

func (r *ReplayRepository) AppendScene(ctx context.Context, runID, commandID, actorID, encoded string, limit int64) (bool, error) {
	appended := false
	err := RunInTx(ctx, r.db, func(txCtx context.Context) error {
		exec := ExecutorFromContext(txCtx, r.db)
		if _, err := exec.ExecContext(txCtx, `INSERT IGNORE INTO replay_scene_sources (run_id) VALUES (?)`, runID); err != nil {
			return err
		}
		total, count, err := r.lockSceneSource(txCtx, runID)
		if err != nil {
			return err
		}
		var seq int
		err = exec.QueryRowContext(txCtx, `SELECT seq FROM replay_scenes WHERE run_id = ? AND command_id = ?`, runID, commandID).Scan(&seq)
		if err == nil || !errors.Is(err, sql.ErrNoRows) {
			return err // duplicate command identity keeps its original scene
		}
		if total > limit {
			return nil
		}
		if _, err := exec.ExecContext(txCtx,
			`INSERT INTO replay_scenes (run_id, seq, command_id, actor_id, scene_json, encoded_bytes) VALUES (?, ?, ?, ?, ?, ?)`,
			runID, count+1, commandID, actorID, encoded, len(encoded)); err != nil {
			return err
		}
		if _, err := exec.ExecContext(txCtx,
			`UPDATE replay_scene_sources SET encoded_bytes = encoded_bytes + ?, scene_count = scene_count + 1 WHERE run_id = ?`,
			len(encoded), runID); err != nil {
			return err
		}
		appended = true
		return nil
	})
	return appended, err
}

func (r *ReplayRepository) StageCopy(ctx context.Context, runID, commandID, recipientID string) (string, error) {
	var copyID string
	err := RunInTx(ctx, r.db, func(txCtx context.Context) error {
		exec := ExecutorFromContext(txCtx, r.db)
		_, count, err := r.lockSceneSource(txCtx, runID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // absent source preserves the previous slot
		}
		if err != nil {
			return err
		}
		err = exec.QueryRowContext(txCtx, `SELECT id FROM replay_archive_copies WHERE run_id = ? AND command_id = ?`, runID, commandID).Scan(&copyID)
		if err == nil || !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if count == 0 {
			return nil // empty source preserves the previous slot
		}
		copyID = id.New()
		_, err = exec.ExecContext(txCtx,
			`INSERT INTO replay_archive_copies (id, recipient_id, run_id, command_id, prefix_len) VALUES (?, ?, ?, ?, ?)`,
			copyID, recipientID, runID, commandID, count)
		return err
	})
	if err != nil {
		return "", err
	}
	return copyID, nil
}

func (r *ReplayRepository) lockSceneSource(ctx context.Context, runID string) (total int64, count int, err error) {
	err = ExecutorFromContext(ctx, r.db).QueryRowContext(ctx,
		`SELECT encoded_bytes, scene_count FROM replay_scene_sources WHERE run_id = ? FOR UPDATE`, runID).Scan(&total, &count)
	return total, count, err
}

func (r *ReplayRepository) PublishPending(ctx context.Context, recipientID string) error {
	var unreadable error
	err := RunInTx(ctx, r.db, func(txCtx context.Context) error {
		exec := ExecutorFromContext(txCtx, r.db)
		unreadable = nil
		// Serialize publication with other publishers and character deletion.
		var recipient string
		err := exec.QueryRowContext(txCtx, `SELECT id FROM characters WHERE id=? FOR UPDATE`, recipientID).Scan(&recipient)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // a delayed publisher must not recreate a deleted character's slot
		}
		if err != nil {
			return err
		}
		var slotSeq int64
		if err := exec.QueryRowContext(txCtx,
			`SELECT COALESCE((SELECT copy_seq FROM replay_latest_slots WHERE recipient_id=?), 0)`, recipientID).Scan(&slotSeq); err != nil {
			return err
		}
		list, err := r.pendingCopies(txCtx, recipientID)
		if err != nil || len(list) == 0 {
			return err
		}
		// Like the original per-exit copy, each copy stands alone: the newest readable copy newer than
		// the slot wins, and newer unreadable copies stay pending without blocking it.
		chosen := -1
		for i := len(list) - 1; i >= 0 && list[i].seq > slotSeq; i-- {
			if err := r.checkPrefix(txCtx, list[i]); err != nil {
				if !errors.Is(err, replay.ErrArchiveSourceUnavailable) {
					return err
				}
				if unreadable == nil {
					unreadable = err
				}
				continue
			}
			chosen = i
			break
		}
		superseded := list
		if chosen >= 0 {
			c := list[chosen]
			if _, err := exec.ExecContext(txCtx,
				`INSERT INTO replay_latest_slots (recipient_id,copy_id,copy_seq) VALUES (?,?,?)
				 ON DUPLICATE KEY UPDATE copy_id=VALUES(copy_id), copy_seq=VALUES(copy_seq)`, recipientID, c.id, c.seq); err != nil {
				return err
			}
			if err := r.setCopyStatus(txCtx, "published", list[chosen:chosen+1]); err != nil {
				return err
			}
			superseded = list[:chosen]
		} else {
			n := 0
			for n < len(list) && list[n].seq <= slotSeq {
				n++
			}
			superseded = list[:n] // late older work never replaces a newer published copy
		}
		return r.setCopyStatus(txCtx, "superseded", superseded)
	})
	if err != nil {
		return err
	}
	return unreadable
}

// checkPrefix verifies that every frozen scene of the copy decodes as a supported version.
func (r *ReplayRepository) checkPrefix(ctx context.Context, p pendingCopy) error {
	scenes, err := r.frames(ctx, p.runID, 0, p.prefixLen)
	if err != nil {
		return fmt.Errorf("copy %s: %w", p.id, err)
	}
	for _, raw := range scenes {
		if _, err := replay.DecodeStoredScene(raw); err != nil {
			return fmt.Errorf("copy %s: %w", p.id, err)
		}
	}
	return nil
}

func (r *ReplayRepository) setCopyStatus(ctx context.Context, status string, copies []pendingCopy) error {
	if len(copies) == 0 {
		return nil
	}
	args := []any{status}
	for _, c := range copies {
		args = append(args, c.id)
	}
	_, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx,
		`UPDATE replay_archive_copies SET status = ? WHERE id IN (?`+strings.Repeat(",?", len(copies)-1)+`)`, args...)
	return err
}

type pendingCopy struct {
	seq       int64
	id, runID string
	prefixLen int
}

// pendingCopies runs under the recipient lock, so a plain read cannot race another publisher.
func (r *ReplayRepository) pendingCopies(ctx context.Context, recipientID string) ([]pendingCopy, error) {
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx,
		`SELECT seq, id, run_id, prefix_len FROM replay_archive_copies
		 WHERE recipient_id = ? AND status = 'pending' ORDER BY seq`, recipientID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []pendingCopy
	for rows.Next() {
		var p pendingCopy
		if err := rows.Scan(&p.seq, &p.id, &p.runID, &p.prefixLen); err != nil {
			return nil, err
		}
		list = append(list, p)
	}
	return list, rows.Err()
}

func (r *ReplayRepository) FindLatest(ctx context.Context, recipientID string, offset, limit int) (replay.StoredArchive, error) {
	exec := ExecutorFromContext(ctx, r.db)
	// Read the slot and frames in one snapshot so reclamation after replacement cannot leave a partial archive.
	rows, err := exec.QueryContext(ctx, `SELECT COALESCE(c.id,''), COALESCE(c.prefix_len,0), f.scene_json,
		EXISTS (SELECT 1 FROM replay_archive_copies p WHERE p.recipient_id=recipient.id
		        AND p.status='pending' AND p.seq>COALESCE(s.copy_seq,0))
		FROM (SELECT ? AS id) recipient
		LEFT JOIN replay_latest_slots s ON s.recipient_id=recipient.id
		LEFT JOIN replay_archive_copies c ON c.id=s.copy_id AND c.recipient_id=s.recipient_id
		LEFT JOIN replay_scenes f ON f.run_id=c.run_id AND f.seq>?
		    AND f.seq<=LEAST(c.prefix_len, LEAST(c.prefix_len, ?) + LEAST(c.prefix_len, ?))
		ORDER BY f.seq`, recipientID, offset, offset, limit)
	if err != nil {
		return replay.StoredArchive{}, err
	}
	defer rows.Close()
	var out replay.StoredArchive
	for rows.Next() {
		var scene sql.NullString
		if err := rows.Scan(&out.CopyID, &out.Total, &scene, &out.Pending); err != nil {
			return replay.StoredArchive{}, err
		}
		if scene.Valid {
			out.Scenes = append(out.Scenes, scene.String)
		}
	}
	if err := rows.Err(); err != nil {
		return replay.StoredArchive{}, err
	}
	if len(out.Scenes) != min(limit, out.Total-min(offset, out.Total)) {
		return replay.StoredArchive{}, replay.ErrArchiveSourceUnavailable
	}
	return out, nil
}

// frames reads the frozen range of a pending copy while publication holds the recipient lock.
func (r *ReplayRepository) frames(ctx context.Context, runID string, from, to int) ([]string, error) {
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx,
		`SELECT scene_json FROM replay_scenes WHERE run_id = ? AND seq > ? AND seq <= ? ORDER BY seq`, runID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var scenes []string
	for rows.Next() {
		var scene string
		if err := rows.Scan(&scene); err != nil {
			return nil, err
		}
		scenes = append(scenes, scene)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(scenes) != to-from {
		return nil, replay.ErrArchiveSourceUnavailable
	}
	return scenes, nil
}
