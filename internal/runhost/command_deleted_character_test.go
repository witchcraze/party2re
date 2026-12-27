package runhost_test

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
)

type cmdFailingCharacters struct {
	runhost.Characters
	failForUpdateID  string
	failForUpdateErr error
	failFindID       string
	failFindErr      error
}

func (f *cmdFailingCharacters) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	if f.failFindErr != nil && id == f.failFindID {
		return corecharacter.Character{}, f.failFindErr
	}
	return f.Characters.FindByID(ctx, id)
}

func (f *cmdFailingCharacters) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	if f.failForUpdateErr != nil && id == f.failForUpdateID {
		return corecharacter.Character{}, f.failForUpdateErr
	}
	return f.Characters.FindByIDForUpdate(ctx, id)
}

func setRunPuppetWatcher(t *testing.T, ctx context.Context, store *database.RunRepository[sysRun, *sysRun], runID, watcherID string) {
	t.Helper()
	if err := store.WithRunForUpdate(ctx, runID, false, func(txCtx context.Context) error {
		run, err := store.FindRun(txCtx, runID)
		if err != nil || run == nil {
			return err
		}
		v := run.Version
		run.Version++
		run.Roster = slices.DeleteFunc(run.Roster, func(id string) bool { return id == watcherID })
		p := run.Recipients[watcherID]
		p.Disposition = "puppet"
		run.Recipients[watcherID] = p
		return store.SaveRun(txCtx, *run, v)
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRunHostCommand_CleanupSkipsDeletedMemberAndWatcher(t *testing.T) {
	ctx := t.Context()
	db := database.OpenTestDB(t)
	chars, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	clock := &sysClock{}
	t0 := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	clock.nanos.Store(t0.UnixNano())
	penalty := &recordingPenalty{}
	svc, store, owned := newDeletedTimeoutService(t, chars, clock, penalty)

	actor, err := database.CreateTestCharacterWithFunds(ctx, db, "cln-act-"+id.New()[:6], 0)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, actor)
	deletedPeer, err := database.CreateTestCharacterWithFunds(ctx, db, "cln-del-"+id.New()[:6], 0)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, deletedPeer)
	deletedWatcher, err := database.CreateTestCharacterWithFunds(ctx, db, "cln-wdel-"+id.New()[:6], 0)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, deletedWatcher)
	aliveWatcher, err := database.CreateTestCharacterWithFunds(ctx, db, "cln-walv-"+id.New()[:6], 0)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, aliveWatcher)

	runID, err := svc.Open(ctx, "slot-"+id.New(), runhost.Admission{StageID: "king-test", Speed: 12}, nil)
	if err != nil {
		t.Fatal(err)
	}
	owned[runID] = true
	for _, c := range []corecharacter.Character{actor, deletedPeer, deletedWatcher, aliveWatcher} {
		if _, err := svc.Join(ctx, c.PlayerID, c.ID, runID, "join-"+c.ID); err != nil {
			t.Fatal(err)
		}
	}
	setRunPuppetWatcher(t, ctx, store, runID, deletedWatcher.ID)
	setRunPuppetWatcher(t, ctx, store, runID, aliveWatcher.ID)

	if err := chars.Delete(ctx, deletedPeer.ID); err != nil {
		t.Fatalf("delete peer: %v", err)
	}
	if err := chars.Delete(ctx, deletedWatcher.ID); err != nil {
		t.Fatalf("delete watcher: %v", err)
	}

	r, err := store.FindRun(ctx, runID)
	if err != nil || r == nil {
		t.Fatalf("find run before cleanup: %+v %v", r, err)
	}

	clock.nanos.Store(t0.Add(31 * time.Minute).UnixNano())
	if _, err := svc.Command(ctx, runhost.Command{
		PlayerID: actor.PlayerID,
		ActorID:  actor.ID,
		RunID:    runID,
		ID:       "cleanup-" + id.New(),
		Version:  r.Version,
		Action:   "cleanup",
	}); err != nil {
		t.Fatalf("cleanup Command failed: %v", err)
	}

	afterRun, err := store.FindRun(ctx, runID)
	if err != nil || afterRun != nil {
		t.Fatalf("run after cleanup = %+v, err=%v, want nil (disposed)", afterRun, err)
	}
	gotActor, err := chars.FindByID(ctx, actor.ID)
	if err != nil || !gotActor.PendingWake {
		t.Fatalf("actor PendingWake=%v err=%v, want true", gotActor.PendingWake, err)
	}
	if len(penalty.calls[actor.ID]) != 1 {
		t.Fatalf("actor penalty calls=%v, want 1", penalty.calls[actor.ID])
	}
	for _, cid := range []string{actor.ID, deletedPeer.ID, deletedWatcher.ID, aliveWatcher.ID} {
		var count int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM run_enrollments WHERE character_id = ?`, cid).Scan(&count); err != nil {
			t.Fatalf("count run_enrollments for %s: %v", cid, err)
		}
		if count != 0 {
			t.Fatalf("character %s still has %d run_enrollments rows, want 0", cid, count)
		}
	}
}

func TestRunHostCommand_ExitSkipsDeletedMemberAndWatcher(t *testing.T) {
	ctx := t.Context()

	t.Run("deleted roster peer", func(t *testing.T) {
		f := newSysFixture(t, 6)
		slot := "test:" + id.New()
		runID := f.open(t, slot)
		actor, deletedPeer := f.character(t), f.character(t)
		if _, err := f.svc.Join(ctx, actor.PlayerID, actor.ID, runID, "join-a"); err != nil {
			t.Fatal(err)
		}
		joined, err := f.svc.Join(ctx, deletedPeer.PlayerID, deletedPeer.ID, runID, "join-b")
		if err != nil {
			t.Fatal(err)
		}
		if err := f.chars.Delete(ctx, deletedPeer.ID); err != nil {
			t.Fatalf("delete peer: %v", err)
		}
		f.clock.nanos.Add(int64(15 * time.Second))
		receipt, err := f.svc.Command(ctx, runhost.Command{
			PlayerID: actor.PlayerID,
			ActorID:  actor.ID,
			RunID:    runID,
			ID:       "exit-" + id.New(),
			Version:  joined.Version,
			Action:   "exit",
		})
		if err != nil {
			t.Fatalf("exit Command with deleted peer failed: %v", err)
		}
		if receipt.Disposition != "exit" {
			t.Fatalf("disposition = %q, want exit", receipt.Disposition)
		}
		r := f.room(t, slot)
		if r == nil || slices.Contains(r.Roster, actor.ID) {
			t.Fatalf("actor still in roster after exit: %+v", r)
		}
		var count int
		if err := f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM run_enrollments WHERE character_id = ?`, actor.ID).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("actor still has %d run_enrollments rows, want 0", count)
		}
	})

	t.Run("deleted puppet watcher on last exit", func(t *testing.T) {
		f := newSysFixture(t, 6)
		f.retain.Store(false)
		store, err := database.NewRunRepository[sysRun](f.db)
		if err != nil {
			t.Fatal(err)
		}
		slot := "test:" + id.New()
		runID := f.open(t, slot)
		actor, watcher := f.character(t), f.character(t)
		if _, err := f.svc.Join(ctx, actor.PlayerID, actor.ID, runID, "join-a"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.svc.Join(ctx, watcher.PlayerID, watcher.ID, runID, "join-w"); err != nil {
			t.Fatal(err)
		}
		setRunPuppetWatcher(t, ctx, store, runID, watcher.ID)
		if err := f.chars.Delete(ctx, watcher.ID); err != nil {
			t.Fatalf("delete watcher: %v", err)
		}

		f.clock.nanos.Add(int64(15 * time.Second))
		receipt, err := f.svc.Command(ctx, runhost.Command{
			PlayerID: actor.PlayerID,
			ActorID:  actor.ID,
			RunID:    runID,
			ID:       "exit-last-" + id.New(),
			Version:  f.version(t, runID),
			Action:   "exit",
		})
		if err != nil {
			t.Fatalf("last exit Command with deleted watcher failed: %v", err)
		}
		if receipt.Disposition != "exit" {
			t.Fatalf("disposition = %q, want exit", receipt.Disposition)
		}
		if r := f.room(t, slot); r != nil {
			t.Fatalf("non-retained run still live after last exit: %+v", r)
		}
	})
}

func openCombatRun(t *testing.T, f *sysFixture, slot string, withEnemy bool) string {
	t.Helper()
	runID, err := f.svc.Open(context.Background(), slot, runhost.Admission{StageID: "king-test", Speed: 12}, func(r *sysRun) {
		r.Round = 1
		if withEnemy {
			r.Enemies = []string{"boss"}
			r.Battle.Actors = append(r.Battle.Actors, corebattle.LifetimeActor{
				Participant: corebattle.Participant{
					ID: "boss", Name: "@Boss", TeamID: "enemies",
					HP: 500, MaxHP: 500, Attack: 1, Defense: 1, Agility: 1,
					Gear: &corebattle.BattleGearStats{},
				},
				NPC: true, Hit: 95, Tension: 1,
			})
		}
	})
	if err != nil || runID == "" {
		t.Fatal(runID, err)
	}
	return runID
}

func TestRunHostCommand_CombatAndStockLevelSkipDeletedMemberAndWatcher(t *testing.T) {
	ctx := t.Context()
	f := newSysFixture(t, 6)
	jobs, err := job.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	f.cfg.Jobs = jobs
	f.restart(t)

	store, err := database.NewRunRepository[sysRun](f.db)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("stock-level", func(t *testing.T) {
		actor, deletedPeer, deletedWatcher := f.character(t), f.character(t), f.character(t)
		actor.Experience = 500
		if err := f.chars.Update(ctx, actor); err != nil {
			t.Fatal(err)
		}

		slot := "test:" + id.New()
		runID := openCombatRun(t, f, slot, false)
		for _, c := range []corecharacter.Character{actor, deletedPeer, deletedWatcher} {
			if _, err := f.svc.Join(ctx, c.PlayerID, c.ID, runID, "join-"+c.ID); err != nil {
				t.Fatal(err)
			}
		}
		setRunPuppetWatcher(t, ctx, store, runID, deletedWatcher.ID)
		if err := f.chars.Delete(ctx, deletedPeer.ID); err != nil {
			t.Fatalf("delete peer: %v", err)
		}
		if err := f.chars.Delete(ctx, deletedWatcher.ID); err != nil {
			t.Fatalf("delete watcher: %v", err)
		}

		f.clock.nanos.Add(int64(15 * time.Second))
		beforeVersion := f.version(t, runID)
		stockReceipt, err := f.svc.Command(ctx, runhost.Command{
			PlayerID: actor.PlayerID,
			ActorID:  actor.ID,
			RunID:    runID,
			ID:       "stock-" + id.New(),
			Version:  beforeVersion,
			Action:   runhost.StockLevelAction,
		})
		if err != nil {
			t.Fatalf("stock-level Command with deleted member/watcher failed: %v", err)
		}
		if stockReceipt.Version != beforeVersion+1 {
			t.Fatalf("stock-level receipt version = %d, want %d", stockReceipt.Version, beforeVersion+1)
		}
		gotActor, err := f.chars.FindByID(ctx, actor.ID)
		if err != nil {
			t.Fatal(err)
		}
		if gotActor.Level <= actor.Level {
			t.Fatalf("actor level after stock-level = %d, want > %d", gotActor.Level, actor.Level)
		}
	})

	t.Run("attack", func(t *testing.T) {
		actor, deletedPeer, deletedWatcher := f.character(t), f.character(t), f.character(t)

		slot := "test:" + id.New()
		runID := openCombatRun(t, f, slot, true)
		for _, c := range []corecharacter.Character{actor, deletedPeer, deletedWatcher} {
			if _, err := f.svc.Join(ctx, c.PlayerID, c.ID, runID, "join-"+c.ID); err != nil {
				t.Fatal(err)
			}
		}
		setRunPuppetWatcher(t, ctx, store, runID, deletedWatcher.ID)
		if err := f.chars.Delete(ctx, deletedPeer.ID); err != nil {
			t.Fatalf("delete peer: %v", err)
		}
		if err := f.chars.Delete(ctx, deletedWatcher.ID); err != nil {
			t.Fatalf("delete watcher: %v", err)
		}

		f.clock.nanos.Add(int64(15 * time.Second))
		beforeVersion := f.version(t, runID)
		attackReceipt, err := f.svc.Command(ctx, runhost.Command{
			PlayerID: actor.PlayerID,
			ActorID:  actor.ID,
			RunID:    runID,
			ID:       "atk-" + id.New(),
			Version:  beforeVersion,
			Action:   "attack",
			TargetID: "boss",
		})
		if err != nil {
			t.Fatalf("attack Command with deleted member/watcher failed: %v", err)
		}
		if attackReceipt.Version != beforeVersion+1 {
			t.Fatalf("attack receipt version = %d, want %d", attackReceipt.Version, beforeVersion+1)
		}
	})
}

type cmdFixedRNG struct{ v float64 }

func (r cmdFixedRNG) Float64() float64 { return r.v }
func (r cmdFixedRNG) Intn(n int) int   { return min(n-1, int(r.v*float64(n))) }

func TestRunHostCommand_CombatSkipsDeletedMemberHeldRevivalConsumption(t *testing.T) {
	ctx := t.Context()
	f := newSysFixture(t, 6)
	jobs, err := job.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	f.cfg.Jobs = jobs
	f.cfg.RNG = cmdFixedRNG{v: 0.4}
	f.restart(t)

	store, err := database.NewRunRepository[sysRun](f.db)
	if err != nil {
		t.Fatal(err)
	}

	slot := "test:" + id.New()
	runID, err := f.svc.Open(ctx, slot, runhost.Admission{StageID: "king-test", Speed: 12}, func(r *sysRun) {
		r.Round = 1
		r.Enemies = []string{"boss"}
		r.Battle.Actors = append(r.Battle.Actors, corebattle.LifetimeActor{
			Participant: corebattle.Participant{
				ID: "boss", Name: "@Boss", TeamID: "enemies",
				HP: 900000, MaxHP: 900000, Attack: 5000, Defense: 900000, Agility: 1,
				Gear: &corebattle.BattleGearStats{},
			},
			NPC: true, Hit: 95, Tension: 1,
		})
	})
	if err != nil || runID == "" {
		t.Fatal(runID, err)
	}

	deletedPeer, actor := f.character(t), f.character(t)
	// Join deletedPeer first so Intn(2) with v=0.4 selects deletedPeer as the NPC target.
	for _, c := range []corecharacter.Character{deletedPeer, actor} {
		if _, err := f.svc.Join(ctx, c.PlayerID, c.ID, runID, "join-"+c.ID); err != nil {
			t.Fatal(err)
		}
	}

	if err := store.WithRunForUpdate(ctx, runID, false, func(txCtx context.Context) error {
		run, err := store.FindRun(txCtx, runID)
		if err != nil || run == nil {
			return err
		}
		v := run.Version
		run.Version++
		peer := run.Actor(deletedPeer.ID)
		peer.HP = 1
		peer.SetHeldTool("item-193")
		return store.SaveRun(txCtx, *run, v)
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.chars.Delete(ctx, deletedPeer.ID); err != nil {
		t.Fatalf("delete peer: %v", err)
	}

	f.clock.nanos.Add(int64(15 * time.Second))
	beforeVersion := f.version(t, runID)
	receipt, err := f.svc.Command(ctx, runhost.Command{
		PlayerID: actor.PlayerID,
		ActorID:  actor.ID,
		RunID:    runID,
		ID:       "atk-revive-" + id.New(),
		Version:  beforeVersion,
		Action:   "attack",
		TargetID: "boss",
	})
	if err != nil {
		t.Fatalf("attack Command with deleted peer held revival failed: %v", err)
	}
	if receipt.Version != beforeVersion+1 {
		t.Fatalf("receipt version = %d, want %d", receipt.Version, beforeVersion+1)
	}

	after := f.room(t, slot)
	if after == nil {
		t.Fatal("run missing after attack")
	}
	peerAfter := after.Actor(deletedPeer.ID)
	if peerAfter == nil || peerAfter.HP <= 0 {
		t.Fatalf("deleted peer did not revive via item-193: %+v", peerAfter)
	}
	if peerAfter.HeldToolID != nil && *peerAfter.HeldToolID != "" {
		t.Fatalf("deleted peer held tool not consumed: %q", *peerAfter.HeldToolID)
	}
}

func TestRunHostCommand_BanishSkipsDeletedMember(t *testing.T) {
	ctx := t.Context()
	f := newSysFixture(t, 6)
	jobs, err := job.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	f.cfg.Jobs = jobs
	f.restart(t)

	store, err := database.NewRunRepository[sysRun](f.db)
	if err != nil {
		t.Fatal(err)
	}

	actor, deletedBanished, aliveBanished := f.character(t), f.character(t), f.character(t)
	slot := "test:" + id.New()
	runID := openCombatRun(t, f, slot, true)
	for _, c := range []corecharacter.Character{actor, deletedBanished, aliveBanished} {
		if _, err := f.svc.Join(ctx, c.PlayerID, c.ID, runID, "join-"+c.ID); err != nil {
			t.Fatal(err)
		}
	}

	if err := store.WithRunForUpdate(ctx, runID, false, func(txCtx context.Context) error {
		run, err := store.FindRun(txCtx, runID)
		if err != nil || run == nil {
			return err
		}
		v := run.Version
		run.Version++
		run.Actor(deletedBanished.ID).Banished = true
		run.Actor(aliveBanished.ID).Banished = true
		return store.SaveRun(txCtx, *run, v)
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.chars.Delete(ctx, deletedBanished.ID); err != nil {
		t.Fatalf("delete banished member: %v", err)
	}

	f.clock.nanos.Add(int64(15 * time.Second))
	if _, err := f.svc.Command(ctx, runhost.Command{
		PlayerID: actor.PlayerID,
		ActorID:  actor.ID,
		RunID:    runID,
		ID:       "atk-banish-" + id.New(),
		Version:  f.version(t, runID),
		Action:   "attack",
		TargetID: "boss",
	}); err != nil {
		t.Fatalf("Command triggering banish with deleted member failed: %v", err)
	}

	r := f.room(t, slot)
	if r == nil || !slices.Equal(r.Roster, []string{actor.ID}) {
		t.Fatalf("roster after banish = %v, want [%s]", r.Roster, actor.ID)
	}
	if got := f.tired(t, aliveBanished.ID); got != aliveBanished.Tired+20+30 {
		t.Fatalf("alive banished tired = %d, want %d", got, aliveBanished.Tired+20+30)
	}
	var count int
	if err := f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM run_enrollments WHERE character_id = ?`, aliveBanished.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("alive banished still has %d run_enrollments rows, want 0", count)
	}
}

func TestRunHostCommand_DeletedActorStillFails(t *testing.T) {
	ctx := t.Context()
	db := database.OpenTestDB(t)
	dbChars, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	chars := &cmdFailingCharacters{Characters: dbChars}
	clock := &sysClock{}
	clock.nanos.Store(time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC).UnixNano())
	svc, store, owned := newDeletedTimeoutService(t, chars, clock, &recordingPenalty{})

	actor, err := database.CreateTestCharacterWithFunds(ctx, db, "act-fail-"+id.New()[:6], 0)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, actor)
	runID, err := svc.Open(ctx, "slot-"+id.New(), runhost.Admission{StageID: "king-test", Speed: 12}, nil)
	if err != nil {
		t.Fatal(err)
	}
	owned[runID] = true
	joined, err := svc.Join(ctx, actor.PlayerID, actor.ID, runID, "join-"+actor.ID)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate concurrent deletion between authorize (FindByID) and LockInOrder (FindByIDForUpdate).
	chars.failForUpdateID = actor.ID
	chars.failForUpdateErr = corecharacter.ErrNotFound

	if _, err := svc.Command(ctx, runhost.Command{
		PlayerID: actor.PlayerID,
		ActorID:  actor.ID,
		RunID:    runID,
		ID:       "exit-missing-actor-" + id.New(),
		Version:  joined.Version,
		Action:   "exit",
	}); !errors.Is(err, corecharacter.ErrNotFound) {
		t.Fatalf("Command with missing actor err=%v, want corecharacter.ErrNotFound", err)
	}

	r, err := store.FindRun(ctx, runID)
	if err != nil || r == nil || r.Version != joined.Version {
		t.Fatalf("run changed on missing actor = %+v, err=%v", r, err)
	}
}

func TestRunHostCommand_UnexpectedCharRepoErrorsFailAndRollback(t *testing.T) {
	ctx := t.Context()
	wantErr := errors.New("db lock timeout")

	setup := func(t *testing.T) (*sql.DB, *database.CharacterRepository, *cmdFailingCharacters, *runhost.Service[sysRun, *sysRun], *database.RunRepository[sysRun, *sysRun], *sysClock) {
		t.Helper()
		db := database.OpenTestDB(t)
		dbChars, err := database.NewCharacterRepository(db)
		if err != nil {
			t.Fatal(err)
		}
		chars := &cmdFailingCharacters{Characters: dbChars}
		clock := &sysClock{}
		clock.nanos.Store(time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC).UnixNano())
		svc, store, _ := newDeletedTimeoutService(t, chars, clock, &recordingPenalty{})
		return db, dbChars, chars, svc, store, clock
	}

	t.Run("FindByIDForUpdate error on peer roster member", func(t *testing.T) {
		db, _, chars, svc, store, clock := setup(t)
		actor, err := database.CreateTestCharacterWithFunds(ctx, db, "err-act-"+id.New()[:6], 0)
		if err != nil {
			t.Fatal(err)
		}
		database.RegisterCharacterCleanup(t, db, actor)
		peer, err := database.CreateTestCharacterWithFunds(ctx, db, "err-peer-"+id.New()[:6], 0)
		if err != nil {
			t.Fatal(err)
		}
		database.RegisterCharacterCleanup(t, db, peer)
		runID, err := svc.Open(ctx, "slot-"+id.New(), runhost.Admission{StageID: "king-test", Speed: 12}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Join(ctx, actor.PlayerID, actor.ID, runID, "join-a"); err != nil {
			t.Fatal(err)
		}
		joined, err := svc.Join(ctx, peer.PlayerID, peer.ID, runID, "join-p")
		if err != nil {
			t.Fatal(err)
		}

		chars.failForUpdateID = peer.ID
		chars.failForUpdateErr = wantErr
		clock.nanos.Add(int64(15 * time.Second))
		if _, err := svc.Command(ctx, runhost.Command{
			PlayerID: actor.PlayerID,
			ActorID:  actor.ID,
			RunID:    runID,
			ID:       "exit-err-peer-" + id.New(),
			Version:  joined.Version,
			Action:   "exit",
		}); !errors.Is(err, wantErr) {
			t.Fatalf("Command err=%v, want %v", err, wantErr)
		}
		r, err := store.FindRun(ctx, runID)
		if err != nil || r == nil || r.Version != joined.Version || !slices.Equal(r.Roster, []string{actor.ID, peer.ID}) {
			t.Fatalf("run not rolled back: %+v, err=%v", r, err)
		}
	})

	t.Run("FindByID error on puppet watcher", func(t *testing.T) {
		db, _, chars, svc, store, clock := setup(t)

		actor, err := database.CreateTestCharacterWithFunds(ctx, db, "werr-act-"+id.New()[:6], 0)
		if err != nil {
			t.Fatal(err)
		}
		database.RegisterCharacterCleanup(t, db, actor)
		watcher, err := database.CreateTestCharacterWithFunds(ctx, db, "werr-w-"+id.New()[:6], 0)
		if err != nil {
			t.Fatal(err)
		}
		database.RegisterCharacterCleanup(t, db, watcher)
		runID, err := svc.Open(ctx, "slot-"+id.New(), runhost.Admission{StageID: "king-test", Speed: 12}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Join(ctx, actor.PlayerID, actor.ID, runID, "join-a"); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Join(ctx, watcher.PlayerID, watcher.ID, runID, "join-w"); err != nil {
			t.Fatal(err)
		}
		setRunPuppetWatcher(t, ctx, store, runID, watcher.ID)

		rBefore, err := store.FindRun(ctx, runID)
		if err != nil || rBefore == nil {
			t.Fatal(err)
		}
		chars.failFindID = watcher.ID
		chars.failFindErr = wantErr
		clock.nanos.Add(int64(15 * time.Second))
		if _, err := svc.Command(ctx, runhost.Command{
			PlayerID: actor.PlayerID,
			ActorID:  actor.ID,
			RunID:    runID,
			ID:       "exit-err-w-" + id.New(),
			Version:  rBefore.Version,
			Action:   "exit",
		}); !errors.Is(err, wantErr) {
			t.Fatalf("Command err=%v, want %v", err, wantErr)
		}
		rAfter, err := store.FindRun(ctx, runID)
		if err != nil || rAfter == nil || rAfter.Version != rBefore.Version || !slices.Equal(rAfter.Roster, []string{actor.ID}) {
			t.Fatalf("run not rolled back: %+v, err=%v", rAfter, err)
		}
	})

	t.Run("FindByID error in banish", func(t *testing.T) {
		db, dbChars, chars, svc, store, clock := setup(t)

		actor, err := database.CreateTestCharacterWithFunds(ctx, db, "berr-act-"+id.New()[:6], 0)
		if err != nil {
			t.Fatal(err)
		}
		database.RegisterCharacterCleanup(t, db, actor)
		banishedPeer, err := database.CreateTestCharacterWithFunds(ctx, db, "berr-p-"+id.New()[:6], 0)
		if err != nil {
			t.Fatal(err)
		}
		database.RegisterCharacterCleanup(t, db, banishedPeer)
		runID, err := svc.Open(ctx, "slot-"+id.New(), runhost.Admission{StageID: "king-test", Speed: 12}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Join(ctx, actor.PlayerID, actor.ID, runID, "join-a"); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Join(ctx, banishedPeer.PlayerID, banishedPeer.ID, runID, "join-b"); err != nil {
			t.Fatal(err)
		}
		if err := store.WithRunForUpdate(ctx, runID, false, func(txCtx context.Context) error {
			run, err := store.FindRun(txCtx, runID)
			if err != nil || run == nil {
				return err
			}
			v := run.Version
			run.Version++
			run.Actor(banishedPeer.ID).Banished = true
			return store.SaveRun(txCtx, *run, v)
		}); err != nil {
			t.Fatal(err)
		}
		rBefore, err := store.FindRun(ctx, runID)
		if err != nil || rBefore == nil {
			t.Fatal(err)
		}

		chars.failFindID = banishedPeer.ID
		chars.failFindErr = wantErr
		clock.nanos.Add(int64(15 * time.Second))
		if _, err := svc.Command(ctx, runhost.Command{
			PlayerID: actor.PlayerID,
			ActorID:  actor.ID,
			RunID:    runID,
			ID:       "exit-err-banish-" + id.New(),
			Version:  rBefore.Version,
			Action:   "exit",
		}); !errors.Is(err, wantErr) {
			t.Fatalf("Command err=%v, want %v", err, wantErr)
		}

		rAfter, err := store.FindRun(ctx, runID)
		if err != nil || rAfter == nil || rAfter.Version != rBefore.Version || !slices.Equal(rAfter.Roster, []string{actor.ID, banishedPeer.ID}) {
			t.Fatalf("run not rolled back: %+v, err=%v", rAfter, err)
		}
		gotPeer, err := dbChars.FindByID(ctx, banishedPeer.ID)
		if err != nil || gotPeer.Tired != banishedPeer.Tired+20 {
			t.Fatalf("banishedPeer tired = %d, err=%v, want %d", gotPeer.Tired, err, banishedPeer.Tired+20)
		}
	})
}
