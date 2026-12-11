package guild_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	core_scheduling "github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/guild"
)

type mockScheduler struct {
	scheduledActions []core_scheduling.ScheduledAction
	requeuedActions  []core_scheduling.ScheduledAction
	scheduleErr      error
	findErr          error
	requeueErr       error
}

func (m *mockScheduler) ScheduleWithID(_ context.Context, id, actionType, actorID string, params map[string]string, executeAt time.Time) error {
	if m.scheduleErr != nil {
		return m.scheduleErr
	}
	m.scheduledActions = append(m.scheduledActions, core_scheduling.ScheduledAction{
		ID:         id,
		ActionType: actionType,
		ActorID:    actorID,
		Params:     params,
		ExecuteAt:  executeAt,
		State:      core_scheduling.StatePending,
	})
	return nil
}

func (m *mockScheduler) FindPendingByActorID(_ context.Context, actorID string) ([]core_scheduling.ScheduledAction, error) {
	if m.findErr != nil {
		return nil, m.findErr
	}
	var out []core_scheduling.ScheduledAction
	for _, a := range m.scheduledActions {
		if a.ActorID == actorID && (a.State == core_scheduling.StatePending || a.State == core_scheduling.StateProcessing) {
			out = append(out, a)
		}
	}
	return out, nil
}

func (m *mockScheduler) RequeuePending(_ context.Context, action core_scheduling.ScheduledAction) error {
	if m.requeueErr != nil {
		return m.requeueErr
	}
	m.requeuedActions = append(m.requeuedActions, action)
	return nil
}

func TestInactivityCheckHandler(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 9, 13, 10, 0, 0, 0, time.UTC)

	disbandedCount := 0
	repo := &mockGuildRepo{
		listInactiveGuildsFn: func(ctx context.Context, cutoff time.Time, limit int) ([]guild.Guild, error) {
			return []guild.Guild{
				{ID: "dead-1"},
				{ID: "dead-2"},
			}, nil
		},
		getGuildForUpdateFn: func(ctx context.Context, guildID string) (guild.Guild, []guild.Member, error) {
			return guild.Guild{ID: guildID, LastActiveAt: now.Add(-guild.InactivityDisbandDuration - time.Hour)}, nil, nil
		},
		disbandGuildFn: func(ctx context.Context, guildID string) error {
			disbandedCount++
			return nil
		},
	}

	svc, err := guild.NewService(repo)
	if err != nil {
		t.Fatalf("NewService error: %v", err)
	}

	sched := &mockScheduler{}
	handler := guild.NewInactivityCheckHandler(svc,
		guild.WithScheduler(sched),
	)

	action := core_scheduling.ScheduledAction{
		ID:         "test-action",
		ActionType: guild.ActionTypeGuildInactivityCheck,
	}

	err = handler.Handle(ctx, action)
	if err != nil {
		t.Fatalf("Handle error: %v", err)
	}

	if disbandedCount != 2 {
		t.Errorf("expected 2 guilds disbanded, got %d", disbandedCount)
	}

	if len(sched.scheduledActions) != 1 {
		t.Fatalf("expected 1 rescheduled action, got %d", len(sched.scheduledActions))
	}
	nextAction := sched.scheduledActions[0]
	if nextAction.ActionType != guild.ActionTypeGuildInactivityCheck {
		t.Errorf("expected action type %q, got %q", guild.ActionTypeGuildInactivityCheck, nextAction.ActionType)
	}

	_ = now
}

func TestPointDecayHandler(t *testing.T) {
	ctx := context.Background()

	decayedCalled := false
	var decayFactor float64
	repo := &mockGuildRepo{
		decayGuildPointsFn: func(ctx context.Context, factor float64, scheduledDate string) error {
			if scheduledDate != "2026-12-03" {
				t.Errorf("scheduled JST date = %q, want 2026-12-03", scheduledDate)
			}
			decayedCalled = true
			decayFactor = factor
			return nil
		},
	}

	svc, err := guild.NewService(repo)
	if err != nil {
		t.Fatalf("NewService error: %v", err)
	}

	sched := &mockScheduler{}
	handler := guild.NewPointDecayHandler(svc,
		guild.WithPointDecayScheduler(sched),
	)

	action := core_scheduling.ScheduledAction{
		ID:         "test-decay-action",
		ActionType: guild.ActionTypeGuildPointDecay,
		ExecuteAt:  time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC),
	}

	err = handler.Handle(ctx, action)
	if err != nil {
		t.Fatalf("Handle error: %v", err)
	}

	if !decayedCalled {
		t.Errorf("expected DecayGuildPoints to be called")
	}
	if decayFactor != guild.DefaultPointDecayFactor {
		t.Errorf("expected factor %f, got %f", guild.DefaultPointDecayFactor, decayFactor)
	}

	if len(sched.scheduledActions) != 1 {
		t.Fatalf("expected 1 rescheduled action, got %d", len(sched.scheduledActions))
	}
	nextAction := sched.scheduledActions[0]
	if nextAction.ActionType != guild.ActionTypeGuildPointDecay {
		t.Errorf("expected action type %q, got %q", guild.ActionTypeGuildPointDecay, nextAction.ActionType)
	}
}

func TestGuildHandlers_RecoverAfterEnqueueFailureWithoutRepeatingSQL(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 2, 15, 0, 5, 0, time.UTC) // 2026-12-03 00:00:05 JST
	wantNext := timer.NextMidnightJST(now)
	enqueueErr := errors.New("valkey unavailable")

	t.Run("point decay", func(t *testing.T) {
		decayCalls := 0
		repo := &mockGuildRepo{
			decayGuildPointsFn: func(context.Context, float64, string) error {
				decayCalls++
				return nil
			},
		}
		svc, err := guild.NewService(repo, guild.WithClock(func() time.Time { return now }))
		if err != nil {
			t.Fatal(err)
		}

		sched := &mockScheduler{scheduleErr: enqueueErr}
		handler := guild.NewPointDecayHandler(svc, guild.WithPointDecayScheduler(sched))

		err = handler.Handle(ctx, core_scheduling.ScheduledAction{
			ID:         "decay-run-1",
			ActionType: guild.ActionTypeGuildPointDecay,
			ExecuteAt:  now.Add(-5 * time.Second),
		})
		if !errors.Is(err, enqueueErr) {
			t.Fatalf("Handle error = %v, want %v", err, enqueueErr)
		}
		if decayCalls != 1 {
			t.Fatalf("decayCalls after Handle = %d, want 1", decayCalls)
		}
		if len(sched.scheduledActions) != 0 {
			t.Fatalf("expected 0 reservations after failed enqueue, got %+v", sched.scheduledActions)
		}

		sched.scheduleErr = nil
		for i := 0; i < 3; i++ {
			if err := handler.Reconcile(ctx); err != nil {
				t.Fatalf("Reconcile #%d error = %v", i+1, err)
			}
		}
		if decayCalls != 1 {
			t.Fatalf("Reconcile reapplied DecayGuildPoints: decayCalls = %d, want 1", decayCalls)
		}
		if len(sched.scheduledActions) != 1 {
			t.Fatalf("expected 1 restored reservation, got %+v", sched.scheduledActions)
		}
		got := sched.scheduledActions[0]
		if got.ActionType != guild.ActionTypeGuildPointDecay || got.ActorID != guild.PointDecayActorID || !got.ExecuteAt.Equal(wantNext) {
			t.Fatalf("unexpected restored reservation: %+v", got)
		}
		if !strings.HasPrefix(got.ID, guild.DailyPointDecayActionID(wantNext)+":") {
			t.Fatalf("restored reservation ID = %q, want prefix %q", got.ID, guild.DailyPointDecayActionID(wantNext)+":")
		}
		if len(sched.requeuedActions) != 2 {
			t.Fatalf("expected 2 RequeuePending checks on repeated recovery, got %d", len(sched.requeuedActions))
		}
	})

	t.Run("inactivity check", func(t *testing.T) {
		listCalls := 0
		disbandCalls := 0
		repo := &mockGuildRepo{
			listInactiveGuildsFn: func(context.Context, time.Time, int) ([]guild.Guild, error) {
				listCalls++
				return []guild.Guild{{ID: "dead-1"}}, nil
			},
			getGuildForUpdateFn: func(context.Context, string) (guild.Guild, []guild.Member, error) {
				return guild.Guild{ID: "dead-1", LastActiveAt: now.Add(-guild.InactivityDisbandDuration - time.Hour)}, nil, nil
			},
			disbandGuildFn: func(context.Context, string) error {
				disbandCalls++
				return nil
			},
		}
		svc, err := guild.NewService(repo, guild.WithClock(func() time.Time { return now }))
		if err != nil {
			t.Fatal(err)
		}

		sched := &mockScheduler{scheduleErr: enqueueErr}
		handler := guild.NewInactivityCheckHandler(svc, guild.WithScheduler(sched))

		err = handler.Handle(ctx, core_scheduling.ScheduledAction{
			ID:         "inactivity-run-1",
			ActionType: guild.ActionTypeGuildInactivityCheck,
		})
		if !errors.Is(err, enqueueErr) {
			t.Fatalf("Handle error = %v, want %v", err, enqueueErr)
		}
		if listCalls != 1 || disbandCalls != 1 {
			t.Fatalf("listCalls=%d disbandCalls=%d, want 1/1", listCalls, disbandCalls)
		}

		sched.scheduleErr = nil
		for i := 0; i < 3; i++ {
			if err := handler.Reconcile(ctx); err != nil {
				t.Fatalf("Reconcile #%d error = %v", i+1, err)
			}
		}
		if listCalls != 1 || disbandCalls != 1 {
			t.Fatalf("Reconcile reapplied inactivity check: listCalls=%d disbandCalls=%d", listCalls, disbandCalls)
		}
		if len(sched.scheduledActions) != 1 {
			t.Fatalf("expected 1 restored reservation, got %+v", sched.scheduledActions)
		}
		got := sched.scheduledActions[0]
		if got.ActionType != guild.ActionTypeGuildInactivityCheck || got.ActorID != guild.InactivityCheckActorID || !got.ExecuteAt.Equal(wantNext) {
			t.Fatalf("unexpected restored reservation: %+v", got)
		}
		if !strings.HasPrefix(got.ID, guild.DailyInactivityCheckActionID(wantNext)+":") {
			t.Fatalf("restored reservation ID = %q, want prefix %q", got.ID, guild.DailyInactivityCheckActionID(wantNext)+":")
		}
		if len(sched.requeuedActions) != 2 {
			t.Fatalf("expected 2 RequeuePending checks on repeated recovery, got %d", len(sched.requeuedActions))
		}
	})
}

func TestGuildHandlers_ReconcilePreservesExistingAndPropagatesErrors(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC) // 19:00 JST
	next := timer.NextMidnightJST(now)

	sqlCalls := 0
	repo := &mockGuildRepo{
		decayGuildPointsFn: func(context.Context, float64, string) error {
			sqlCalls++
			return nil
		},
		listInactiveGuildsFn: func(context.Context, time.Time, int) ([]guild.Guild, error) {
			sqlCalls++
			return nil, nil
		},
	}
	svc, err := guild.NewService(repo, guild.WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}

	t.Run("preserves processing reservation for next run", func(t *testing.T) {
		processing := core_scheduling.ScheduledAction{
			ID:         guild.DailyPointDecayActionID(next),
			ActionType: guild.ActionTypeGuildPointDecay,
			ActorID:    guild.PointDecayActorID,
			ExecuteAt:  next,
			State:      core_scheduling.StateProcessing,
		}
		sched := &mockScheduler{scheduledActions: []core_scheduling.ScheduledAction{processing}}
		handler := guild.NewPointDecayHandler(svc, guild.WithPointDecayScheduler(sched))

		if err := handler.Reconcile(ctx); err != nil {
			t.Fatalf("Reconcile error = %v", err)
		}
		if len(sched.scheduledActions) != 1 || !reflect.DeepEqual(sched.scheduledActions[0], processing) {
			t.Fatalf("processing reservation modified: %+v", sched.scheduledActions)
		}
		if len(sched.requeuedActions) != 0 {
			t.Fatalf("expected no RequeuePending for Processing action, got %+v", sched.requeuedActions)
		}
	})

	t.Run("preserves uncertain past processing action and schedules next with fresh ID", func(t *testing.T) {
		past := next.Add(-24 * time.Hour)
		uncertain := core_scheduling.ScheduledAction{
			ID:         guild.DailyInactivityCheckActionID(next), // deliberately colliding prefix if un-nonced
			ActionType: guild.ActionTypeGuildInactivityCheck,
			ActorID:    guild.InactivityCheckActorID,
			ExecuteAt:  past,
			State:      core_scheduling.StateProcessing,
		}
		sched := &mockScheduler{scheduledActions: []core_scheduling.ScheduledAction{uncertain}}
		handler := guild.NewInactivityCheckHandler(svc, guild.WithScheduler(sched))

		if err := handler.Reconcile(ctx); err != nil {
			t.Fatalf("Reconcile error = %v", err)
		}
		if len(sched.scheduledActions) != 2 || !reflect.DeepEqual(sched.scheduledActions[0], uncertain) {
			t.Fatalf("uncertain Processing action overwritten or missing next: %+v", sched.scheduledActions)
		}
		if sched.scheduledActions[1].ID == uncertain.ID || !sched.scheduledActions[1].ExecuteAt.Equal(next) {
			t.Fatalf("unexpected next reservation: %+v", sched.scheduledActions[1])
		}
	})

	t.Run("preserves legacy system actor pending reservation", func(t *testing.T) {
		legacyPending := core_scheduling.ScheduledAction{
			ID:         guild.DailyPointDecayActionID(next),
			ActionType: guild.ActionTypeGuildPointDecay,
			ActorID:    "system",
			ExecuteAt:  next,
			State:      core_scheduling.StatePending,
		}
		sched := &mockScheduler{scheduledActions: []core_scheduling.ScheduledAction{legacyPending}}
		handler := guild.NewPointDecayHandler(svc, guild.WithPointDecayScheduler(sched))

		if err := handler.Reconcile(ctx); err != nil {
			t.Fatalf("Reconcile error = %v", err)
		}
		if len(sched.scheduledActions) != 1 || len(sched.requeuedActions) != 1 || sched.requeuedActions[0].ID != legacyPending.ID {
			t.Fatalf("legacy pending reservation not preserved/requeued: scheduled=%+v requeued=%+v", sched.scheduledActions, sched.requeuedActions)
		}
	})

	t.Run("propagates find and requeue errors", func(t *testing.T) {
		findErr := errors.New("valkey smembers failed")
		if err := guild.NewPointDecayHandler(svc, guild.WithPointDecayScheduler(&mockScheduler{findErr: findErr})).Reconcile(ctx); !errors.Is(err, findErr) {
			t.Fatalf("find error = %v, want %v", err, findErr)
		}

		requeueErr := errors.New("valkey zadd failed")
		pending := core_scheduling.ScheduledAction{
			ID:         guild.DailyInactivityCheckActionID(next) + ":1",
			ActionType: guild.ActionTypeGuildInactivityCheck,
			ActorID:    guild.InactivityCheckActorID,
			ExecuteAt:  next,
			State:      core_scheduling.StatePending,
		}
		sched := &mockScheduler{
			scheduledActions: []core_scheduling.ScheduledAction{pending},
			requeueErr:       requeueErr,
		}
		if err := guild.NewInactivityCheckHandler(svc, guild.WithScheduler(sched)).Reconcile(ctx); !errors.Is(err, requeueErr) {
			t.Fatalf("requeue error = %v, want %v", err, requeueErr)
		}
	})

	if sqlCalls != 0 {
		t.Fatalf("expected 0 SQL calls during reconciliation, got %d", sqlCalls)
	}
}

func TestGuildHandlers_ReconcileRequeuesOverduePending(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 2, 15, 1, 0, 0, time.UTC) // 2026-12-03 00:01:00 JST
	overdueAt := time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)
	next := timer.NextMidnightJST(now)

	svc, err := guild.NewService(&mockGuildRepo{}, guild.WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}

	type handlerCase struct {
		name       string
		actorID    string
		actionType string
		actionID   func(time.Time) string
		newHandler func(*mockScheduler) interface{ Reconcile(context.Context) error }
	}
	cases := []handlerCase{
		{
			name:       "point decay",
			actorID:    guild.PointDecayActorID,
			actionType: guild.ActionTypeGuildPointDecay,
			actionID:   guild.DailyPointDecayActionID,
			newHandler: func(sched *mockScheduler) interface{ Reconcile(context.Context) error } {
				return guild.NewPointDecayHandler(svc, guild.WithPointDecayScheduler(sched))
			},
		},
		{
			name:       "inactivity check",
			actorID:    guild.InactivityCheckActorID,
			actionType: guild.ActionTypeGuildInactivityCheck,
			actionID:   guild.DailyInactivityCheckActionID,
			newHandler: func(sched *mockScheduler) interface{ Reconcile(context.Context) error } {
				return guild.NewInactivityCheckHandler(svc, guild.WithScheduler(sched))
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name+"/overdue without next", func(t *testing.T) {
			overdue := core_scheduling.ScheduledAction{
				ID:         tc.actionID(overdueAt) + ":overdue",
				ActionType: tc.actionType,
				ActorID:    tc.actorID,
				ExecuteAt:  overdueAt,
				State:      core_scheduling.StatePending,
			}
			sched := &mockScheduler{scheduledActions: []core_scheduling.ScheduledAction{overdue}}
			h := tc.newHandler(sched)

			for range 2 {
				if err := h.Reconcile(ctx); err != nil {
					t.Fatalf("Reconcile error = %v", err)
				}
			}
			if len(sched.scheduledActions) != 2 {
				t.Fatalf("expected overdue + next reservations, got %+v", sched.scheduledActions)
			}
			if sched.scheduledActions[0].ID != overdue.ID {
				t.Fatalf("overdue reservation changed: %+v", sched.scheduledActions[0])
			}
			if !sched.scheduledActions[1].ExecuteAt.Equal(next) {
				t.Fatalf("unexpected next reservation: %+v", sched.scheduledActions[1])
			}
			// Overdue is requeued on both calls; next is requeued on the second call.
			if len(sched.requeuedActions) != 3 {
				t.Fatalf("expected 3 RequeuePending calls, got %d: %+v", len(sched.requeuedActions), sched.requeuedActions)
			}
			if sched.requeuedActions[0].ID != overdue.ID {
				t.Fatalf("expected overdue ID %q requeued first, got %q", overdue.ID, sched.requeuedActions[0].ID)
			}
		})

		t.Run(tc.name+"/overdue with next already reserved", func(t *testing.T) {
			overdue := core_scheduling.ScheduledAction{
				ID:         tc.actionID(overdueAt) + ":overdue",
				ActionType: tc.actionType,
				ActorID:    tc.actorID,
				ExecuteAt:  overdueAt,
				State:      core_scheduling.StatePending,
			}
			tomorrow := core_scheduling.ScheduledAction{
				ID:         tc.actionID(next) + ":tomorrow",
				ActionType: tc.actionType,
				ActorID:    tc.actorID,
				ExecuteAt:  next,
				State:      core_scheduling.StatePending,
			}
			sched := &mockScheduler{scheduledActions: []core_scheduling.ScheduledAction{tomorrow, overdue}}
			h := tc.newHandler(sched)

			for range 2 {
				if err := h.Reconcile(ctx); err != nil {
					t.Fatalf("Reconcile error = %v", err)
				}
			}
			if len(sched.scheduledActions) != 2 {
				t.Fatalf("expected no duplicate reservations, got %+v", sched.scheduledActions)
			}
			var overdueRequeues, nextRequeues int
			for _, a := range sched.requeuedActions {
				switch a.ID {
				case overdue.ID:
					overdueRequeues++
				case tomorrow.ID:
					nextRequeues++
				}
			}
			if overdueRequeues != 2 || nextRequeues != 2 {
				t.Fatalf("unexpected requeue counts: overdue=%d next=%d (%+v)", overdueRequeues, nextRequeues, sched.requeuedActions)
			}
		})

		t.Run(tc.name+"/overdue on legacy system actor with next on primary actor", func(t *testing.T) {
			overdueLegacy := core_scheduling.ScheduledAction{
				ID:         tc.actionID(overdueAt),
				ActionType: tc.actionType,
				ActorID:    "system",
				ExecuteAt:  overdueAt,
				State:      core_scheduling.StatePending,
			}
			tomorrow := core_scheduling.ScheduledAction{
				ID:         tc.actionID(next) + ":tomorrow",
				ActionType: tc.actionType,
				ActorID:    tc.actorID,
				ExecuteAt:  next,
				State:      core_scheduling.StateProcessing,
			}
			sched := &mockScheduler{scheduledActions: []core_scheduling.ScheduledAction{tomorrow, overdueLegacy}}
			h := tc.newHandler(sched)

			if err := h.Reconcile(ctx); err != nil {
				t.Fatalf("Reconcile error = %v", err)
			}
			if len(sched.scheduledActions) != 2 {
				t.Fatalf("expected no new reservations, got %+v", sched.scheduledActions)
			}
			if len(sched.requeuedActions) != 1 || sched.requeuedActions[0].ID != overdueLegacy.ID {
				t.Fatalf("expected only legacy overdue requeued, got %+v", sched.requeuedActions)
			}
		})

		t.Run(tc.name+"/propagates overdue requeue error and ignores terminal", func(t *testing.T) {
			requeueErr := errors.New("valkey zadd failed")
			overdue := core_scheduling.ScheduledAction{
				ID:         tc.actionID(overdueAt) + ":overdue",
				ActionType: tc.actionType,
				ActorID:    tc.actorID,
				ExecuteAt:  overdueAt,
				State:      core_scheduling.StatePending,
			}
			sched := &mockScheduler{
				scheduledActions: []core_scheduling.ScheduledAction{overdue},
				requeueErr:       requeueErr,
			}
			if err := tc.newHandler(sched).Reconcile(ctx); !errors.Is(err, requeueErr) {
				t.Fatalf("requeue error = %v, want %v", err, requeueErr)
			}

			terminal := core_scheduling.ScheduledAction{
				ID:         tc.actionID(overdueAt) + ":done",
				ActionType: tc.actionType,
				ActorID:    tc.actorID,
				ExecuteAt:  overdueAt,
				State:      core_scheduling.StateCompleted,
			}
			termSched := &mockScheduler{scheduledActions: []core_scheduling.ScheduledAction{terminal}}
			if err := tc.newHandler(termSched).Reconcile(ctx); err != nil {
				t.Fatalf("Reconcile error = %v", err)
			}
			if len(termSched.requeuedActions) != 0 {
				t.Fatalf("expected no RequeuePending for terminal action, got %+v", termSched.requeuedActions)
			}
		})
	}
}
