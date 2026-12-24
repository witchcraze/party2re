package home

import (
	"context"
	"errors"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

func TestWakeEnforcesDurablePenaltyWithoutTimer(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	deadline := now.Add(time.Hour)
	pending := true
	chars := &mockCharRepo{chars: map[string]corecharacter.Character{"actor": {ID: "actor", Name: "Actor", PendingWake: true, Stats: corecharacter.Stats{HP: 1, MaxHP: 50, MaxMP: 30}, Tired: 50}}}
	svc, err := newHomeTestService(newMockHomeRepo(), chars, WithTimer(timertest.NewMemoryService()), WithCharacterUpdater(chars), WithNowFunc(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	svc.SetSleepPenaltyReader(func(context.Context, string) (time.Time, bool, error) { return deadline, pending, nil })
	if _, err := svc.Wake(ctx, "actor"); !errors.Is(err, ErrWakeInProgress) {
		t.Fatal(err)
	}
	pending = false
	if _, err := svc.Wake(ctx, "actor"); !errors.Is(err, ErrStillSleeping) {
		t.Fatal(err)
	}
	status, err := svc.GetSleepStatus(ctx, "actor")
	if err != nil || !status.Sleeping || status.CanWake || status.RemainingSeconds != 3600 {
		t.Fatal(status, err)
	}
	now = deadline
	pending = true
	if _, err := svc.Wake(ctx, "actor"); !errors.Is(err, ErrWakeInProgress) {
		t.Fatal("pending projection allowed Wake", err)
	}
	pending = false
	status, err = svc.GetSleepStatus(ctx, "actor")
	if err != nil || !status.CanWake {
		t.Fatal(status, err)
	}
	result, err := svc.Wake(ctx, "actor")
	if err != nil || !result.Recovered || result.Character.PendingWake || result.Character.Stats.HP != 50 {
		t.Fatal(result, err)
	}
	readError := errors.New("penalty authority unavailable")
	svc.SetSleepPenaltyReader(func(context.Context, string) (time.Time, bool, error) { return time.Time{}, false, readError })
	if _, err := svc.Wake(ctx, "actor"); !errors.Is(err, readError) {
		t.Fatal(err)
	}
}

type concurrentPublishTimer struct {
	timer.Service
	onRemainingSleep func()
}

func (t *concurrentPublishTimer) GetRemainingLock(ctx context.Context, category, targetID string) (time.Duration, error) {
	if category == timer.CategorySleep && t.onRemainingSleep != nil {
		fn := t.onRemainingSleep
		t.onRemainingSleep = nil
		fn()
	}
	return t.Service.GetRemainingLock(ctx, category, targetID)
}

func TestGetSleepStatusReadsPendingWakeBeforeDeadline(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	chars := &mockCharRepo{chars: map[string]corecharacter.Character{
		"actor": {ID: "actor", Name: "Actor"},
	}}
	baseTimer := timertest.NewMemoryService()
	hookTimer := &concurrentPublishTimer{
		Service: baseTimer,
		onRemainingSleep: func() {
			// Simulate concurrent timeout commit: sleep timer published before SQL commit.
			_ = baseTimer.SetLock(ctx, timer.CategorySleep, "actor", time.Hour)
			c := chars.chars["actor"]
			c.PendingWake = true
			chars.chars["actor"] = c
		},
	}
	svc, err := newHomeTestService(newMockHomeRepo(), chars, WithTimer(hookTimer))
	if err != nil {
		t.Fatal(err)
	}
	status, err := svc.GetSleepStatus(ctx, "actor")
	if err != nil {
		t.Fatal(err)
	}
	if !status.Sleeping || status.CanWake {
		t.Fatalf("GetSleepStatus during concurrent publication = %+v, want Sleeping=true CanWake=false", status)
	}
}
