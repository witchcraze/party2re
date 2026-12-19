package scheduling

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"
)

type stubReservationScheduler struct {
	actions    []ScheduledAction
	requeued   []ScheduledAction
	scheduled  []ScheduledAction
	findErr    error
	requeueErr error
	schedErr   error
}

func (s *stubReservationScheduler) FindPendingByActorID(context.Context, string) ([]ScheduledAction, error) {
	if s.findErr != nil {
		return nil, s.findErr
	}
	return s.actions, nil
}

func (s *stubReservationScheduler) RequeuePending(_ context.Context, action ScheduledAction) error {
	if s.requeueErr != nil {
		return s.requeueErr
	}
	s.requeued = append(s.requeued, action)
	return nil
}

func (s *stubReservationScheduler) ScheduleWithID(_ context.Context, id, actionType, actorID string, params map[string]string, executeAt time.Time) error {
	if s.schedErr != nil {
		return s.schedErr
	}
	s.scheduled = append(s.scheduled, ScheduledAction{
		ID:         id,
		ActionType: actionType,
		ActorID:    actorID,
		Params:     maps.Clone(params),
		ExecuteAt:  executeAt,
		State:      StatePending,
	})
	return nil
}

func TestHasReservation(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	next := now.Add(time.Hour)
	overdue := now.Add(-time.Minute)
	req := Reservation{
		ActionType: "target",
		ActorID:    "actor",
		ExecuteAt:  next,
	}

	t.Run("missing returns false and requeues overdue without scheduling", func(t *testing.T) {
		sched := &stubReservationScheduler{
			actions: []ScheduledAction{
				{ID: "overdue", ActionType: "target", ActorID: "actor", ExecuteAt: overdue, State: StatePending},
				{ID: "other", ActionType: "other", ActorID: "actor", ExecuteAt: next, State: StatePending},
			},
		}
		found, err := HasReservation(context.Background(), sched, now, req)
		if err != nil {
			t.Fatalf("HasReservation: %v", err)
		}
		if found {
			t.Fatal("found = true, want false")
		}
		if len(sched.requeued) != 1 || sched.requeued[0].ID != "overdue" {
			t.Fatalf("requeued = %+v, want only overdue", sched.requeued)
		}
		if len(sched.scheduled) != 0 {
			t.Fatalf("unexpected scheduled: %+v", sched.scheduled)
		}
	})

	t.Run("pending match returns true and requeues it", func(t *testing.T) {
		sched := &stubReservationScheduler{
			actions: []ScheduledAction{
				{ID: "pend", ActionType: "target", ActorID: "actor", ExecuteAt: next, State: StatePending},
			},
		}
		found, err := HasReservation(context.Background(), sched, now, req)
		if err != nil {
			t.Fatalf("HasReservation: %v", err)
		}
		if !found {
			t.Fatal("found = false, want true")
		}
		if len(sched.requeued) != 1 || sched.requeued[0].ID != "pend" || len(sched.scheduled) != 0 {
			t.Fatalf("requeued=%+v scheduled=%+v", sched.requeued, sched.scheduled)
		}
	})

	t.Run("processing match returns true without requeuing matching pending", func(t *testing.T) {
		sched := &stubReservationScheduler{
			actions: []ScheduledAction{
				{ID: "pend", ActionType: "target", ActorID: "actor", ExecuteAt: next, State: StatePending},
				{ID: "proc", ActionType: "target", ActorID: "actor", ExecuteAt: next, State: StateProcessing},
			},
		}
		found, err := HasReservation(context.Background(), sched, now, req)
		if err != nil {
			t.Fatalf("HasReservation: %v", err)
		}
		if !found {
			t.Fatal("found = false, want true")
		}
		if len(sched.requeued) != 0 || len(sched.scheduled) != 0 {
			t.Fatalf("requeued=%+v scheduled=%+v, want empty", sched.requeued, sched.scheduled)
		}
	})
}

func TestReserve_ParamsPropagation(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	next := now.Add(time.Hour)

	t.Run("non-nil params", func(t *testing.T) {
		sched := &stubReservationScheduler{}
		err := Reserve(context.Background(), sched, now, Reservation{
			ActionType: "party2:ranking:refresh",
			ActorID:    "ranking:daily",
			IDPrefix:   "ranking:daily_refresh:2026-12-18",
			Params:     map[string]string{"ranking_type": "all"},
			ExecuteAt:  next,
		})
		if err != nil {
			t.Fatalf("Reserve: %v", err)
		}
		if len(sched.scheduled) != 1 {
			t.Fatalf("scheduled = %d, want 1", len(sched.scheduled))
		}
		got := sched.scheduled[0]
		if !strings.HasPrefix(got.ID, "ranking:daily_refresh:2026-12-18:") {
			t.Fatalf("unexpected ID %q", got.ID)
		}
		if got.Params["ranking_type"] != "all" {
			t.Fatalf("params = %v, want ranking_type=all", got.Params)
		}
	})

	t.Run("nil params", func(t *testing.T) {
		sched := &stubReservationScheduler{}
		err := Reserve(context.Background(), sched, now, Reservation{
			ActionType: "party2:ranking:rotate_weekly",
			ActorID:    "ranking:weekly",
			IDPrefix:   "ranking:weekly_rotate:2026-12-20",
			ExecuteAt:  next,
		})
		if err != nil {
			t.Fatalf("Reserve: %v", err)
		}
		if len(sched.scheduled) != 1 || sched.scheduled[0].Params != nil {
			t.Fatalf("scheduled = %+v, want 1 entry with nil params", sched.scheduled)
		}
	})
}

func TestReserve_ExistingStatePrecedenceAndOverdueRequeue(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	next := now.Add(time.Hour)
	overdue := now.Add(-time.Minute)

	proc := ScheduledAction{
		ID:         "proc",
		ActionType: "target",
		ActorID:    "actor",
		ExecuteAt:  next,
		State:      StateProcessing,
	}
	pend := ScheduledAction{
		ID:         "pend",
		ActionType: "target",
		ActorID:    "actor",
		ExecuteAt:  next,
		State:      StatePending,
	}
	overdueAction := ScheduledAction{
		ID:         "overdue",
		ActionType: "target",
		ActorID:    "actor",
		ExecuteAt:  overdue,
		State:      StatePending,
	}
	otherType := ScheduledAction{
		ID:         "other",
		ActionType: "other",
		ActorID:    "actor",
		ExecuteAt:  overdue,
		State:      StatePending,
	}

	t.Run("processing alone suppresses requeue and enqueue", func(t *testing.T) {
		sched := &stubReservationScheduler{actions: []ScheduledAction{proc, overdueAction, otherType}}
		if err := Reserve(context.Background(), sched, now, Reservation{
			ActionType: "target",
			ActorID:    "actor",
			IDPrefix:   "prefix",
			ExecuteAt:  next,
		}); err != nil {
			t.Fatalf("Reserve: %v", err)
		}
		if len(sched.scheduled) != 0 {
			t.Fatalf("unexpected scheduled: %+v", sched.scheduled)
		}
		if len(sched.requeued) != 1 || sched.requeued[0].ID != "overdue" {
			t.Fatalf("requeued = %+v, want only overdue", sched.requeued)
		}
	})

	for _, tc := range []struct {
		name    string
		actions []ScheduledAction
	}{
		{name: "pending then processing", actions: []ScheduledAction{pend, proc}},
		{name: "processing then pending", actions: []ScheduledAction{proc, pend}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sched := &stubReservationScheduler{actions: tc.actions}
			if err := Reserve(context.Background(), sched, now, Reservation{
				ActionType: "target",
				ActorID:    "actor",
				IDPrefix:   "prefix",
				ExecuteAt:  next,
			}); err != nil {
				t.Fatalf("Reserve: %v", err)
			}
			if len(sched.requeued) != 0 || len(sched.scheduled) != 0 {
				t.Fatalf("expected no requeue or schedule when processing exists, got requeued=%+v scheduled=%+v", sched.requeued, sched.scheduled)
			}
		})
	}

	t.Run("pending at target requeues without enqueueing", func(t *testing.T) {
		sched := &stubReservationScheduler{actions: []ScheduledAction{pend, otherType}}
		if err := Reserve(context.Background(), sched, now, Reservation{
			ActionType: "target",
			ActorID:    "actor",
			IDPrefix:   "prefix",
			ExecuteAt:  next,
		}); err != nil {
			t.Fatalf("Reserve: %v", err)
		}
		if len(sched.requeued) != 1 || sched.requeued[0].ID != "pend" || len(sched.scheduled) != 0 {
			t.Fatalf("requeued=%+v scheduled=%+v", sched.requeued, sched.scheduled)
		}
	})
}

func TestReserve_PropagatesErrors(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	next := now.Add(time.Hour)
	req := Reservation{
		ActionType: "target",
		ActorID:    "actor",
		IDPrefix:   "prefix",
		ExecuteAt:  next,
	}

	findErr := errors.New("find failed")
	if err := Reserve(context.Background(), &stubReservationScheduler{findErr: findErr}, now, req); !errors.Is(err, findErr) {
		t.Fatalf("expected findErr, got %v", err)
	}

	requeueErr := errors.New("requeue failed")
	sched := &stubReservationScheduler{
		actions:    []ScheduledAction{{ID: "pend", ActionType: "target", ActorID: "actor", ExecuteAt: next, State: StatePending}},
		requeueErr: requeueErr,
	}
	if err := Reserve(context.Background(), sched, now, req); !errors.Is(err, requeueErr) {
		t.Fatalf("expected requeueErr for target pending, got %v", err)
	}

	schedOverdue := &stubReservationScheduler{
		actions:    []ScheduledAction{{ID: "overdue", ActionType: "target", ActorID: "actor", ExecuteAt: now, State: StatePending}},
		requeueErr: requeueErr,
	}
	if err := Reserve(context.Background(), schedOverdue, now, req); !errors.Is(err, requeueErr) {
		t.Fatalf("expected requeueErr for overdue pending, got %v", err)
	}

	schedErr := errors.New("schedule failed")
	if err := Reserve(context.Background(), &stubReservationScheduler{schedErr: schedErr}, now, req); !errors.Is(err, schedErr) {
		t.Fatalf("expected schedErr, got %v", err)
	}
}
