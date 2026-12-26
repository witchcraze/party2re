package database

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/replay"
)

var replayRetentionTables = append(runRetentionTables, "players", "character_depots")

func TestRetireDisposedRunsKeepsReachableReplay(t *testing.T) {
	db := CreateTestDatabase(t, replayRetentionTables...)
	runs, err := NewRunRepository[retentionRun](db)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := NewReplayRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	f := retentionFixture{t: t, db: db, repo: runs}
	ctx := context.Background()
	a, err := CreateTestCharacterWithFunds(ctx, db, "replay-a", 0)
	if err != nil {
		t.Fatal(err)
	}
	b, err := CreateTestCharacterWithFunds(ctx, db, "replay-b", 0)
	if err != nil {
		t.Fatal(err)
	}
	stage := func(run, command, recipient string) string {
		t.Helper()
		copyID, err := archive.StageCopy(ctx, run, command, recipient)
		if err != nil || copyID == "" {
			t.Fatalf("stage %s/%s: copy=%q err=%v", run, command, copyID, err)
		}
		return copyID
	}
	publish := func(recipient string) {
		t.Helper()
		if err := archive.PublishPending(ctx, recipient); err != nil {
			t.Fatal(err)
		}
	}
	latest := func(recipient, want string, total int) {
		t.Helper()
		got, err := archive.FindLatest(ctx, recipient, 0, 10)
		if err != nil || got.CopyID != want || got.Total != total || len(got.Scenes) != total || got.Pending {
			t.Fatalf("latest = %+v, err=%v, want copy %s with %d scenes", got, err, want, total)
		}
		first, err := replay.DecodeStoredScene(got.Scenes[0])
		if err != nil || first.Title != "one" {
			t.Fatalf("archived prefix starts with %q, err=%v", first.Title, err)
		}
	}
	for _, run := range []string{"old", "live", "orphan", "shared", "next", "orphan-pending", "ended", "ended-pending"} {
		if err := appendRetentionScene(ctx, archive, run, "one"); err != nil {
			t.Fatal(err)
		}
	}
	f.seed("old", false, hours(25), nil, 1)
	f.seed("live", true, nil, nil, 0)
	f.seed("shared", true, nil, nil, 0)
	f.seed("next", true, nil, nil, 0)
	f.seed("ended", false, hours(0), nil, 1)
	f.seed("ended-pending", false, hours(0), nil, 1)
	old := stage("old", "a", a.ID)
	if err := appendRetentionScene(ctx, archive, "old", "two"); err != nil {
		t.Fatal(err)
	}
	stage("shared", "b1", b.ID)
	shared := stage("shared", "b2", b.ID)
	publish(b.ID)
	// Earlier character deletions could leave a published slot or an unpublished copy without a slot.
	orphanCopy := stage("shared", "deleted-exit", "deleted-with-slot")
	f.exec(`UPDATE replay_archive_copies SET status='published' WHERE id=?`, orphanCopy)
	f.exec(`INSERT INTO replay_latest_slots (recipient_id,copy_id,copy_seq)
SELECT recipient_id,id,seq FROM replay_archive_copies WHERE id=?`, orphanCopy)
	stage("orphan-pending", "deleted-exit", "deleted-pending-only")
	c, err := CreateTestCharacterWithFunds(ctx, db, "replay-c", 0)
	if err != nil {
		t.Fatal(err)
	}
	endedPending := stage("ended-pending", "c-exit", c.ID)
	f.retire(100)

	if n := f.count(`SELECT COUNT(*) FROM run_receipts WHERE run_id='old'`) + f.count(`SELECT COUNT(*) FROM runs WHERE run_id='old'`); n != 0 {
		t.Fatalf("retired run and receipt left %d rows", n)
	}
	if got, err := archive.FindLatest(ctx, a.ID, 0, 10); err != nil || !got.Pending || got.CopyID != "" {
		t.Fatalf("durable pending copy after retirement = %+v, %v", got, err)
	}
	publish(a.ID)
	latest(a.ID, old, 1)
	latest(b.ID, shared, 1)
	if n := f.count(`SELECT COUNT(*) FROM replay_scenes WHERE run_id IN ('orphan','orphan-pending')`) +
		f.count(`SELECT COUNT(*) FROM replay_scene_sources WHERE run_id IN ('orphan','orphan-pending')`); n != 0 {
		t.Fatalf("orphan sources and scenes left %d rows", n)
	}
	if n := f.count(`SELECT COUNT(*) FROM replay_latest_slots WHERE recipient_id='deleted-with-slot'`) +
		f.count(`SELECT COUNT(*) FROM replay_archive_copies WHERE recipient_id IN ('deleted-with-slot','deleted-pending-only')`); n != 0 {
		t.Fatalf("earlier character deletions left %d references", n)
	}
	if n := f.count(`SELECT COUNT(*) FROM replay_scenes WHERE run_id='live'`); n != 1 {
		t.Fatalf("live source has %d scenes, want 1", n)
	}

	// An ended run keeps its receipts for retries, but only scenes a copy still needs.
	if n := f.count(`SELECT COUNT(*) FROM runs WHERE run_id LIKE 'ended%'`) + f.count(`SELECT COUNT(*) FROM run_receipts WHERE run_id LIKE 'ended%'`); n != 4 {
		t.Fatalf("ended runs kept %d rows, want 4", n)
	}
	if n := f.count(`SELECT COUNT(*) FROM replay_scenes WHERE run_id='ended'`) + f.count(`SELECT COUNT(*) FROM replay_scene_sources WHERE run_id='ended'`); n != 0 {
		t.Fatalf("ended run without a copy left %d replay rows", n)
	}
	publish(c.ID)
	latest(c.ID, endedPending, 1)

	if err := appendRetentionScene(ctx, archive, "shared", "two"); err != nil {
		t.Fatal(err)
	}
	aShared := stage("shared", "a-shared", a.ID)
	if err := appendRetentionScene(ctx, archive, "shared", "three"); err != nil {
		t.Fatal(err)
	}
	publish(a.ID)
	f.exec(`UPDATE runs SET state_json=NULL, disposed_at=UTC_TIMESTAMP(6) WHERE run_id='shared'`)
	// Each ended source keeps only the longest prefix still needed.
	sharedScenes := func(want int) {
		t.Helper()
		f.retire(100)
		if n := f.count(`SELECT COUNT(*) FROM replay_scenes WHERE run_id='shared'`); n != want {
			t.Fatalf("shared source has %d scenes, want %d", n, want)
		}
	}
	sharedScenes(2)
	latest(a.ID, aShared, 2)
	latest(b.ID, shared, 1)
	next := stage("next", "a-next", a.ID)
	publish(a.ID)
	sharedScenes(1)
	latest(a.ID, next, 1)
	latest(b.ID, shared, 1)
	if n := f.count(`SELECT COUNT(*) FROM replay_archive_copies WHERE run_id='shared'`); n != 1 {
		t.Fatalf("shared copy count = %d, want only latest", n)
	}
	if n := f.count(`SELECT COUNT(*) FROM replay_archive_copies WHERE run_id='old'`) +
		f.count(`SELECT COUNT(*) FROM replay_scene_sources WHERE run_id='old'`) +
		f.count(`SELECT COUNT(*) FROM replay_scenes WHERE run_id='old'`); n != 0 {
		t.Fatalf("replaced archive left %d rows", n)
	}
}

func TestReplayRetentionConcurrentExitAndPublication(t *testing.T) {
	db := CreateTestDatabase(t, replayRetentionTables...)
	runs, err := NewRunRepository[retentionRun](db)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := NewReplayRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	f := retentionFixture{t: t, db: db, repo: runs}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rec, err := CreateTestCharacterWithFunds(ctx, db, "replay-race", 0)
	if err != nil {
		t.Fatal(err)
	}
	cfg := GetStressConfig()
	if result := RunConcurrentStressTest(t, cfg, func(worker, op int) error {
		if worker%2 == 0 {
			return runs.RetireDisposedRuns(ctx, 24*time.Hour, 10)
		}
		run := fmt.Sprintf("race-%d-%d", worker, op)
		if err := runs.WithRunForUpdate(ctx, run, true, func(ctx context.Context) error {
			if err := appendRetentionScene(ctx, archive, run, "one"); err != nil {
				return err
			}
			if copyID, err := archive.StageCopy(ctx, run, "exit", rec.ID); err != nil || copyID == "" {
				return fmt.Errorf("stage %s: copy=%q err=%v", run, copyID, err)
			}
			_, err := ExecutorFromContext(ctx, db).ExecContext(ctx, `UPDATE runs SET disposed_at=UTC_TIMESTAMP(6) - INTERVAL 25 HOUR WHERE run_id=?`, run)
			return err
		}); err != nil {
			return err
		}
		if err := archive.PublishPending(ctx, rec.ID); err != nil {
			return err
		}
		got, err := archive.FindLatest(ctx, rec.ID, 0, 10)
		if err != nil || got.Total != 1 || len(got.Scenes) != 1 {
			return fmt.Errorf("latest = %+v, err=%v", got, err)
		}
		return nil
	}); result.Failures != 0 {
		t.Fatalf("exit/publication failures = %d", result.Failures)
	}
	f.retire(cfg.Workers * cfg.OpsPerWorker)
	if copies := f.count(`SELECT COUNT(*) FROM replay_archive_copies`); copies != 1 {
		t.Fatalf("copies after sweep = %d, want 1", copies)
	}
	if sources := f.count(`SELECT COUNT(*) FROM replay_scene_sources`); sources != 1 {
		t.Fatalf("sources after sweep = %d, want 1", sources)
	}
}

func appendRetentionScene(ctx context.Context, archive *ReplayRepository, run, command string) error {
	raw, err := replay.EncodeScene(replay.Scene{Version: replay.SceneVersion, Title: command})
	if err != nil {
		return err
	}
	if appended, err := archive.AppendScene(ctx, run, command, "actor", raw, replay.MaxSourceScenes); err != nil || !appended {
		return fmt.Errorf("append %s/%s: appended=%v err=%v", run, command, appended, err)
	}
	return nil
}
