package runhost_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/runhost"
)

type routedHost struct {
	runs  map[string]bool
	actor string
	calls []string
}

func (h *routedHost) Command(_ context.Context, cmd runhost.Command) (runhost.Receipt, error) {
	h.calls = append(h.calls, "command:"+cmd.RunID)
	return runhost.Receipt{Command: cmd}, nil
}

func (h *routedHost) GetRunReceipt(_ context.Context, _, _, runID, _ string) (*runhost.Receipt, error) {
	h.calls = append(h.calls, "receipt:"+runID)
	return nil, nil
}

func (h *routedHost) ObserveRun(_ context.Context, _, actor string) (*runhost.Observation, error) {
	if actor != h.actor {
		return nil, nil
	}
	return &runhost.Observation{}, nil
}

func (h *routedHost) RecoverTimeout(_ context.Context, _, _, runID string) error {
	h.calls = append(h.calls, "recover:"+runID)
	return nil
}

func (h *routedHost) OwnsRun(_ context.Context, runID string) (bool, error) {
	return h.runs[runID], nil
}

// Commands reach the host owning the run's kind; a run no host owns (disposed
// or unrouted) falls back to the first host, which replays or rejects it.
func TestHostsRouteByRunKind(t *testing.T) {
	ctx := context.Background()
	normal := &routedHost{runs: map[string]bool{"n": true}, actor: "walker"}
	pvp := &routedHost{runs: map[string]bool{"p": true}, actor: "fighter"}
	hosts := runhost.Hosts{normal, pvp}
	for _, id := range []string{"p", "n", "gone"} {
		if _, err := hosts.Command(ctx, runhost.Command{RunID: id}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := hosts.GetRunReceipt(ctx, "", "", "p", "k"); err != nil {
		t.Fatal(err)
	}
	if err := hosts.RecoverTimeout(ctx, "", "", "p"); err != nil {
		t.Fatal(err)
	}
	if got := pvp.calls; len(got) != 3 || got[0] != "command:p" || got[1] != "receipt:p" || got[2] != "recover:p" {
		t.Fatalf("pvp host calls = %v", got)
	}
	if got := normal.calls; len(got) != 2 || got[0] != "command:n" || got[1] != "command:gone" {
		t.Fatalf("normal host calls = %v", got)
	}
	for actor, want := range map[string]bool{"walker": true, "fighter": true, "idle": false} {
		if obs, err := hosts.ObserveRun(ctx, "", actor); err != nil || (obs != nil) != want {
			t.Fatalf("ObserveRun(%s) = %v, %v", actor, obs, err)
		}
	}
	if _, err := (runhost.Hosts{}).Command(ctx, runhost.Command{RunID: "p"}); err != runhost.ErrUnavailable {
		t.Fatalf("empty hosts = %v", err)
	}
}

type cancelSweepStore struct {
	runhost.Store[sysRun]
	runs   []runhost.State
	cancel context.CancelFunc
	calls  int
}

func (s *cancelSweepStore) ListRuns(context.Context, string) ([]runhost.State, error) {
	return s.runs, nil
}

func (s *cancelSweepStore) WithRunForUpdate(ctx context.Context, _ string, _ bool, _ func(context.Context) error) error {
	s.calls++
	if s.calls == 1 {
		s.cancel()
	}
	return ctx.Err()
}

type noopSweepDeps struct {
	runhost.Characters
	runhost.ActorBuilder
	runhost.Settler
}

func TestSweepIdleStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	clock := &sysClock{}
	clock.nanos.Store(time.Unix(3600, 0).UnixNano())
	stale := time.Unix(0, 0)
	store := &cancelSweepStore{
		runs: []runhost.State{
			{ID: "run-1", Roster: []string{"char-1"}, LastActivity: stale},
			{ID: "run-2", Roster: []string{"char-2"}, LastActivity: stale},
		},
		cancel: cancel,
	}
	deps := &noopSweepDeps{}
	svc, err := runhost.NewService[sysRun, *sysRun](runhost.Config[sysRun]{
		Kind:       "normal",
		Store:      store,
		Characters: deps,
		Builder:    deps,
		Settler:    deps,
		Clock:      clock,
		Penalty:    sysPenalty{},
		Room:       sysRoom{},
	})
	if err != nil {
		t.Fatal(err)
	}

	err = svc.SweepIdle(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("SweepIdle error = %v, want context.Canceled", err)
	}
	if store.calls != 1 {
		t.Fatalf("WithRunForUpdate calls = %d, want 1", store.calls)
	}
}
