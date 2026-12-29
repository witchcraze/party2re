package runhost_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/battletest"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
)

type stubRunActivity map[string]time.Time

func (a stubRunActivity) LastSave(_ context.Context, characterID string) (time.Time, error) {
	return a[characterID], nil
}

type recordingPenalty struct {
	mu         sync.Mutex
	failActor  string
	failErr    error
	calls      map[string][]time.Time
	categories []string
}

func (p *recordingPenalty) ExtendLockUntil(_ context.Context, category, actor string, until time.Time) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.categories = append(p.categories, category)
	if category != timer.CategorySleep {
		return errors.New("unexpected penalty category: " + category)
	}
	if p.failErr != nil && (p.failActor == "" || p.failActor == actor) {
		return p.failErr
	}
	if p.calls == nil {
		p.calls = make(map[string][]time.Time)
	}
	p.calls[actor] = append(p.calls[actor], until)
	return nil
}

func TestRunHostTimeout_AnchoredToLastSaveAndFixedAcrossRetry(t *testing.T) {
	ctx := t.Context()
	db := database.OpenTestDB(t)
	clock := &sysClock{}
	t0 := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	clock.nanos.Store(t0.UnixNano())

	chars, err := database.NewCharacterRepository(db)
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
	runner, err := economy.NewService(chars, invs, economy.WithTransactionProvider(tx))
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := battle.NewService(
		battletest.WithStubs(),
		battle.WithCharacterRepository(chars),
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
	activity := stubRunActivity{}
	penalty := &recordingPenalty{}
	room := sysRoom{capacity: 4, retain: &retain}

	svc, err := runhost.NewService[sysRun](runhost.Config[sysRun]{CombatRoom: runhost.PlainRoom[sysRun]{}, ObserveRoom: runhost.ObserveNothing[sysRun],
		Common: runhosttest.WithStubs(runhost.Common{
			Characters:  chars,
			Inventories: invs,
			Builder:     adapter,
			Settler:     adapter,
			Jobs:        struct{ job.DefinitionProvider }{},
			Penalty:     penalty,
			Activity:    activity,
			Clock:       clock,
			ExitEffects: func(context.Context, string) (*runhost.DeliveryOutcome, error) { return nil, nil },
		}),
		Kind:       "timeout-last-save-test",
		MaxMembers: 4,
		Store:      wrappedStore,
		Room:       room,
		SystemRoom: room,
	})
	if err != nil {
		t.Fatal(err)
	}

	c1, err := database.CreateTestCharacterWithFunds(ctx, db, "bef-"+id.New()[:6], 0)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, c1)
	c2, err := database.CreateTestCharacterWithFunds(ctx, db, "aft-"+id.New()[:6], 0)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, c2)
	c3, err := database.CreateTestCharacterWithFunds(ctx, db, "elp-"+id.New()[:6], 0)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, c3)

	runID, err := svc.Open(ctx, "slot-"+id.New(), runhost.Admission{StageID: "king-test", Speed: 12}, nil)
	if err != nil {
		t.Fatal(err)
	}
	owned[runID] = true

	for _, c := range []struct{ player, char string }{
		{c1.PlayerID, c1.ID},
		{c2.PlayerID, c2.ID},
		{c3.PlayerID, c3.ID},
	} {
		if _, err := svc.Join(ctx, c.player, c.char, runID, "join-"+c.char); err != nil {
			t.Fatal(err)
		}
	}

	// Set last_save timestamps relative to LastActivity (t0) and cleanup (t0+31m):
	// - c1: lastSave = t0 - 10m (before LastActivity) -> deadline t0 + 50m (unexpired)
	// - c2: lastSave = t0 + 20m (after LastActivity)  -> deadline t0 + 80m (unexpired)
	// - c3: lastSave = t0 - 40m (> 1h before cleanup) -> deadline t0 + 20m (already elapsed at t0+31m)
	activity[c1.ID] = t0.Add(-10 * time.Minute)
	activity[c2.ID] = t0.Add(20 * time.Minute)
	activity[c3.ID] = t0.Add(-40 * time.Minute)

	// Fail projection on c2 during the first sweep so c2 stays pending for retry.
	errValkey := errors.New("sleep timer unavailable")
	penalty.failActor = c2.ID
	penalty.failErr = errValkey

	cleanupAt := t0.Add(31 * time.Minute)
	clock.nanos.Store(cleanupAt.UnixNano())
	if err := svc.SweepIdle(ctx); !errors.Is(err, errValkey) {
		t.Fatalf("first SweepIdle err = %v, want %v", err, errValkey)
	}

	// Elapsed member c3 was never projected; c2 keeps its frozen PenaltyUntil = lastSave + 1h.
	if len(penalty.calls[c3.ID]) != 0 {
		t.Fatalf("elapsed member c3 was projected: %v", penalty.calls[c3.ID])
	}
	facts2, err := svc.GetActorPenalty(ctx, c2.PlayerID, c2.ID)
	if err != nil || facts2 == nil || !facts2.Recipient.TimerPending || !facts2.Recipient.PenaltyUntil.Equal(t0.Add(80*time.Minute)) {
		t.Fatalf("c2 pending penalty = %+v, err=%v", facts2, err)
	}

	// Advance clock by 10m and update last_save; retry must reuse frozen deadlines.
	clock.nanos.Store(cleanupAt.Add(10 * time.Minute).UnixNano())
	activity[c1.ID] = cleanupAt.Add(10 * time.Minute)
	activity[c2.ID] = cleanupAt.Add(10 * time.Minute)
	activity[c3.ID] = cleanupAt.Add(10 * time.Minute)
	penalty.failErr = nil

	if err := svc.SweepIdle(ctx); err != nil {
		t.Fatalf("retry SweepIdle: %v", err)
	}

	// Every member received pending_wake = true.
	for _, cid := range []string{c1.ID, c2.ID, c3.ID} {
		ch, err := chars.FindByID(ctx, cid)
		if err != nil || !ch.PendingWake {
			t.Fatalf("member %s PendingWake=%v err=%v, want true", cid, ch.PendingWake, err)
		}
	}

	// Verify exact projected deadlines and that c3 was never projected.
	if got := penalty.calls[c1.ID]; len(got) == 0 {
		t.Fatalf("c1 projected = %v, want at least one call at %s", got, t0.Add(50*time.Minute))
	} else {
		for _, d := range got {
			if !d.Equal(t0.Add(50 * time.Minute)) {
				t.Fatalf("c1 projected = %v, want frozen %s", got, t0.Add(50*time.Minute))
			}
		}
	}
	if got := penalty.calls[c2.ID]; len(got) != 1 || !got[0].Equal(t0.Add(80*time.Minute)) {
		t.Fatalf("c2 projected = %v, want [%s]", got, t0.Add(80*time.Minute))
	}
	if got := penalty.calls[c3.ID]; len(got) != 0 {
		t.Fatalf("c3 projected = %v, want none", got)
	}
}
