package boss_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/boss"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/battletest"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

var errInjected = errors.New("injected failure")

type controllableClock struct{ nanos atomic.Int64 }

func (c *controllableClock) Set(t time.Time) { c.nanos.Store(t.UTC().UnixNano()) }
func (c *controllableClock) Now() time.Time  { return time.Unix(0, c.nanos.Load()).UTC() }

type fixedZeroRNG struct{}

func (fixedZeroRNG) Intn(int) int     { return 0 }
func (fixedZeroRNG) Float64() float64 { return 0 }

type stubNormalPenalty struct{}

func (stubNormalPenalty) ExtendLockUntil(context.Context, string, string, time.Time) error {
	return nil
}

type failingNormalStore struct {
	runhost.Store[adventure.NormalRun]
	failReceipt atomic.Bool
}

func (s *failingNormalStore) SaveRunReceipt(ctx context.Context, receipt runhost.Receipt) error {
	if err := s.Store.SaveRunReceipt(ctx, receipt); err != nil {
		return err
	}
	if s.failReceipt.Load() {
		return errors.New("injected receipt write failure")
	}
	return nil
}

func TestUnsealClock_Stage19AllPaths_SQLIntegration(t *testing.T) {
	db := database.CreateTestDatabase(t,
		"players", "characters", "inventory_items", "equipment_slots",
		"character_depots", "depot_items", "character_jobs", "character_job_masteries",
		"character_stage_clears",
		"runs", "run_enrollments",
		"run_recipients", "run_receipts",
		"boss_unseal_clock",
	)

	ctx := context.Background()
	clock := &controllableClock{}
	t0 := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	clock.Set(t0)

	chars, err := database.NewCharacterRepository(db)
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
	depots, err := database.NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := database.NewCharacterJobRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	advRepo, err := database.NewAdventureRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	normalBaseStore, err := database.NewRunRepository[adventure.NormalRun](db)
	if err != nil {
		t.Fatal(err)
	}
	normalStore := &failingNormalStore{Store: normalBaseStore}
	bossRepo, err := database.NewBossRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	tx := database.NewTransactionProvider(db)
	runner, err := economy.NewService(chars, invs, economy.WithTransactionProvider(tx))
	if err != nil {
		t.Fatal(err)
	}

	adapter, err := battle.NewService(
		battletest.WithStubs(),
		battle.WithCharacterRepository(chars),
		battle.WithInventoryRepository(invs),
		battle.WithEquipmentRepository(equips),
		battle.WithDepotRepository(depots),
		battle.WithJobHistoryRepository(jobs),
		battle.WithTransactionProvider(tx),
		battle.WithTransactionRunner(runner),
		battle.WithUnsealClockWriter(bossRepo),
		battle.WithNowFunc(clock.Now),
	)
	if err != nil {
		t.Fatal(err)
	}

	stages, err := adventure.InitialStageCatalog()
	if err != nil {
		t.Fatal(err)
	}
	monsters, err := adventure.InitialMonsterCatalog()
	if err != nil {
		t.Fatal(err)
	}

	bossStore, err := database.NewRunRepository[boss.Run](db)
	if err != nil {
		t.Fatal(err)
	}
	jobCatalog, err := job.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	noExitEffects := func(context.Context, string) (*runhost.DeliveryOutcome, error) { return nil, nil }
	bossSvc, err := boss.NewRunService(boss.RunConfig{
		Common:      runhosttest.WithStubs(runhost.Common{Characters: chars, Inventories: invs, Builder: adapter, Settler: adapter, Jobs: jobCatalog, Penalty: stubNormalPenalty{}, Clock: clock, ExitEffects: noExitEffects, JobAssetRunner: runner, JobAssetDepots: depots, JobAssetEquipment: equips}),
		Store:       bossStore,
		UnsealClock: bossRepo,
		// Unseal news fails after commit; the committed settlement must stand.
		News: func(_ context.Context, _, line string) error {
			if strings.Contains(line, "解き放たれました") {
				return errInjected
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var unseals []string
	unseal := adventure.UnsealHook(func(ctx context.Context, name string, unsealers []corebattle.LifetimeActor) {
		unseals = append(unseals, name)
		if err := bossSvc.OpenSealingRooms(ctx, name, unsealers); !errors.Is(err, errInjected) {
			t.Errorf("expected only the injected news failure, got %v", err)
		}
	})
	kings, err := boss.DefaultBossCatalog()
	if err != nil {
		t.Fatal(err)
	}
	// A slot read, unlike the room listing, never deletes an idle room.
	sealingRooms := func() map[string]string {
		t.Helper()
		rooms := make(map[string]string)
		for _, stage := range kings {
			r, err := bossSvc.FindSlot(ctx, "sealing:"+stage.ID)
			if err != nil {
				t.Fatal(err)
			}
			if r != nil {
				rooms[stage.ID] = r.ID
			}
		}
		return rooms
	}
	normalSvc, err := adventure.NewNormalRunService(adventure.NormalRunConfig{
		Common: runhosttest.WithStubs(runhost.Common{
			Characters: chars, Inventories: invs, Builder: adapter, Settler: adapter,
			Jobs: jobCatalog, Penalty: stubNormalPenalty{}, Clock: clock, RNG: fixedZeroRNG{},
			ExitEffects: noExitEffects, JobAssetRunner: runner, JobAssetDepots: depots, JobAssetEquipment: equips,
		}),
		Store: normalStore, History: advRepo, Stages: stages, Monsters: monsters, Unsealed: unseal,
		OnceQuota: timer.NewOnceQuota(timertest.NewMemoryService()),
	})
	if err != nil {
		t.Fatal(err)
	}

	newHero := func(prefix string) corecharacter.Character {
		c, err := database.CreateTestCharacterWithFunds(ctx, db, prefix, 1000)
		if err != nil {
			t.Fatal(err)
		}
		c.Level = 99
		c.JobLevel = 20
		c.Stats = corecharacter.Stats{HP: 5000, MaxHP: 5000, MP: 500, MaxMP: 500, Attack: 2000, Defense: 2000, Agility: 2000}
		if err := chars.Update(ctx, c); err != nil {
			t.Fatal(err)
		}
		return c
	}

	// An already-open king1 room must survive a re-unseal, which still overwrites unsealed_at.
	existing, err := bossSvc.Open(ctx, "sealing:king1", runhost.Admission{StageID: "king1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := bossRepo.GetUnsealedAt(ctx); err != nil || got != nil {
		t.Fatalf("initial GetUnsealedAt = %v (err=%v), want nil", got, err)
	}

	// 2. Normal Run stage-19 floor-11 treasure: rollback, commit with MaoCount, replay/chest/exit non-trigger
	heroNormal := newHero("Norm")
	entry, err := normalSvc.Enroll(ctx, heroNormal.PlayerID, id.New(), runhost.Admission{ActorID: heroNormal.ID, Name: "SoloUnseal", StageID: "stage-14", Mode: adventure.CrawlModeNormal, Speed: 3})
	if err != nil {
		t.Fatal(err)
	}
	runID := entry.Command.RunID
	if err := normalStore.WithRunForUpdate(ctx, runID, false, func(txCtx context.Context) error {
		r, err := normalStore.FindRun(txCtx, runID)
		if err != nil {
			return err
		}
		// Stage 19 is travel-only, so the room arrives there as a travel tool would.
		if r.Stage, err = stages.FindByID("stage-19"); err != nil {
			return err
		}
		r.Round = 10
		for i := range r.Battle.Actors {
			if slices.Contains(r.Enemies, r.Battle.Actors[i].ID) {
				r.Battle.Actors[i].HP = 0
			}
		}
		r.Version++
		return normalStore.SaveRun(txCtx, *r, r.Version-1)
	}); err != nil {
		t.Fatal(err)
	}

	t1 := t0.Add(15 * time.Minute)
	clock.Set(t1)
	beforeRun, err := normalStore.FindRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	advCmd := runhost.Command{
		RunID: runID, ID: "normal-unseal-cmd", PlayerID: heroNormal.PlayerID,
		ActorID: heroNormal.ID, Version: beforeRun.Version, Action: "advance",
	}

	// 2a. Settlement rollback leaves clock nil and MaoCount 0
	normalStore.failReceipt.Store(true)
	if _, err := normalSvc.Command(ctx, advCmd); err == nil {
		t.Fatal("expected injected receipt failure")
	}
	if ts, err := bossRepo.GetUnsealedAt(ctx); err != nil || ts != nil {
		t.Fatalf("rolled-back normal unseal leaked clock: %v (err=%v)", ts, err)
	}
	if c, err := chars.FindByID(ctx, heroNormal.ID); err != nil || c.MaoCount != 0 {
		t.Fatalf("rolled-back normal unseal leaked MaoCount: %d (err=%v)", c.MaoCount, err)
	}
	if len(unseals) != 0 || len(sealingRooms()) != 1 {
		t.Fatalf("rolled-back normal unseal opened rooms: %v %v", unseals, sealingRooms())
	}

	// 2b. Successful floor-11 treasure creation commits MaoCount=1 and unsealed_at=t1 together
	normalStore.failReceipt.Store(false)
	receipt1, err := normalSvc.Command(ctx, advCmd)
	if err != nil {
		t.Fatalf("normal advance to stage-19 floor-11 failed: %v", err)
	}
	if ts, err := bossRepo.GetUnsealedAt(ctx); err != nil || ts == nil || !ts.Equal(t1) {
		t.Fatalf("after normal unseal GetUnsealedAt = %v (err=%v), want %v", ts, err, t1)
	}
	if c, err := chars.FindByID(ctx, heroNormal.ID); err != nil || c.MaoCount != 1 {
		t.Fatalf("after normal unseal MaoCount = %d (err=%v), want 1", c.MaoCount, err)
	}
	opened := sealingRooms()
	if len(unseals) != 1 || unseals[0] != "SoloUnseal" || len(opened) != 11 || opened["king1"] != existing {
		t.Fatalf("normal unseal should open the 10 missing rooms beside the existing king1: %v %v", unseals, opened)
	}

	// 2c. Receipt replay, chest, and exit MUST NOT overwrite unsealed_at
	clock.Set(t1.Add(30 * time.Minute))
	if replayReceipt, err := normalSvc.Command(ctx, advCmd); err != nil || replayReceipt.Version != receipt1.Version {
		t.Fatalf("receipt replay failed or drifted: %+v err=%v", replayReceipt, err)
	}
	rAfter, err := normalStore.FindRun(ctx, runID)
	if err != nil || len(rAfter.Boxes) == 0 {
		t.Fatalf("expected floor 11 boxes, run=%+v err=%v", rAfter, err)
	}
	for _, cmd := range []runhost.Command{
		{RunID: runID, ID: id.New(), PlayerID: heroNormal.PlayerID, ActorID: heroNormal.ID, Version: rAfter.Version, Action: "chest", TargetID: rAfter.Boxes[0].ID},
	} {
		clock.Set(clock.Now().Add(5 * time.Second))
		if _, err := normalSvc.Command(ctx, cmd); err != nil {
			t.Fatal(err)
		}
	}
	rAfterChest, err := normalStore.FindRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	clock.Set(clock.Now().Add(5 * time.Second))
	if _, err := normalSvc.Command(ctx, runhost.Command{
		RunID: runID, ID: id.New(), PlayerID: heroNormal.PlayerID, ActorID: heroNormal.ID, Version: rAfterChest.Version, Action: "exit",
	}); err != nil {
		t.Fatal(err)
	}
	if ts, err := bossRepo.GetUnsealedAt(ctx); err != nil || ts == nil || !ts.Equal(t1) {
		t.Fatalf("replay/chest/exit overwrote unsealed_at: got %v (err=%v), want %v", ts, err, t1)
	}
	if len(unseals) != 1 {
		t.Fatalf("replay/chest/exit reopened rooms: %v", unseals)
	}
}
