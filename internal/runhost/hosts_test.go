package runhost_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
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

func (*routedHost) LeaveRoom(context.Context, string, string, string) (*runhost.DeliveryOutcome, error) {
	return nil, nil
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

// Spectating asks each kind's runs, then its waiting rooms; the first holding
// the room decides.
func TestHostsRouteSpectatingByRoom(t *testing.T) {
	ctx := context.Background()
	hosts := runhost.Hosts{&routedHost{runs: map[string]bool{"n": true}}, &routedHost{runs: map[string]bool{"p": true}}}
	waiting := runhost.WaitingRooms(func(_ context.Context, roomID string) (*runhost.WaitingRoom, error) {
		switch roomID {
		case "open", "closed", "p":
			return &runhost.WaitingRoom{
				Spectation: runhost.Spectation{
					Name:   roomID,
					Actors: []runhost.ObservedActor{{ID: "member", Name: "Member"}},
				},
				AllowSpectators: roomID != "closed",
			}, nil
		}
		return nil, nil
	})
	rooms := runhost.SpectatedRooms{hosts[0], hosts[1], waiting}
	if err := rooms.AdmitSpectator(ctx, "p", "pw"); err != nil {
		t.Fatal(err)
	}
	if err := rooms.AdmitSpectator(ctx, "p", "bad"); !errors.Is(err, runhost.ErrInvalidPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	if err := rooms.AdmitSpectator(ctx, "open", "any"); err != nil {
		t.Fatalf("waiting room: %v", err)
	}
	if err := rooms.AdmitSpectator(ctx, "closed", ""); !errors.Is(err, runhost.ErrSpectatorsNotAllowed) {
		t.Fatalf("closed waiting room: %v", err)
	}
	if err := rooms.AdmitSpectator(ctx, "gone", "pw"); !errors.Is(err, runhost.ErrNotFound) {
		t.Fatalf("missing room: %v", err)
	}
	if view, err := rooms.SpectateRoom(ctx, "viewer", "open"); err != nil || view == nil || view.Name != "open" || view.RunID != "" {
		t.Fatalf("spectate waiting room: %+v %v", view, err)
	}
	if view, err := rooms.SpectateRoom(ctx, "member", "open"); err != nil || view != nil {
		t.Fatalf("member spectated waiting room: %+v %v", view, err)
	}
	if view, err := rooms.SpectateRoom(ctx, "viewer", "closed"); err != nil || view != nil {
		t.Fatalf("spectate closed waiting room: %+v %v", view, err)
	}
	if view, err := rooms.SpectateRoom(ctx, "viewer", "p"); err != nil || view == nil || view.RunID != "p" {
		t.Fatalf("spectate p: %+v %v", view, err)
	}
	if view, err := rooms.SpectateRoom(ctx, "viewer", "gone"); err != nil || view != nil {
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
	if _, err := (runhost.Hosts{}).Command(ctx, runhost.Command{RunID: "p"}); !errors.Is(err, runhost.ErrMissingDependency) {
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
	runhost.Inventories
	runhost.ActorBuilder
	runhost.Settler
}

// noopCommon supplies every required dependency for tests that reach none of them.
func noopCommon(clock runhost.Clock) runhost.Common {
	deps := &noopSweepDeps{}
	return runhosttest.WithStubs(runhost.Common{
		Characters: deps, Inventories: deps, Builder: deps, Settler: deps, Clock: clock, Penalty: sysPenalty{},
		Jobs:        struct{ job.DefinitionProvider }{},
		ExitEffects: func(context.Context, string) (*runhost.DeliveryOutcome, error) { return nil, nil },
	})
}

func TestNewServiceRequiresDependencies(t *testing.T) {
	for name, drop := range map[string]func(*runhost.Config[sysRun]){
		"kind":         func(c *runhost.Config[sysRun]) { c.Kind = "" },
		"store":        func(c *runhost.Config[sysRun]) { c.Store = nil },
		"characters":   func(c *runhost.Config[sysRun]) { c.Characters = nil },
		"inventories":  func(c *runhost.Config[sysRun]) { c.Inventories = nil },
		"builder":      func(c *runhost.Config[sysRun]) { c.Builder = nil },
		"settler":      func(c *runhost.Config[sysRun]) { c.Settler = nil },
		"jobs":         func(c *runhost.Config[sysRun]) { c.Jobs = nil },
		"exit effects": func(c *runhost.Config[sysRun]) { c.ExitEffects = nil },
		"clock":        func(c *runhost.Config[sysRun]) { c.Clock = nil },
		"penalty":      func(c *runhost.Config[sysRun]) { c.Penalty = nil },
		"room":         func(c *runhost.Config[sysRun]) { c.Room = nil },
		"asset runner": func(c *runhost.Config[sysRun]) { c.JobAssetRunner = nil },
		"helpers":      func(c *runhost.Config[sysRun]) { c.JobAssetHelpers = nil },
		"depots":       func(c *runhost.Config[sysRun]) { c.JobAssetDepots = nil },
		"equipment":    func(c *runhost.Config[sysRun]) { c.JobAssetEquipment = nil },
		"activity":     func(c *runhost.Config[sysRun]) { c.Activity = nil },
		"action wait":  func(c *runhost.Config[sysRun]) { c.ActionWait = nil },
		"quest names":  func(c *runhost.Config[sysRun]) { c.Names = nil },
		"waiting log":  func(c *runhost.Config[sysRun]) { c.WaitingLog = nil },
		"check entry":  func(c *runhost.Config[sysRun]) { c.CheckEntry = nil },
		"blessings":    func(c *runhost.Config[sysRun]) { c.Blessings = nil },
		"appearances":  func(c *runhost.Config[sysRun]) { c.Appearances = nil },
		"combat room":  func(c *runhost.Config[sysRun]) { c.CombatRoom = nil },
		"observation":  func(c *runhost.Config[sysRun]) { c.ObserveRoom = nil },
	} {
		cfg := runhost.Config[sysRun]{CombatRoom: runhost.PlainRoom[sysRun]{}, ObserveRoom: runhost.ObserveNothing[sysRun], Common: noopCommon(&sysClock{}), Kind: "normal", Store: &cancelSweepStore{}, Room: sysRoom{}}
		if _, err := runhost.NewService[sysRun](cfg); err != nil {
			t.Fatalf("complete config: %v", err)
		}
		drop(&cfg)
		if _, err := runhost.NewService[sysRun](cfg); !errors.Is(err, runhost.ErrMissingDependency) {
			t.Errorf("without %s: err = %v, want ErrMissingDependency", name, err)
		}
	}
}

// Join and Open need the kind's SystemRoom; a kind without one is miswired.
func TestSystemRunsRequireSystemRoom(t *testing.T) {
	svc, err := runhost.NewService[sysRun](runhost.Config[sysRun]{CombatRoom: runhost.PlainRoom[sysRun]{}, ObserveRoom: runhost.ObserveNothing[sysRun], Common: noopCommon(&sysClock{}), Kind: "normal", Store: &cancelSweepStore{}, Room: sysRoom{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Open(t.Context(), "slot", runhost.Admission{}, nil); !errors.Is(err, runhost.ErrMissingDependency) {
		t.Errorf("Open err = %v", err)
	}
	if _, err := svc.Join(t.Context(), "p", "a", "run", "key"); !errors.Is(err, runhost.ErrMissingDependency) {
		t.Errorf("Join err = %v", err)
	}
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
	svc, err := runhost.NewService[sysRun, *sysRun](runhost.Config[sysRun]{CombatRoom: runhost.PlainRoom[sysRun]{}, ObserveRoom: runhost.ObserveNothing[sysRun],
		Common: noopCommon(clock),
		Kind:   "normal",
		Store:  store,
		Room:   sysRoom{},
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
	svc, err := runhost.NewService[sysRun, *sysRun](runhost.Config[sysRun]{CombatRoom: runhost.PlainRoom[sysRun]{}, ObserveRoom: runhost.ObserveNothing[sysRun],
		Common: noopCommon(&sysClock{}),
		Kind:   "normal", Store: store, Room: sysRoom{},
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
	svc, err := runhost.NewService[sysRun, *sysRun](runhost.Config[sysRun]{CombatRoom: runhost.PlainRoom[sysRun]{}, ObserveRoom: runhost.ObserveNothing[sysRun],
		Common: noopCommon(&sysClock{}),
		Kind:   "normal", Store: store, Room: sysRoom{},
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

type deadlineSweepStore struct {
	runhost.Store[sysRun]
	candidates []runhost.IdleCandidate
	deadline   map[string]bool
	queries    []string
	attempted  []string
}

func (s *deadlineSweepStore) ListIdleCandidates(_ context.Context, _ string, _ time.Time, afterCursor string, limit int) ([]runhost.IdleCandidate, error) {
	s.queries = append(s.queries, afterCursor)
	var out []runhost.IdleCandidate
	for _, c := range s.candidates {
		cursor := c.Cursor
		if cursor == "" {
			cursor = c.ID
		}
		if cursor > afterCursor {
			out = append(out, c)
			if len(out) == limit {
				break
			}
		}
	}
	return out, nil
}

func (s *deadlineSweepStore) WithRunForUpdate(_ context.Context, id string, _ bool, _ func(context.Context) error) error {
	s.attempted = append(s.attempted, id)
	if s.deadline[id] {
		return context.DeadlineExceeded
	}
	return nil
}

func (s *deadlineSweepStore) RetireDisposedRuns(context.Context, time.Duration, int) error {
	return nil
}

func TestSweepIdleDeadlineAdvancesCursor(t *testing.T) {
	store := &deadlineSweepStore{
		candidates: []runhost.IdleCandidate{
			{ID: "run-1", Cursor: "0|2026-03-01T00:00:00.000000000|run-1", Retained: true},
			{ID: "run-2", Cursor: "0|2026-03-01T00:00:01.000000000|run-2", Retained: true},
		},
		deadline: map[string]bool{"run-1": true},
	}
	svc, err := runhost.NewService[sysRun, *sysRun](runhost.Config[sysRun]{CombatRoom: runhost.PlainRoom[sysRun]{}, ObserveRoom: runhost.ObserveNothing[sysRun],
		Common: noopCommon(&sysClock{}),
		Kind:   "normal", Store: store, Room: sysRoom{},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Pre-expired context stops before attempting run-1; run-1 stays eligible.
	expiredCtx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	if err := svc.SweepIdle(expiredCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("pre-expired tick error = %v, want context.DeadlineExceeded", err)
	}
	if len(store.attempted) != 0 {
		t.Fatalf("pre-expired tick attempted %v, want none", store.attempted)
	}

	// Tick 1: run-1 exhausts the tick deadline; run-2 is not attempted on this tick,
	// and the cursor advances past run-1.
	if err := svc.SweepIdle(context.Background()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("tick 1 error = %v, want context.DeadlineExceeded", err)
	}
	if !slices.Equal(store.attempted, []string{"run-1"}) {
		t.Fatalf("tick 1 attempted = %v, want [run-1]", store.attempted)
	}

	// Tick 2: starts after run-1 and sweeps run-2 even while run-1 still times out.
	store.attempted = nil
	if err := svc.SweepIdle(context.Background()); err != nil {
		t.Fatalf("tick 2 error = %v", err)
	}
	if !slices.Equal(store.attempted, []string{"run-2"}) {
		t.Fatalf("tick 2 attempted = %v, want [run-2]", store.attempted)
	}

	// Tick 3: cursor wrapped back to "", retrying run-1 now that contention cleared.
	store.candidates = store.candidates[:1]
	store.deadline["run-1"] = false
	store.attempted = nil
	if err := svc.SweepIdle(context.Background()); err != nil {
		t.Fatalf("tick 3 error = %v", err)
	}
	if !slices.Equal(store.attempted, []string{"run-1"}) {
		t.Fatalf("tick 3 attempted = %v, want [run-1]", store.attempted)
	}
	wantQueries := []string{"", "", "0|2026-03-01T00:00:00.000000000|run-1", ""}
	if !slices.Equal(store.queries, wantQueries) {
		t.Fatalf("queries = %q, want %q", store.queries, wantQueries)
	}
}
