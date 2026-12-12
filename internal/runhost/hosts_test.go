package runhost_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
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

func (h *routedHost) GetRunReceipt(_ context.Context, cmd runhost.Command) (*runhost.Receipt, error) {
	h.calls = append(h.calls, "receipt:"+cmd.RunID)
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

func (h *routedHost) AdmitSpectator(_ context.Context, roomID, password string) error {
	if !h.runs[roomID] {
		return runhost.ErrNotFound
	}
	if password != "pw" {
		return runhost.ErrInvalidPassword
	}
	return nil
}

func (h *routedHost) SpectateRoom(_ context.Context, _, roomID string) (*runhost.Spectation, error) {
	if !h.runs[roomID] {
		return nil, nil
	}
	return &runhost.Spectation{RunID: roomID}, nil
}

func (h *routedHost) Speak(_ context.Context, speech runhost.Speech) error {
	if !h.runs[speech.RoomID] {
		return runhost.ErrNotFound
	}
	h.calls = append(h.calls, "speak:"+speech.RoomID)
	return nil
}

func (h *routedHost) RecordInvite(_ context.Context, inv runhost.Invite) error {
	h.calls = append(h.calls, "invite:"+inv.RunID)
	return nil
}

// Spectating asks each kind's host in turn; the host holding the room decides.
func TestHostsRouteSpectatingByRoom(t *testing.T) {
	ctx := context.Background()
	hosts := runhost.Hosts{&routedHost{runs: map[string]bool{"n": true}}, &routedHost{runs: map[string]bool{"p": true}}}
	if err := hosts.AdmitSpectator(ctx, "p", "pw"); err != nil {
		t.Fatal(err)
	}
	if err := hosts.AdmitSpectator(ctx, "p", "bad"); !errors.Is(err, runhost.ErrInvalidPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	if err := hosts.AdmitSpectator(ctx, "gone", "pw"); !errors.Is(err, runhost.ErrNotFound) {
		t.Fatalf("missing room: %v", err)
	}
	if view, err := hosts.SpectateRoom(ctx, "viewer", "p"); err != nil || view == nil || view.RunID != "p" {
		t.Fatalf("spectate p: %+v %v", view, err)
	}
	if view, err := hosts.SpectateRoom(ctx, "viewer", "gone"); err != nil || view != nil {
		t.Fatalf("spectate gone: %+v %v", view, err)
	}
	if err := hosts.Speak(ctx, runhost.Speech{RoomID: "p"}); err != nil || !slices.Equal(hosts[1].(*routedHost).calls, []string{"speak:p"}) {
		t.Fatalf("speak p: %v", err)
	}
	if err := hosts.Speak(ctx, runhost.Speech{RoomID: "gone"}); !errors.Is(err, runhost.ErrNotFound) {
		t.Fatalf("speak gone: %v", err)
	}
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
	if _, err := hosts.GetRunReceipt(ctx, runhost.Command{RunID: "p", ID: "k"}); err != nil {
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
	candidates []runhost.IdleCandidate
	cancel     context.CancelFunc
	calls      int
}

func (s *cancelSweepStore) ListIdleCandidates(_ context.Context, _ string, _ time.Time, afterRunID string, limit int) ([]runhost.IdleCandidate, error) {
	var out []runhost.IdleCandidate
	for _, c := range s.candidates {
		if c.ID > afterRunID {
			out = append(out, c)
			if len(out) == limit {
				break
			}
		}
	}
	return out, nil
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
	store := &cancelSweepStore{
		candidates: []runhost.IdleCandidate{
			{ID: "run-1", HasMembers: true},
			{ID: "run-2", HasMembers: true},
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

type retireStore struct {
	runhost.Store[sysRun]
	retention time.Duration
	limit     int
	err       error
}

func (s *retireStore) ListIdleCandidates(context.Context, string, time.Time, string, int) ([]runhost.IdleCandidate, error) {
	return nil, nil
}

func (s *retireStore) RetireDisposedRuns(_ context.Context, retention time.Duration, limit int) error {
	s.retention, s.limit = retention, limit
	return s.err
}

// Each tick retires one bounded batch after the 24-hour window (decision #2891) and reports store errors.
func TestSweepIdleRetiresDisposedRuns(t *testing.T) {
	store := &retireStore{err: errors.New("store down")}
	deps := &noopSweepDeps{}
	svc, err := runhost.NewService[sysRun, *sysRun](runhost.Config[sysRun]{
		Kind: "normal", Store: store, Characters: deps, Builder: deps, Settler: deps,
		Clock: &sysClock{}, Penalty: sysPenalty{}, Room: sysRoom{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SweepIdle(context.Background()); !errors.Is(err, store.err) {
		t.Fatalf("SweepIdle error = %v, want store error", err)
	}
	if store.retention != 24*time.Hour || store.limit <= 0 {
		t.Fatalf("retire(%v, %d), want 24h and a positive bound", store.retention, store.limit)
	}
}

type cursorSweepStore struct {
	runhost.Store[sysRun]
	candidates []runhost.IdleCandidate
	failing    map[string]bool
	queries    []string
	swept      []string
}

func (s *cursorSweepStore) ListIdleCandidates(_ context.Context, _ string, _ time.Time, afterRunID string, limit int) ([]runhost.IdleCandidate, error) {
	s.queries = append(s.queries, afterRunID)
	var out []runhost.IdleCandidate
	for _, c := range s.candidates {
		if c.ID > afterRunID {
			out = append(out, c)
			if len(out) == limit {
				break
			}
		}
	}
	return out, nil
}

func (s *cursorSweepStore) WithRunForUpdate(_ context.Context, id string, _ bool, _ func(context.Context) error) error {
	if s.failing[id] {
		return errors.New("persistent candidate failure")
	}
	s.swept = append(s.swept, id)
	return nil
}

func (s *cursorSweepStore) RetireDisposedRuns(context.Context, time.Duration, int) error { return nil }

// A full batch of persistently failing candidates must advance the cursor so later due rooms are not starved.
func TestSweepIdleCursorProgressesPastFailingBatch(t *testing.T) {
	ctx := context.Background()
	store := &cursorSweepStore{failing: map[string]bool{}}
	for i := 1; i <= 55; i++ {
		id := fmt.Sprintf("run-%03d", i)
		if i <= 50 {
			store.failing[id] = true
		}
		store.candidates = append(store.candidates, runhost.IdleCandidate{
			ID:         id,
			HasMembers: i != 55,
			Retained:   i == 55,
		})
	}
	deps := &noopSweepDeps{}
	svc, err := runhost.NewService[sysRun, *sysRun](runhost.Config[sysRun]{
		Kind: "normal", Store: store, Characters: deps, Builder: deps, Settler: deps,
		Clock: &sysClock{}, Penalty: sysPenalty{}, Room: sysRoom{},
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := svc.SweepIdle(ctx); err == nil {
		t.Fatal("first tick hid failing batch")
	}
	if len(store.swept) != 0 {
		t.Fatalf("first tick swept %v, want none", store.swept)
	}

	if err := svc.SweepIdle(ctx); err != nil {
		t.Fatalf("second tick error = %v", err)
	}
	wantSwept := []string{"run-051", "run-051", "run-052", "run-052", "run-053", "run-053", "run-054", "run-054", "run-055"}
	if fmt.Sprint(store.swept) != fmt.Sprint(wantSwept) {
		t.Fatalf("second tick swept = %v, want %v", store.swept, wantSwept)
	}

	// Simulate those 55->50 drained tail candidates being removed; next tick wraps cleanly from ""
	// even if cursor was still at a tail boundary.
	if err := svc.SweepIdle(ctx); err == nil {
		t.Fatal("third tick did not wrap back to failing head")
	}
	wantQueries := []string{"", "run-050", ""}
	if fmt.Sprint(store.queries) != fmt.Sprint(wantQueries) {
		t.Fatalf("queries = %v, want %v", store.queries, wantQueries)
	}

	// Tick 3 left the cursor at "run-050". Drop the tail so the next tick sees
	// an empty page after "run-050" and wraps immediately to "" in the same tick.
	store.candidates = store.candidates[:1]
	store.failing["run-001"] = false
	store.swept = nil
	store.queries = nil
	if err := svc.SweepIdle(ctx); err != nil {
		t.Fatalf("wraparound tick error = %v", err)
	}
	if !slices.Equal(store.queries, []string{"run-050", ""}) || !slices.Equal(store.swept, []string{"run-001", "run-001"}) {
		t.Fatalf("wraparound queries=%q swept=%q", store.queries, store.swept)
	}
}
