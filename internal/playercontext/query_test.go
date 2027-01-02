package playercontext

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type queryReaders struct {
	character character.Character
	remaining time.Duration
	errAt     string
	err       error
	ctx       context.Context
	calls     []string
}

func (r *queryReaders) read(ctx context.Context, id, stage string) error {
	if ctx != r.ctx || id != r.character.ID {
		return errors.New("query did not preserve context or character ID")
	}
	r.calls = append(r.calls, stage)
	if stage == r.errAt {
		return r.err
	}
	return ctx.Err()
}

func (r *queryReaders) FindByID(ctx context.Context, id string) (character.Character, error) {
	return r.character, r.read(ctx, id, "character")
}

func (r *queryReaders) GetRemainingLock(ctx context.Context, category, id string) (time.Duration, error) {
	switch category {
	case timer.CategorySleep:
		return r.remaining, r.read(ctx, id, "sleep")
	case timer.CategoryActionWait:
		return 0, ctx.Err()
	}
	return 0, errors.New("wrong remaining timer category")
}

func TestQuery_ReadStateAndAvailability(t *testing.T) {
	for _, tc := range []struct {
		name         string
		remaining    time.Duration
		pending      bool
		wantSleeping bool
		wantWake     bool
		wantActions  []string
	}{
		{name: "awake"},
		{name: "sleeping", remaining: time.Minute, pending: true, wantSleeping: true, wantActions: []string{"rescue_request", "presence_enter", "presence_refresh"}},
		{name: "penalty timer without pending Wake", remaining: time.Minute, wantSleeping: true, wantActions: []string{"rescue_request", "presence_enter", "presence_refresh"}},
		{name: "ready to wake", pending: true, wantSleeping: true, wantWake: true, wantActions: []string{"home_wake", "rescue_request", "presence_enter", "presence_refresh"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), struct{}{}, tc.name)
			char := healthySnapshot().Character
			char.ID = "character"
			char.PlayerID = "owner"
			char.PendingWake = tc.pending
			readers := &queryReaders{character: char, remaining: tc.remaining, ctx: ctx}
			got, err := newTestService(readers, readers, inTown()).Query(ctx, char.ID, "owner")
			if err != nil {
				t.Fatal(err)
			}
			want := Snapshot{Character: char, SleepRemaining: tc.remaining, Sleeping: tc.wantSleeping, CanWake: tc.wantWake, LocationID: LocationTown}
			if location := activityLocation(want.ActiveActivities()); location != "" {
				want.LocationID = location
			} else {
				want.SceneActions = []string{"scene_enter"}
			}
			if !reflect.DeepEqual(got.Snapshot, want) {
				t.Fatalf("snapshot=%+v, want %+v", got.Snapshot, want)
			}
			if tc.wantActions == nil {
				tc.wantActions = Evaluate(want)
			}
			if !reflect.DeepEqual(got.AvailableActions, tc.wantActions) {
				t.Fatalf("actions=%v, want %v", got.AvailableActions, tc.wantActions)
			}
			if !reflect.DeepEqual(readers.calls, []string{"character", "sleep"}) {
				t.Fatalf("expected each read once, with the Wake marker before the deadline: %v", readers.calls)
			}
		})
	}
}

func TestQuery_PropagatesReadErrors(t *testing.T) {
	stages := []string{"character", "sleep"}
	for i, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			ctx := context.Background()
			wantErr := errors.New(stage + " unavailable")
			readers := &queryReaders{character: character.Character{ID: "character", PlayerID: "owner"}, ctx: ctx, errAt: stage, err: wantErr}
			got, err := newTestService(readers, readers, inTown()).Query(ctx, "character", "owner")
			if !errors.Is(err, wantErr) || !reflect.DeepEqual(got, Result{}) {
				t.Fatalf("got %+v, %v; want zero result and %v", got, err, wantErr)
			}
			if !reflect.DeepEqual(readers.calls, stages[:i+1]) {
				t.Fatalf("read continued after error: %v", readers.calls)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	readers := &queryReaders{character: character.Character{ID: "character"}, ctx: ctx}
	if _, err := newTestService(readers, readers, inTown()).Query(ctx, "character", "owner"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}

func TestQuery_ExistingTimerLifecycle(t *testing.T) {
	ctx := context.Background()
	char := healthySnapshot().Character
	char.ID = "character"
	char.PlayerID = "owner"
	char.PendingWake = true
	readers := &queryReaders{character: char, ctx: ctx}
	timers := timertest.NewMemoryService()
	service := newTestService(readers, timers, inTown())
	if err := timers.SetLock(ctx, timer.CategorySleep, char.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	assertActions := func(want []string) {
		t.Helper()
		got, err := service.Query(ctx, char.ID, "owner")
		if err != nil || !reflect.DeepEqual(got.AvailableActions, want) {
			t.Fatalf("actions=%v, err=%v, want %v", got.AvailableActions, err, want)
		}
	}
	assertActions([]string{"rescue_request", "presence_enter", "presence_refresh"})
	if err := timers.ReleaseLock(ctx, timer.CategorySleep, char.ID); err != nil {
		t.Fatal(err)
	}
	assertActions([]string{"home_wake", "rescue_request", "presence_enter", "presence_refresh"})
	readers.character.PendingWake = false
	awake := healthySnapshot()
	awake.SceneActions = []string{"scene_enter"}
	assertActions(Evaluate(awake))
}

func TestQuery_RejectsViewerBeforeReadingSelection(t *testing.T) {
	s, store, readers, _ := navigationFixture(t)
	for _, owner := range []string{"", "other"} {
		readers.calls = nil
		if got, err := s.Query(readers.ctx, "hero", owner); !errors.Is(err, ErrNavigationForbidden) || !reflect.DeepEqual(got, Result{}) {
			t.Fatalf("owner %q: %+v %v", owner, got, err)
		}
		if store.reads != 0 || len(readers.calls) > 1 {
			t.Fatalf("read after failed authorization: %v", readers.calls)
		}
	}
}
