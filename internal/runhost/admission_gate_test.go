package runhost

import (
	"context"
	"errors"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
)

func TestAdmissionGate(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("backend unavailable")

	t.Run("admits when no source is busy", func(t *testing.T) {
		gate := NewAdmissionGate(
			BusySource{Kind: "home", Busy: func(context.Context, string) (bool, error) { return false, nil }},
			BusySource{Kind: "nil-fn"},
			BusySource{Kind: "pvp", Busy: func(context.Context, string) (bool, error) { return false, nil }},
		)
		if err := gate.Check(ctx, "hero"); err != nil {
			t.Fatalf("Check = %v, want nil", err)
		}
	})

	t.Run("rejects with ErrBusy and skips excluded kinds", func(t *testing.T) {
		var calls []string
		gate := NewAdmissionGate(
			BusySource{Kind: "home", Busy: func(_ context.Context, actor string) (bool, error) {
				calls = append(calls, "home:"+actor)
				return false, nil
			}},
			BusySource{Kind: "pvp", Busy: func(_ context.Context, actor string) (bool, error) {
				calls = append(calls, "pvp:"+actor)
				return true, nil
			}},
			BusySource{Kind: "gvg", Busy: func(_ context.Context, actor string) (bool, error) {
				calls = append(calls, "gvg:"+actor)
				return false, nil
			}},
		)

		if err := gate.Check(ctx, "hero"); !errors.Is(err, ErrBusy) {
			t.Fatalf("Check = %v, want ErrBusy", err)
		}

		calls = nil
		if err := gate.CheckExcept("pvp")(ctx, "hero"); err != nil {
			t.Fatalf("CheckExcept(pvp) = %v, want nil", err)
		}
		if len(calls) != 2 || calls[0] != "home:hero" || calls[1] != "gvg:hero" {
			t.Fatalf("CheckExcept(pvp) calls = %v, want [home:hero gvg:hero]", calls)
		}

		if err := gate.CheckExcept("gvg")(ctx, "hero"); !errors.Is(err, ErrBusy) {
			t.Fatalf("CheckExcept(gvg) = %v, want ErrBusy", err)
		}
	})

	t.Run("propagates source errors without masking", func(t *testing.T) {
		gate := NewAdmissionGate(
			BusySource{Kind: "home", Busy: func(context.Context, string) (bool, error) { return false, boom }},
			BusySource{Kind: "pvp", Busy: func(context.Context, string) (bool, error) {
				t.Fatal("subsequent source must not run after error")
				return false, nil
			}},
		)
		if err := gate.Check(ctx, "hero"); !errors.Is(err, boom) {
			t.Fatalf("Check = %v, want %v", err, boom)
		}
	})
}

type penaltyReadStore struct {
	Store[testRun]
	facts *ActorRun
	err   error
}

func (s penaltyReadStore) FindPenalty(_ context.Context, actor string) (*ActorRun, error) {
	if actor != "target" {
		return nil, errors.New("wrong actor")
	}
	return s.facts, s.err
}

func TestPendingSleepPenalty(t *testing.T) {
	ctx := context.Background()
	until := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	wantErr := errors.New("penalty store down")

	for _, tc := range []struct {
		name        string
		facts       *ActorRun
		err         error
		wantUntil   time.Time
		wantPending bool
		wantErr     error
	}{
		{name: "none"},
		{
			name:        "pending deadline",
			facts:       &ActorRun{Recipient: Recipient{PenaltyUntil: until, TimerPending: true}},
			wantUntil:   until,
			wantPending: true,
		},
		{
			name:      "projected deadline",
			facts:     &ActorRun{Recipient: Recipient{PenaltyUntil: until, TimerPending: false}},
			wantUntil: until,
		},
		{name: "store error", err: wantErr, wantErr: wantErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &Service[testRun, *testRun]{cfg: Config[testRun]{Store: penaltyReadStore{facts: tc.facts, err: tc.err}}}
			gotUntil, gotPending, err := s.PendingSleepPenalty(ctx, "target")
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if !gotUntil.Equal(tc.wantUntil) || gotPending != tc.wantPending {
				t.Fatalf("got (%s, %v), want (%s, %v)", gotUntil, gotPending, tc.wantUntil, tc.wantPending)
			}
		})
	}
}

type timeoutPenaltyStore struct {
	Store[testRun]
	run        *testRun
	savedRecip map[string]Recipient
}

func (s *timeoutPenaltyStore) WithRunForUpdate(ctx context.Context, _ string, _ bool, fn func(context.Context) error) error {
	return fn(ctx)
}

func (s *timeoutPenaltyStore) FindRun(context.Context, string) (*testRun, error) {
	return s.run, nil
}

func (s *timeoutPenaltyStore) SaveRunRecipient(_ context.Context, _, actor string, r Recipient) error {
	if s.savedRecip == nil {
		s.savedRecip = make(map[string]Recipient)
	}
	s.savedRecip[actor] = r
	return nil
}

func (s *timeoutPenaltyStore) SaveRun(_ context.Context, run testRun, _ int) error {
	s.run = &run
	return nil
}

type lockChars struct {
	Characters
}

func (lockChars) FindByIDForUpdate(_ context.Context, id string) (corecharacter.Character, error) {
	return corecharacter.Character{ID: id}, nil
}

type spySleepPenalty struct {
	category string
	actor    string
	until    time.Time
	calls    int
}

func (p *spySleepPenalty) ExtendLockUntil(_ context.Context, category, targetID string, until time.Time) error {
	p.calls++
	p.category = category
	p.actor = targetID
	p.until = until
	return nil
}

func TestRecoverTimeoutProjectsCategorySleepDirectly(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	until := now.Add(45 * time.Minute)
	run := &testRun{
		State: State{
			ID:       "run-1",
			Version:  2,
			TimedOut: true,
			Roster:   []string{"hero"},
			Recipients: map[string]Recipient{
				"hero": {PlayerID: "owner", PenaltyUntil: until, TimerPending: true},
			},
		},
	}
	store := &timeoutPenaltyStore{run: run}
	penalty := &spySleepPenalty{}
	svc := &Service[testRun, *testRun]{
		cfg: Config[testRun]{
			Common: Common{
				Characters: lockChars{},
				Clock:      fixedClock{now: now},
				Penalty:    penalty,
			},
			Store: store,
		},
	}

	if err := svc.recoverTimeout(context.Background(), "run-1", nil); err != nil {
		t.Fatalf("recoverTimeout = %v", err)
	}
	if penalty.calls != 1 || penalty.category != timer.CategorySleep || penalty.actor != "hero" || !penalty.until.Equal(until) {
		t.Fatalf("ExtendLockUntil got calls=%d category=%q actor=%q until=%s, want 1 %q hero %s",
			penalty.calls, penalty.category, penalty.actor, penalty.until, timer.CategorySleep, until)
	}
	if store.savedRecip["hero"].TimerPending {
		t.Fatal("TimerPending was not cleared after projection")
	}
}
