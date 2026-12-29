package database

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/replay"
)

func TestDropReplaySceneActorIDMigrationIsIdempotentAndPreservesReadability(t *testing.T) {
	db := OpenTestDB(t)
	db.SetMaxOpenConns(1)
	ctx := context.Background()

	source, err := os.ReadFile(filepath.Join("..", "..", "migrations", "198_drop_replay_scene_actor_id.sql"))
	if err != nil {
		t.Fatal(err)
	}

	c, err := CreateTestCharacterWithFunds(ctx, db, id.New()[:8], 0)
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, c)

	run1 := "mig-run1-" + id.New()
	run2 := "mig-run2-" + id.New()
	copy1 := "mig-copy1-" + id.New()
	copy2 := "mig-copy2-" + id.New()
	t.Cleanup(func() {
		for _, q := range []struct {
			sql string
			arg string
		}{
			{`DELETE FROM replay_latest_slots WHERE recipient_id = ?`, c.ID},
			{`DELETE FROM replay_archive_copies WHERE id = ?`, copy1},
			{`DELETE FROM replay_archive_copies WHERE id = ?`, copy2},
		} {
			if _, err := db.ExecContext(context.Background(), q.sql, q.arg); err != nil {
				t.Error(err)
			}
		}
	})

	scene1, err := replay.EncodeScene(replay.Scene{Version: replay.SceneVersion, Title: "published-scene"})
	if err != nil {
		t.Fatal(err)
	}
	scene2, err := replay.EncodeScene(replay.Scene{Version: replay.SceneVersion, Title: "pending-scene"})
	if err != nil {
		t.Fatal(err)
	}

	// Connection-local shadows isolate DDL from other test packages while reusing real copy/slot tables.
	for _, stmt := range []string{
		`CREATE TEMPORARY TABLE replay_scenes (
			run_id VARCHAR(64) NOT NULL,
			seq INT NOT NULL,
			command_id VARBINARY(128) NOT NULL,
			actor_id VARCHAR(64) NOT NULL,
			scene_json MEDIUMTEXT CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
			PRIMARY KEY (run_id, seq),
			UNIQUE KEY uq_replay_scene_command (run_id, command_id)
		) ENGINE=InnoDB`,
		`CREATE TEMPORARY TABLE schema_migrations (version VARCHAR(255) PRIMARY KEY)`,
	} {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := db.ExecContext(ctx,
		`INSERT INTO replay_scenes (run_id, seq, command_id, actor_id, scene_json) VALUES (?, 1, 'c1', 'actor-1', ?), (?, 1, 'c2', 'actor-2', ?)`,
		run1, scene1, run2, scene2); err != nil {
		t.Fatal(err)
	}
	res, err := db.ExecContext(ctx,
		`INSERT INTO replay_archive_copies (id, recipient_id, run_id, command_id, prefix_len, status) VALUES (?, ?, ?, 'exit1', 1, 'published')`,
		copy1, c.ID, run1)
	if err != nil {
		t.Fatal(err)
	}
	copy1Seq, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO replay_latest_slots (recipient_id, copy_id, copy_seq) VALUES (?, ?, ?)`,
		c.ID, copy1, copy1Seq); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO replay_archive_copies (id, recipient_id, run_id, command_id, prefix_len, status) VALUES (?, ?, ?, 'exit2', 1, 'pending')`,
		copy2, c.ID, run2); err != nil {
		t.Fatal(err)
	}

	// Run the migration twice to verify idempotency.
	for attempt := 1; attempt <= 2; attempt++ {
		for _, stmt := range strings.Split(string(source), ";") {
			if strings.TrimSpace(stmt) == "" {
				continue
			}
			if _, err := db.ExecContext(ctx, stmt); err != nil {
				t.Fatalf("migration attempt %d failed on %q: %v", attempt, stmt, err)
			}
		}
	}

	// SELECT * proves actor_id is gone and existing scene rows remain intact.
	rows, err := db.QueryContext(ctx, `SELECT * FROM replay_scenes ORDER BY run_id, seq`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	rowCount := 0
	for rows.Next() {
		var runID, cmdID, sceneJSON string
		var seq int
		if err := rows.Scan(&runID, &seq, &cmdID, &sceneJSON); err != nil {
			t.Fatalf("scan after migration: %v", err)
		}
		rowCount++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if rowCount != 2 {
		t.Fatalf("replay_scenes row count = %d, want 2", rowCount)
	}

	// Existing personal slot and pending copy stay readable and publishable.
	repo, err := NewReplayRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	before, err := repo.FindLatest(ctx, c.ID, 0, 10)
	if err != nil {
		t.Fatalf("FindLatest before publish: %v", err)
	}
	if before.CopyID != copy1 || before.Total != 1 || !before.Pending || len(before.Scenes) != 1 || before.Scenes[0] != scene1 {
		t.Fatalf("before publish = %+v", before)
	}
	if err := repo.PublishPending(ctx, c.ID); err != nil {
		t.Fatalf("PublishPending: %v", err)
	}
	after, err := repo.FindLatest(ctx, c.ID, 0, 10)
	if err != nil {
		t.Fatalf("FindLatest after publish: %v", err)
	}
	if after.CopyID != copy2 || after.Total != 1 || after.Pending || len(after.Scenes) != 1 || after.Scenes[0] != scene2 {
		t.Fatalf("after publish = %+v", after)
	}
}
