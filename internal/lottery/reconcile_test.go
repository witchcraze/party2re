package lottery_test

import (
	"context"
	"errors"
	"testing"
	"time"

	core "github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/lottery"
	"github.com/witchcraze/party2re/internal/scheduling"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/lotterytest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func TestDrawReconcile_ReservationsAndReadErrors(t *testing.T) {
	ctx := context.Background()
	date := time.Date(2099, 11, 11, 15, 0, 0, 0, time.UTC) // not due yet
	for _, state := range []core.State{core.StatePending, core.StateProcessing, core.StateFailed, core.StateCompleted} {
		t.Run(string(state), func(t *testing.T) {
			repo := &mockLotteryRepo{getActiveTakarakujiRoundFn: func(context.Context) (lottery.TakarakujiRound, error) {
				return lottery.TakarakujiRound{RoundID: 2, DrawDate: date}, nil
			}}
			svc, err := lottery.NewService(repo, lotterytest.WithStubs(), lottery.WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			queue := newMemScheduledRepo()
			old := core.ScheduledAction{ID: lottery.DrawActionID(date), ActorID: "system", ActionType: lottery.ActionTypeTakarakujiDraw, ExecuteAt: date, State: state}
			if err := queue.Save(ctx, old); err != nil {
				t.Fatal(err)
			}
			h := testutil.Must(lottery.NewDrawHandler(svc, scheduling.NewService(queue)))
			for range 2 {
				if err := h.Reconcile(ctx); err != nil {
					t.Fatal(err)
				}
			}
			actions, err := queue.FindPendingByActorID(ctx, "system")
			if err != nil {
				t.Fatal(err)
			}
			if len(actions) != 1 {
				t.Fatalf("unfinished = %+v", actions)
			}
			if queue.actions[old.ID].State != state {
				t.Fatal("existing record overwritten")
			}
		})
	}
	storageErr := errors.New("SQL unavailable")
	repo := &mockLotteryRepo{getActiveTakarakujiRoundFn: func(context.Context) (lottery.TakarakujiRound, error) { return lottery.TakarakujiRound{}, storageErr }, createTakarakujiRoundFn: func(context.Context, lottery.TakarakujiRound) (lottery.TakarakujiRound, error) {
		t.Fatal("created round after read failure")
		return lottery.TakarakujiRound{}, nil
	}}
	svc, err := lottery.NewService(repo, lotterytest.WithStubs(), lottery.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	queue := newMemScheduledRepo()
	h := testutil.Must(lottery.NewDrawHandler(svc, scheduling.NewService(queue)))
	if err := h.Reconcile(ctx); !errors.Is(err, storageErr) {
		t.Fatalf("error = %v", err)
	}
	if len(queue.actions) != 0 {
		t.Fatal("scheduled after SQL read failure")
	}
	repo.getActiveTakarakujiRoundFn = func(context.Context) (lottery.TakarakujiRound, error) {
		return lottery.TakarakujiRound{RoundID: 2, DrawDate: date}, nil
	}
	h = testutil.Must(lottery.NewDrawHandler(svc, failingScheduler{findErr: storageErr}))
	if err := h.Reconcile(ctx); !errors.Is(err, storageErr) {
		t.Fatalf("discovery error = %v", err)
	}
}

// orderedScheduler returns its actions in a fixed order, as SMEMBERS may in any.
type orderedScheduler struct {
	core.Scheduler
	actions []core.ScheduledAction
}

func (s orderedScheduler) FindPendingByActorID(context.Context, string) ([]core.ScheduledAction, error) {
	return s.actions, nil
}

func TestDrawReconcile_ProcessingPrecedesPending(t *testing.T) {
	date := time.Date(2099, 11, 11, 15, 0, 0, 0, time.UTC) // not due yet
	repo := &mockLotteryRepo{getActiveTakarakujiRoundFn: func(context.Context) (lottery.TakarakujiRound, error) {
		return lottery.TakarakujiRound{RoundID: 2, DrawDate: date}, nil
	}}
	svc, err := lottery.NewService(repo, lotterytest.WithStubs(), lottery.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	action := func(state core.State) core.ScheduledAction {
		return core.ScheduledAction{ID: string(state), ActorID: "system", ActionType: lottery.ActionTypeTakarakujiDraw, ExecuteAt: date, State: state}
	}
	for _, order := range [][]core.State{{core.StatePending, core.StateProcessing}, {core.StateProcessing, core.StatePending}} {
		// Any requeue or enqueue would panic on the nil embedded scheduler.
		sched := orderedScheduler{actions: []core.ScheduledAction{action(order[0]), action(order[1])}}
		if err := testutil.Must(lottery.NewDrawHandler(svc, sched)).Reconcile(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}
