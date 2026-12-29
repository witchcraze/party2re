package runhost_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/battletest"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
)

type failingRunCharacters struct {
	runhost.Characters
	failID  string
	failErr error
}

func (f *failingRunCharacters) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	if f.failErr != nil && id == f.failID {
		return corecharacter.Character{}, f.failErr
	}
	return f.Characters.FindByIDForUpdate(ctx, id)
}

func newDeletedTimeoutService(t *testing.T, chars runhost.Characters, clock *sysClock, penalty *recordingPenalty) (*runhost.Service[sysRun, *sysRun], *database.RunRepository[sysRun, *sysRun], map[string]bool) {
	t.Helper()
	db := database.OpenTestDB(t)
	dbChars, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	store, err := database.NewRunRepository[sysRun](db)
	if err != nil {
		t.Fatal(err)
	}
	invs, err := database.NewInventoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	equips, err := database.NewEquipmentRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	customs, err := database.NewCustomSkillRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	depots, err := database.NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	history, err := database.NewCharacterJobRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	tx := database.NewTransactionProvider(db)
	runner, err := economy.NewService(dbChars, invs, economy.WithTransactionProvider(tx))
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := battle.NewService(
		battletest.WithStubs(),
		battle.WithCharacterRepository(dbChars),
		battle.WithCustomSkillRepository(customs),
		battle.WithInventoryRepository(invs),
		battle.WithDepotRepository(depots),
		battle.WithEquipmentRepository(equips),
		battle.WithJobHistoryRepository(history),
		battle.WithTransactionProvider(tx),
		battle.WithTransactionRunner(runner),
	)
	if err != nil {
		t.Fatal(err)
	}
	var retain atomic.Bool
	retain.Store(true)
	owned := map[string]bool{}
	wrappedStore := lossyStore{Store: store, lose: &atomic.Bool{}, failSave: &atomic.Bool{}, failRecoveryReceipt: &atomic.Bool{}, failReceipt: &atomic.Bool{}, saved: &atomic.Pointer[sysRun]{}, owned: owned}
	room := sysRoom{capacity: 4, retain: &retain}
	svc, err := runhost.NewService[sysRun](runhost.Config[sysRun]{CombatRoom: runhost.PlainRoom[sysRun]{}, ObserveRoom: runhost.ObserveNothing[sysRun],
		Common: runhosttest.WithStubs(runhost.Common{
			Characters:  chars,
			Inventories: invs,
			Builder:     adapter,
			Settler:     adapter,
			Jobs:        struct{ job.DefinitionProvider }{},
			Penalty:     penalty,
			Clock:       clock,
			ExitEffects: func(context.Context, string) (*runhost.DeliveryOutcome, error) { return nil, nil },
		}),
		Kind:       "timeout-deleted-char-test",
		MaxMembers: 4,
		Store:      wrappedStore,
		Room:       room,
		SystemRoom: room,
	})
	if err != nil {
		t.Fatal(err)
	}
	return svc, store, owned
}

func TestRunHostTimeout_SkipsDeletedCharacterInSweepAndRecovery(t *testing.T) {
	ctx := t.Context()
	db := database.OpenTestDB(t)
	chars, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	clock := &sysClock{}
	t0 := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	clock.nanos.Store(t0.UnixNano())
	penalty := &recordingPenalty{}
	svc, store, owned := newDeletedTimeoutService(t, chars, clock, penalty)

	// Subcase 1: character deleted before idle sweep (covers timeoutIdle + timeout + recoverTimeout).
	c1, err := database.CreateTestCharacterWithFunds(ctx, db, "del1-"+id.New()[:6], 0)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, c1)
	c2, err := database.CreateTestCharacterWithFunds(ctx, db, "alv1-"+id.New()[:6], 0)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, c2)
	runID1, err := svc.Open(ctx, "slot-"+id.New(), runhost.Admission{StageID: "king-test", Speed: 12}, nil)
	if err != nil {
		t.Fatal(err)
	}
	owned[runID1] = true
	for _, c := range []corecharacter.Character{c1, c2} {
		if _, err := svc.Join(ctx, c.PlayerID, c.ID, runID1, "join-"+c.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := chars.Delete(ctx, c1.ID); err != nil {
		t.Fatalf("delete c1: %v", err)
	}

	// Subcase 2: character deleted after timeout committed, before recoverTimeout retries.
	c3, err := database.CreateTestCharacterWithFunds(ctx, db, "del2-"+id.New()[:6], 0)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, c3)
	c4, err := database.CreateTestCharacterWithFunds(ctx, db, "alv2-"+id.New()[:6], 0)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, c4)
	runID2, err := svc.Open(ctx, "slot-"+id.New(), runhost.Admission{StageID: "king-test", Speed: 12}, nil)
	if err != nil {
		t.Fatal(err)
	}
	owned[runID2] = true
	for _, c := range []corecharacter.Character{c3, c4} {
		if _, err := svc.Join(ctx, c.PlayerID, c.ID, runID2, "join-"+c.ID); err != nil {
			t.Fatal(err)
		}
	}

	// Inject a transient penalty failure on c4 so runID2 commits TimedOut=true and waits for recoverTimeout.
	errTransient := errors.New("valkey busy")
	penalty.failActor = c4.ID
	penalty.failErr = errTransient

	clock.nanos.Store(t0.Add(31 * time.Minute).UnixNano())
	if err := svc.SweepIdle(ctx); !errors.Is(err, errTransient) {
		t.Fatalf("first SweepIdle err=%v, want %v", err, errTransient)
	}

	// runID1 already completed timeout and was disposed despite c1 being deleted.
	r1, err := store.FindRun(ctx, runID1)
	if err != nil || r1 != nil {
		t.Fatalf("runID1 after sweep = %+v, err=%v, want nil (disposed)", r1, err)
	}
	// runID2 committed TimedOut=true and is still awaiting recoverTimeout.
	r2Pending, err := store.FindRun(ctx, runID2)
	if err != nil || r2Pending == nil || !r2Pending.TimedOut {
		t.Fatalf("runID2 pending recovery = %+v, err=%v, want TimedOut=true", r2Pending, err)
	}
	gotC2, err := chars.FindByID(ctx, c2.ID)
	if err != nil || !gotC2.PendingWake {
		t.Fatalf("c2 PendingWake=%v err=%v, want true", gotC2.PendingWake, err)
	}
	if len(penalty.calls[c2.ID]) != 1 {
		t.Fatalf("c2 penalty calls=%v, want 1", penalty.calls[c2.ID])
	}
	if len(penalty.calls[c1.ID]) != 0 {
		t.Fatalf("deleted c1 penalty calls=%v, want 0", penalty.calls[c1.ID])
	}

	// Delete c3 before retry so recoverTimeout must skip c3 and finish c4.
	if err := chars.Delete(ctx, c3.ID); err != nil {
		t.Fatalf("delete c3: %v", err)
	}
	penalty.failErr = nil
	if err := svc.SweepIdle(ctx); err != nil {
		t.Fatalf("retry SweepIdle err=%v", err)
	}

	r2, err := store.FindRun(ctx, runID2)
	if err != nil || r2 != nil {
		t.Fatalf("runID2 after retry = %+v, err=%v, want nil (disposed)", r2, err)
	}
	gotC4, err := chars.FindByID(ctx, c4.ID)
	if err != nil || !gotC4.PendingWake {
		t.Fatalf("c4 PendingWake=%v err=%v, want true", gotC4.PendingWake, err)
	}
	if len(penalty.calls[c4.ID]) != 1 {
		t.Fatalf("c4 penalty calls=%v, want 1", penalty.calls[c4.ID])
	}
	// Verify deleted characters leave no orphaned run_enrollments rows that would block RetireDisposedRuns.
	for _, cid := range []string{c1.ID, c3.ID} {
		var count int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM run_enrollments WHERE character_id = ?`, cid).Scan(&count); err != nil {
			t.Fatalf("count run_enrollments for %s: %v", cid, err)
		}
		if count != 0 {
			t.Fatalf("deleted character %s still has %d run_enrollments rows, want 0", cid, count)
		}
	}
}

func TestRunHostTimeout_SkipsDeletedWatcherInDisposeAndTimeout(t *testing.T) {
	ctx := t.Context()
	db := database.OpenTestDB(t)
	chars, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	clock := &sysClock{}
	t0 := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	clock.nanos.Store(t0.UnixNano())
	penalty := &recordingPenalty{}
	svc, store, owned := newDeletedTimeoutService(t, chars, clock, penalty)

	// Subcase 1: retained empty run (disposeIdle) with a deleted puppet watcher.
	w1, err := database.CreateTestCharacterWithFunds(ctx, db, "wdel1-"+id.New()[:6], 0)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, w1)
	runID1, err := svc.Open(ctx, "slot-"+id.New(), runhost.Admission{StageID: "king-test", Speed: 12}, nil)
	if err != nil {
		t.Fatal(err)
	}
	owned[runID1] = true
	if _, err := svc.Join(ctx, w1.PlayerID, w1.ID, runID1, "join-"+w1.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.WithRunForUpdate(ctx, runID1, false, func(ctx context.Context) error {
		run, err := store.FindRun(ctx, runID1)
		if err != nil || run == nil {
			return err
		}
		v := run.Version
		run.Version++
		run.Roster = nil
		run.Retained = true
		p := run.Recipients[w1.ID]
		p.Disposition = "puppet"
		run.Recipients[w1.ID] = p
		return store.SaveRun(ctx, *run, v)
	}); err != nil {
		t.Fatal(err)
	}
	if err := chars.Delete(ctx, w1.ID); err != nil {
		t.Fatalf("delete w1: %v", err)
	}

	// Subcase 2: occupied run (timeoutIdle) with a surviving roster member and a deleted puppet watcher.
	w2, err := database.CreateTestCharacterWithFunds(ctx, db, "wdel2-"+id.New()[:6], 0)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, w2)
	alive, err := database.CreateTestCharacterWithFunds(ctx, db, "walv2-"+id.New()[:6], 0)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, alive)
	runID2, err := svc.Open(ctx, "slot-"+id.New(), runhost.Admission{StageID: "king-test", Speed: 12}, nil)
	if err != nil {
		t.Fatal(err)
	}
	owned[runID2] = true
	for _, c := range []corecharacter.Character{w2, alive} {
		if _, err := svc.Join(ctx, c.PlayerID, c.ID, runID2, "join-"+c.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.WithRunForUpdate(ctx, runID2, false, func(ctx context.Context) error {
		run, err := store.FindRun(ctx, runID2)
		if err != nil || run == nil {
			return err
		}
		v := run.Version
		run.Version++
		run.Roster = []string{alive.ID}
		p := run.Recipients[w2.ID]
		p.Disposition = "puppet"
		run.Recipients[w2.ID] = p
		return store.SaveRun(ctx, *run, v)
	}); err != nil {
		t.Fatal(err)
	}
	if err := chars.Delete(ctx, w2.ID); err != nil {
		t.Fatalf("delete w2: %v", err)
	}

	clock.nanos.Store(t0.Add(31 * time.Minute).UnixNano())
	if err := svc.SweepIdle(ctx); err != nil {
		t.Fatalf("SweepIdle with deleted watchers: %v", err)
	}

	for _, runID := range []string{runID1, runID2} {
		r, err := store.FindRun(ctx, runID)
		if err != nil || r != nil {
			t.Fatalf("run %s after sweep = %+v, err=%v, want nil (disposed)", runID, r, err)
		}
	}
	gotAlive, err := chars.FindByID(ctx, alive.ID)
	if err != nil || !gotAlive.PendingWake {
		t.Fatalf("alive PendingWake=%v err=%v, want true", gotAlive.PendingWake, err)
	}
}

func TestRunHostTimeout_FailsOnUnexpectedCharRepoError(t *testing.T) {
	ctx := t.Context()
	db := database.OpenTestDB(t)
	dbChars, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	chars := &failingRunCharacters{Characters: dbChars}
	clock := &sysClock{}
	t0 := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	clock.nanos.Store(t0.UnixNano())
	penalty := &recordingPenalty{}
	svc, store, owned := newDeletedTimeoutService(t, chars, clock, penalty)

	c1, err := database.CreateTestCharacterWithFunds(ctx, db, "err1-"+id.New()[:6], 0)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, c1)
	c2, err := database.CreateTestCharacterWithFunds(ctx, db, "err2-"+id.New()[:6], 0)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, c2)
	runID, err := svc.Open(ctx, "slot-"+id.New(), runhost.Admission{StageID: "king-test", Speed: 12}, nil)
	if err != nil {
		t.Fatal(err)
	}
	owned[runID] = true
	for _, c := range []corecharacter.Character{c1, c2} {
		if _, err := svc.Join(ctx, c.PlayerID, c.ID, runID, "join-"+c.ID); err != nil {
			t.Fatal(err)
		}
	}

	wantErr := errors.New("db lock timeout")
	chars.failID = c1.ID
	chars.failErr = wantErr

	clock.nanos.Store(t0.Add(31 * time.Minute).UnixNano())
	if err := svc.SweepIdle(ctx); !errors.Is(err, wantErr) {
		t.Fatalf("SweepIdle err=%v, want %v", err, wantErr)
	}

	// Transaction rolled back: run is not timed out and c2 was not modified.
	r, err := store.FindRun(ctx, runID)
	if err != nil || r == nil || r.TimedOut || len(r.Roster) != 2 {
		t.Fatalf("run after failed sweep = %+v, err=%v", r, err)
	}
	gotC2, err := dbChars.FindByID(ctx, c2.ID)
	if err != nil || gotC2.PendingWake {
		t.Fatalf("c2 PendingWake=%v err=%v, want false", gotC2.PendingWake, err)
	}
}
