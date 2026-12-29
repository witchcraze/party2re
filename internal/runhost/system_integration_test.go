package runhost_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/battletest"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
)

type sysRun struct{ runhost.State }

func (r *sysRun) Host() *runhost.State { return &r.State }

// sysRoom is a test system room: capacity, +20 Tired on join and a
// test-controlled retention answer.
type sysRoom struct {
	capacity int
	retain   *atomic.Bool
}

func (sysRoom) Prepare(*runhost.Admission) error                   { return nil }
func (sysRoom) AdmitMember(context.Context, *sysRun, string) error { return nil }
func (sysRoom) Open(context.Context, *sysRun) (func(context.Context) error, error) {
	return nil, nil
}
func (sysRoom) Actions() []string { return nil }
func (sysRoom) Act(context.Context, *sysRun, runhost.Command) (runhost.Effects, error) {
	return runhost.Effects{}, runhost.ErrInvalidAction
}
func (sysRoom) Exit(*sysRun, string) (runhost.Earnings, int, error) {
	return runhost.Earnings{}, 0, nil
}
func (sysRoom) Conditional(*sysRun) bool                           { return false }
func (room sysRoom) Retain(*sysRun) bool                           { return room.retain.Load() }
func (sysRoom) Banish(_ *sysRun, c *corecharacter.Character) error { c.AddTired(30); return nil }
func (room sysRoom) Join(r *sysRun, c *corecharacter.Character) error {
	if len(r.Roster) >= room.capacity {
		return runhost.ErrRoomFull
	}
	c.AddTired(20)
	return nil
}

type sysClock struct{ nanos atomic.Int64 }

func (c *sysClock) Now() time.Time { return time.Unix(0, c.nanos.Load()).UTC() }

type sysPenalty struct{}

func (sysPenalty) ExtendLockUntil(context.Context, string, string, time.Time) error { return nil }

// lossyStore reports one committed run transaction as failed (a lost acknowledgement)
// and can inject mid-transaction save or post-loss receipt-lookup failures in tests.
type lossyStore struct {
	runhost.Store[sysRun]
	lose                *atomic.Bool
	failSave            *atomic.Bool
	failRecoveryReceipt *atomic.Bool
	failReceipt         *atomic.Bool
	owned               map[string]bool
	// saved is the last run a command wrote, readable after disposal.
	saved *atomic.Pointer[sysRun]
}

func (s lossyStore) ListRuns(ctx context.Context, kind string) ([]runhost.State, error) {
	runs, err := s.Store.ListRuns(ctx, kind)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(runs, func(r runhost.State) bool { return !s.owned[r.ID] }), nil
}

// ListIdleCandidates keeps the idle sweep on this test's runs without scanning unrelated shared-DB rows.
func (s lossyStore) ListIdleCandidates(ctx context.Context, kind string, cutoff time.Time, afterCursor string, limit int) ([]runhost.IdleCandidate, error) {
	if limit <= 0 {
		return nil, nil
	}
	var items []runhost.State
	for id := range s.owned {
		run, err := s.Store.FindRun(ctx, id)
		if err != nil {
			return nil, err
		}
		if run == nil {
			continue
		}
		st := run.Host()
		if st.Kind != kind {
			continue
		}
		hasMembers := len(st.Roster) > 0
		if (hasMembers && (st.TimedOut || st.LastActivity.Before(cutoff))) || (!hasMembers && st.Retained && st.LastActivity.Before(cutoff)) {
			items = append(items, *st)
		}
	}
	slices.SortFunc(items, func(a, b runhost.State) int {
		if a.TimedOut != b.TimedOut {
			if a.TimedOut {
				return -1
			}
			return 1
		}
		if c := a.LastActivity.UTC().Compare(b.LastActivity.UTC()); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	var cPhase bool
	var cAct, cID string
	hasCursor := false
	if parts := strings.SplitN(afterCursor, "|", 3); len(parts) == 3 {
		cPhase, cAct, cID, hasCursor = parts[0] == "1", parts[1], parts[2], true
	}
	var out []runhost.IdleCandidate
	for _, st := range items {
		act := st.LastActivity.UTC().Format("2006-01-02T15:04:05.000000000")
		if hasCursor {
			if st.TimedOut && !cPhase {
				continue
			}
			if st.TimedOut == cPhase && (act < cAct || (act == cAct && st.ID <= cID)) {
				continue
			}
		}
		phase := "0"
		if st.TimedOut {
			phase = "1"
		}
		out = append(out, runhost.IdleCandidate{
			ID:         st.ID,
			Cursor:     phase + "|" + act + "|" + st.ID,
			HasMembers: len(st.Roster) > 0,
			Retained:   st.Retained,
		})
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

// RetireDisposedRuns would delete other tests' rows in the shared DB; run_retention_test.go owns it.
func (lossyStore) RetireDisposedRuns(context.Context, time.Duration, int) error { return nil }

func (s lossyStore) WithRunForUpdate(ctx context.Context, id string, create bool, fn func(context.Context) error) error {
	err := s.Store.WithRunForUpdate(ctx, id, create, fn)
	if err == nil && s.lose.CompareAndSwap(true, false) {
		if s.failRecoveryReceipt != nil && s.failRecoveryReceipt.CompareAndSwap(true, false) {
			s.failReceipt.Store(true)
		}
		return errors.New("lost acknowledgement")
	}
	return err
}

func (s lossyStore) SaveRun(ctx context.Context, value sysRun, expected int) error {
	if s.failSave != nil && s.failSave.CompareAndSwap(true, false) {
		return errors.New("injected save failure")
	}
	if s.saved != nil {
		s.saved.Store(&value)
	}
	return s.Store.SaveRun(ctx, value, expected)
}

func (s lossyStore) FindRunReceipt(ctx context.Context, id, key string) (*runhost.Receipt, error) {
	if s.failReceipt != nil && s.failReceipt.CompareAndSwap(true, false) {
		return nil, errors.New("injected receipt read failure")
	}
	return s.Store.FindRunReceipt(ctx, id, key)
}

type sysFixture struct {
	runner              economy.TransactionRunner
	db                  *sql.DB
	chars               *database.CharacterRepository
	clock               *sysClock
	retain              atomic.Bool
	lose                atomic.Bool
	failSave            atomic.Bool
	failRecoveryReceipt atomic.Bool
	failReceipt         atomic.Bool
	saved               atomic.Pointer[sysRun]
	owned               map[string]bool
	svc                 *runhost.Service[sysRun, *sysRun]
	cfg                 runhost.Config[sysRun]
}

func newSysFixture(t *testing.T, capacity int) *sysFixture {
	t.Helper()
	f := &sysFixture{db: database.OpenTestDB(t), clock: &sysClock{}, owned: map[string]bool{}}
	f.clock.nanos.Store(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC).UnixNano())
	f.retain.Store(true)
	var err error
	if f.chars, err = database.NewCharacterRepository(f.db); err != nil {
		t.Fatal(err)
	}
	store, err := database.NewRunRepository[sysRun](f.db)
	if err != nil {
		t.Fatal(err)
	}
	invs, err := database.NewInventoryRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	equips, err := database.NewEquipmentRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	customs, err := database.NewCustomSkillRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	depots, err := database.NewDepotRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	history, err := database.NewCharacterJobRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	tx := database.NewTransactionProvider(f.db)
	runner, err := economy.NewService(f.chars, invs, economy.WithTransactionProvider(tx))
	if err != nil {
		t.Fatal(err)
	}
	f.runner = runner
	adapter, err := battle.NewService(battletest.WithStubs(), battle.WithCharacterRepository(f.chars), battle.WithCustomSkillRepository(customs), battle.WithInventoryRepository(invs), battle.WithDepotRepository(depots), battle.WithEquipmentRepository(equips), battle.WithJobHistoryRepository(history), battle.WithTransactionProvider(tx), battle.WithTransactionRunner(runner))
	if err != nil {
		t.Fatal(err)
	}
	room := sysRoom{capacity: capacity, retain: &f.retain}
	f.cfg = runhost.Config[sysRun]{CombatRoom: runhost.PlainRoom[sysRun]{}, ObserveRoom: runhost.ObserveNothing[sysRun],
		Common: runhosttest.WithStubs(runhost.Common{
			Characters: f.chars, Inventories: invs, Builder: adapter, Settler: adapter,
			Jobs: struct{ job.DefinitionProvider }{}, Penalty: sysPenalty{}, Clock: f.clock,
			JobAssetRunner: runner, JobAssetDepots: depots, JobAssetEquipment: equips,
			ExitEffects: func(context.Context, string) (*runhost.DeliveryOutcome, error) { return nil, nil },
		}),
		Kind: "system-test", MaxMembers: 6, Store: lossyStore{Store: store, lose: &f.lose, failSave: &f.failSave, failRecoveryReceipt: &f.failRecoveryReceipt, failReceipt: &f.failReceipt, owned: f.owned, saved: &f.saved},
		Room: room, SystemRoom: room,
	}
	f.restart(t)
	return f
}

func (f *sysFixture) restart(t *testing.T) {
	t.Helper()
	var err error
	if f.svc, err = runhost.NewService[sysRun](f.cfg); err != nil {
		t.Fatal(err)
	}
}

func (f *sysFixture) character(t *testing.T) corecharacter.Character {
	t.Helper()
	c, err := database.CreateTestCharacterWithFunds(context.Background(), f.db, id.New()[:8], 0)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, f.db, c)
	return c
}

func (f *sysFixture) tired(t *testing.T, characterID string) int {
	t.Helper()
	c, err := f.chars.FindByID(context.Background(), characterID)
	if err != nil {
		t.Fatal(err)
	}
	return c.Tired
}

// open opens a room on a test-owned slot whose single enemy has 7 of 10 HP.
func (f *sysFixture) open(t *testing.T, slot string) string {
	t.Helper()
	runID, err := f.svc.Open(context.Background(), slot, runhost.Admission{StageID: "king-test", Speed: 12, AllowSpectators: true}, func(r *sysRun) {
		r.Round = 1
		r.Enemies = []string{"boss"}
		r.Battle.Actors = append(r.Battle.Actors, corebattle.LifetimeActor{Participant: corebattle.Participant{ID: "boss", Name: "@Boss", HP: 7, MaxHP: 10}, NPC: true})
	})
	if err != nil || runID == "" {
		t.Fatal(runID, err)
	}
	return runID
}

func (f *sysFixture) room(t *testing.T, slot string) *sysRun {
	t.Helper()
	r, err := f.svc.FindSlot(context.Background(), slot)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (f *sysFixture) exit(t *testing.T, c corecharacter.Character, runID string) {
	t.Helper()
	version := f.version(t, runID)
	if _, err := f.svc.Command(context.Background(), runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: id.New(), Version: version, Action: "exit"}); err != nil {
		t.Fatal(err)
	}
}

func (f *sysFixture) version(t *testing.T, runID string) int {
	t.Helper()
	var version int
	if err := f.db.QueryRowContext(context.Background(), `SELECT version FROM runs WHERE run_id=?`, runID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	return version
}

func enemyHP(r *sysRun) int {
	if a := r.Actor("boss"); a != nil {
		return a.HP
	}
	return -1
}

func TestSoloHeldCopyRejectsSelfTarget(t *testing.T) {
	ctx := t.Context()
	f := newSysFixture(t, 1)
	jobs, err := job.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	f.cfg.Jobs = jobs
	f.restart(t)
	c := f.character(t)
	if _, err := f.runner.ExecuteTransaction(ctx, economy.TransactionRequest{CharacterID: c.ID, Grant: economy.ResourceGrant{ItemDefinitionID: "item-214", ItemQuantity: 1}}, nil); err != nil {
		t.Fatal(err)
	}
	slot := "test:" + id.New()
	runID, err := f.svc.Open(ctx, slot, runhost.Admission{StageID: "king-test", Speed: 12}, func(r *sysRun) { r.Round = 1 })
	if err != nil {
		t.Fatal(err)
	}
	joined, err := f.svc.Join(ctx, c.PlayerID, c.ID, runID, "join")
	if err != nil {
		t.Fatal(err)
	}
	f.clock.nanos.Add(int64(time.Minute))
	cmd := runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: "copy", Version: joined.Version, Action: "tool", TargetID: c.ID}
	if _, err := f.svc.Command(ctx, cmd); !errors.Is(err, corebattle.ErrChoiceUnavailable) {
		t.Errorf("held copy: %v", err)
	}
	if receipt, err := f.svc.GetRunReceipt(ctx, cmd); err != nil || receipt != nil {
		t.Errorf("rejected command: receipt=%+v err=%v", receipt, err)
	}
	if got := f.version(t, runID); got != joined.Version {
		t.Errorf("version = %d, want %d", got, joined.Version)
	}
	inv, err := f.cfg.Inventories.FindByCharacterID(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if held, ok := inv.HeldTool(); !ok || held.DefinitionID != "item-214" {
		t.Fatalf("held tool: %+v", held)
	}
}

func TestSystemRunLifecycleIntegration(t *testing.T) {
	f := newSysFixture(t, 6)
	ctx := context.Background()
	slot := "test:" + id.New()
	runID := f.open(t, slot)
	if again := f.open(t, slot); again != runID {
		t.Fatalf("reopen of a live slot = %s, want %s", again, runID)
	}
	r := f.room(t, slot)
	if r == nil || len(r.Roster) != 0 || r.LeaderID != "" || r.Round != 1 || enemyHP(r) != 7 {
		t.Fatalf("opened room = %+v", r)
	}

	a, b := f.character(t), f.character(t)
	// A lost acknowledgement resolves to the committed join.
	f.lose.Store(true)
	receipt, err := f.svc.Join(ctx, a.PlayerID, a.ID, runID, "join-a")
	if err != nil || receipt.Version != 2 || receipt.Command.Action != "join" {
		t.Fatalf("join = %+v, %v", receipt, err)
	}
	replay, err := f.svc.Join(ctx, a.PlayerID, a.ID, runID, "join-a")
	if err != nil || !reflect.DeepEqual(replay, receipt) {
		t.Fatalf("replay = %+v, %v", replay, err)
	}
	if got := f.tired(t, a.ID); got != a.Tired+20 {
		t.Fatalf("joiner tired = %d, want %d once", got, a.Tired+20)
	}
	if _, err := f.svc.Join(ctx, b.PlayerID, b.ID, runID, "join-a"); !errors.Is(err, runhost.ErrForbidden) {
		t.Fatalf("another actor's key = %v", err)
	}
	r = f.room(t, slot)
	if !slices.Equal(r.Roster, []string{a.ID}) || r.Actor(a.ID) == nil || r.Actor(a.ID).TeamID != "allies" || enemyHP(r) != 7 {
		t.Fatalf("joined room = %+v", r.State)
	}
	if run, err := f.svc.GetActorRun(ctx, a.PlayerID, a.ID); err != nil || run == nil || run.RunID != runID {
		t.Fatalf("joiner's run = %+v, %v", run, err)
	}

	// The last exit keeps a retained room and its enemy state; the joiner can come back.
	f.exit(t, a, runID)
	r = f.room(t, slot)
	if r == nil || len(r.Roster) != 0 || enemyHP(r) != 7 {
		t.Fatalf("retained room = %+v", r)
	}
	if _, err := f.svc.Join(ctx, a.PlayerID, a.ID, runID, "join-a-again"); err != nil {
		t.Fatalf("rejoin after exit: %v", err)
	}

	// Without retention the last exit disposes the room and frees its slot.
	f.retain.Store(false)
	f.exit(t, a, runID)
	if r := f.room(t, slot); r != nil {
		t.Fatalf("disposed room still live: %+v", r.State)
	}
	if next := f.open(t, slot); next == runID {
		t.Fatal("a reopened slot reused the disposed run identity")
	}
}

func TestSystemRunJoinRejectionsIntegration(t *testing.T) {
	f := newSysFixture(t, 1)
	ctx := context.Background()
	first := f.open(t, "test:"+id.New())
	other := f.open(t, "test:"+id.New())
	foreign := f.open(t, "test:"+id.New())
	if _, err := f.db.ExecContext(ctx, `UPDATE runs SET state_json = JSON_SET(state_json, '$.kind', 'other-kind') WHERE run_id = ?`, foreign); err != nil {
		t.Fatal(err)
	}
	a, b, tired, fallen, asleep := f.character(t), f.character(t), f.character(t), f.character(t), f.character(t)
	if _, err := f.svc.Join(ctx, a.PlayerID, a.ID, first, "a"); err != nil {
		t.Fatal(err)
	}
	for query, c := range map[string]corecharacter.Character{
		`UPDATE characters SET tired=100 WHERE id=?`:      tired,
		`UPDATE characters SET hp=0 WHERE id=?`:           fallen,
		`UPDATE characters SET pending_wake=1 WHERE id=?`: asleep,
	} {
		if _, err := f.db.ExecContext(ctx, query, c.ID); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name string
		c    corecharacter.Character
		run  string
		want error
	}{
		{"full room", b, first, runhost.ErrRoomFull},
		{"already in another run", a, other, runhost.ErrBusy},
		{"exhausted", tired, other, runhost.ErrCharacterExhausted},
		{"unconscious", fallen, other, runhost.ErrCharacterUnconscious},
		{"pending wake", asleep, other, runhost.ErrBusy},
		{"missing run", b, id.New(), runhost.ErrNotFound},
		{"another kind's run", b, foreign, runhost.ErrNotFound},
	} {
		before := f.tired(t, tc.c.ID)
		if _, err := f.svc.Join(ctx, tc.c.PlayerID, tc.c.ID, tc.run, "reject-"+tc.name); !errors.Is(err, tc.want) {
			t.Fatalf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
		if got := f.tired(t, tc.c.ID); got != before {
			t.Fatalf("%s: rejected join changed tired %d -> %d", tc.name, before, got)
		}
	}
	if _, err := f.svc.Join(ctx, b.PlayerID, a.ID, other, "forged"); !errors.Is(err, runhost.ErrForbidden) {
		t.Fatalf("another player's character = %v", err)
	}
}

func TestSystemRunIdleDisposalIntegration(t *testing.T) {
	f := newSysFixture(t, 6)
	ctx := context.Background()
	empty, occupied := "test:"+id.New(), "test:"+id.New()
	emptyID, occupiedID := f.open(t, empty), f.open(t, occupied)
	c := f.character(t)
	if _, err := f.svc.Join(ctx, c.PlayerID, c.ID, occupiedID, "occupy"); err != nil {
		t.Fatal(err)
	}
	f.owned[emptyID], f.owned[occupiedID] = true, true
	f.clock.nanos.Add(int64(29 * time.Minute))
	if err := f.svc.SweepIdle(ctx); err != nil {
		t.Fatal(err)
	}
	if f.room(t, empty) == nil || f.room(t, occupied) == nil {
		t.Fatal("room swept before the idle timeout")
	}
	// Joining never renews room activity, so both rooms are idle: the empty one is
	// deleted and the occupied one times out its member (auto_delete_quest).
	f.clock.nanos.Add(int64(2 * time.Minute))
	if err := f.svc.SweepIdle(ctx); err != nil {
		t.Fatal(err)
	}
	if r := f.room(t, empty); r != nil {
		t.Fatalf("idle empty room still live: %+v", r.State)
	}
	if after, err := f.chars.FindByID(ctx, c.ID); err != nil || !after.PendingWake {
		t.Fatalf("idle member not penalized: %+v %v", after, err)
	}
	if r := f.room(t, occupied); r != nil {
		t.Fatalf("timed-out retained room still live: %+v", r.State)
	}
}

// TestSystemRunJoinStressIntegration races every worker's character for a
// two-slot room: capacity holds, and only admitted joiners pay the join fatigue.
func TestSystemRunJoinStressIntegration(t *testing.T) {
	const capacity = 2
	f := newSysFixture(t, capacity)
	ctx := context.Background()
	cfg := testutil.GetStressConfig()
	slot := "test:" + id.New()
	runID := f.open(t, slot)
	chars := make([]corecharacter.Character, cfg.Workers)
	for i := range chars {
		chars[i] = f.character(t)
	}
	result := testutil.RunConcurrentStressTest(t, cfg, func(worker, op int) error {
		c := chars[worker]
		_, err := f.svc.Join(ctx, c.PlayerID, c.ID, runID, fmt.Sprintf("join-%d", worker))
		if err == nil || errors.Is(err, runhost.ErrRoomFull) {
			return nil
		}
		return err
	})
	if result.Failures != 0 {
		t.Fatalf("unexpected join failures: %d", result.Failures)
	}
	r := f.room(t, slot)
	if len(r.Roster) != capacity {
		t.Fatalf("roster = %v, want %d members", r.Roster, capacity)
	}
	enrolled := 0
	for _, c := range chars {
		var runs int
		if err := f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM run_enrollments WHERE character_id=?`, c.ID).Scan(&runs); err != nil {
			t.Fatal(err)
		}
		want := c.Tired
		if runs == 1 {
			enrolled++
			want += 20
		}
		if runs > 1 || f.tired(t, c.ID) != want {
			t.Fatalf("character %s: runs=%d tired=%d want %d", c.ID, runs, f.tired(t, c.ID), want)
		}
	}
	if enrolled != capacity {
		t.Fatalf("enrolled = %d, want %d", enrolled, capacity)
	}
}

// TestSystemRunJoinTwoRoomsRaceIntegration races one character into two rooms
// with free slots: exactly one join commits, with one enrollment and one +20 Tired.
func TestSystemRunJoinTwoRoomsRaceIntegration(t *testing.T) {
	f := newSysFixture(t, 6)
	ctx := context.Background()
	slots := []string{"test:" + id.New(), "test:" + id.New()}
	rooms := []string{f.open(t, slots[0]), f.open(t, slots[1])}
	for round := range 5 {
		c := f.character(t)
		join := func(i int) func() error {
			return func() error {
				_, err := f.svc.Join(ctx, c.PlayerID, c.ID, rooms[i], fmt.Sprintf("race-%d", round))
				return err
			}
		}
		err0, err1 := testutil.RunRace2(join(0), join(1))
		if (err0 == nil) == (err1 == nil) {
			t.Fatalf("round %d: errs = %v, %v; want exactly one join", round, err0, err1)
		}
		if lost := errors.Join(err0, err1); !errors.Is(lost, runhost.ErrBusy) {
			t.Fatalf("round %d: losing join = %v, want ErrBusy", round, lost)
		}
		var runs int
		if err := f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM run_enrollments WHERE character_id=?`, c.ID).Scan(&runs); err != nil {
			t.Fatal(err)
		}
		members := 0
		for _, slot := range slots {
			if slices.Contains(f.room(t, slot).Roster, c.ID) {
				members++
			}
		}
		if runs != 1 || members != 1 || f.tired(t, c.ID) != c.Tired+20 {
			t.Fatalf("round %d: enrollments=%d memberships=%d tired=%d, want 1/1/%d", round, runs, members, f.tired(t, c.ID), c.Tired+20)
		}
	}
}

func TestSystemRunConcurrentOpenIntegration(t *testing.T) {
	f := newSysFixture(t, 6)
	slot := "test:" + id.New()
	ids := make(chan string, 8)
	result := testutil.RunConcurrentStressTest(t, testutil.ConcurrencyStressConfig{Workers: 8, OpsPerWorker: 1}, func(int, int) error {
		runID, err := f.svc.Open(context.Background(), slot, runhost.Admission{StageID: "king-test", Speed: 12}, nil)
		ids <- runID
		return err
	})
	close(ids)
	if result.Failures != 0 {
		t.Fatalf("open failures: %d", result.Failures)
	}
	var first string
	for runID := range ids {
		if first == "" {
			first = runID
		}
		if runID != first || runID == "" {
			t.Fatalf("concurrent opens returned %q and %q", first, runID)
		}
	}
}

func TestSystemRunJoinRollbackAndRecoveryIntegration(t *testing.T) {
	f := newSysFixture(t, 6)
	ctx := context.Background()
	slot := "test:" + id.New()
	runID := f.open(t, slot)
	a, b := f.character(t), f.character(t)

	// A SQL failure after Characters.Update rolls back both fatigue and membership.
	f.failSave.Store(true)
	if _, err := f.svc.Join(ctx, a.PlayerID, a.ID, runID, "join-a"); err == nil {
		t.Fatal("expected injected SaveRun error")
	}
	if got := f.tired(t, a.ID); got != a.Tired {
		t.Fatalf("rolled-back join changed tired %d -> %d", a.Tired, got)
	}
	if r := f.room(t, slot); len(r.Roster) != 0 {
		t.Fatalf("rolled-back join left roster %v", r.Roster)
	}

	// Retrying with the same key commits once, and a different key rejects without a second charge.
	receipt, err := f.svc.Join(ctx, a.PlayerID, a.ID, runID, "join-a")
	if err != nil {
		t.Fatalf("retry after rollback = %v", err)
	}
	if _, err := f.svc.Join(ctx, a.PlayerID, a.ID, runID, "join-a-other"); !errors.Is(err, runhost.ErrBusy) {
		t.Fatalf("duplicate join with new key = %v, want ErrBusy", err)
	}
	if got := f.tired(t, a.ID); got != a.Tired+20 {
		t.Fatalf("tired after retry and duplicate = %d, want %d", got, a.Tired+20)
	}

	// When the join commits, its acknowledgement is lost, and recovery's receipt lookup fails,
	// ErrRecovery is returned with the committed state already persisted; replaying with the
	// same key returns that receipt without duplicating fatigue or roster membership.
	f.lose.Store(true)
	f.failRecoveryReceipt.Store(true)
	if _, err := f.svc.Join(ctx, b.PlayerID, b.ID, runID, "join-b"); !errors.Is(err, runhost.ErrRecovery) {
		t.Fatalf("unreadable join outcome = %v, want ErrRecovery", err)
	}
	if got := f.tired(t, b.ID); got != b.Tired+20 {
		t.Fatalf("tired immediately after ErrRecovery = %d, want %d", got, b.Tired+20)
	}
	if r := f.room(t, slot); !slices.Equal(r.Roster, []string{a.ID, b.ID}) {
		t.Fatalf("roster immediately after ErrRecovery = %v, want [%s %s]", r.Roster, a.ID, b.ID)
	}
	if run, err := f.svc.GetActorRun(ctx, b.PlayerID, b.ID); err != nil || run == nil || run.RunID != runID {
		t.Fatalf("enrollment immediately after ErrRecovery = %+v, %v", run, err)
	}
	replay, err := f.svc.Join(ctx, b.PlayerID, b.ID, runID, "join-b")
	if err != nil || replay.Command.ActorID != b.ID || replay.Version != receipt.Version+1 {
		t.Fatalf("replay after ErrRecovery = %+v, %v", replay, err)
	}
	if got := f.tired(t, b.ID); got != b.Tired+20 {
		t.Fatalf("tired after ErrRecovery replay = %d, want %d", got, b.Tired+20)
	}
	if r := f.room(t, slot); !slices.Equal(r.Roster, []string{a.ID, b.ID}) {
		t.Fatalf("roster after ErrRecovery replay = %v, want [%s %s]", r.Roster, a.ID, b.ID)
	}
}

func TestSystemRunSweepBatchIntegration(t *testing.T) {
	f := newSysFixture(t, 6)
	ctx := context.Background()
	overdueSlots := make([]string, 55)
	overdueIDs := make([]string, 55)
	for i := range overdueSlots {
		slot := "test:" + id.New()
		overdueSlots[i] = slot
		overdueIDs[i] = f.open(t, slot)
		f.owned[overdueIDs[i]] = true
	}
	c1, c2 := f.character(t), f.character(t)
	if _, err := f.svc.Join(ctx, c1.PlayerID, c1.ID, overdueIDs[0], "j1"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Join(ctx, c2.PlayerID, c2.ID, overdueIDs[54], "j2"); err != nil {
		t.Fatal(err)
	}
	// Make all 55 rooms (53 retained empty + 2 occupied) overdue, then open an active room.
	f.clock.nanos.Add(int64(31 * time.Minute))
	activeSlot := "test:" + id.New()
	activeID := f.open(t, activeSlot)
	f.owned[activeID] = true

	// Tick 1 sweeps the first 50 overdue rooms; tick 2 sweeps the remaining 5; active stays live.
	if err := f.svc.SweepIdle(ctx); err != nil {
		t.Fatal(err)
	}
	remaining := 0
	for _, slot := range overdueSlots {
		if f.room(t, slot) != nil {
			remaining++
		}
	}
	if remaining != 5 {
		t.Fatalf("overdue rooms left after 1 tick = %d, want 5", remaining)
	}
	if err := f.svc.SweepIdle(ctx); err != nil {
		t.Fatal(err)
	}
	for _, slot := range overdueSlots {
		if r := f.room(t, slot); r != nil {
			t.Fatalf("overdue room %s survived second tick", slot)
		}
	}
	for _, c := range []corecharacter.Character{c1, c2} {
		if after, err := f.chars.FindByID(ctx, c.ID); err != nil || !after.PendingWake {
			t.Fatalf("occupied overdue member %s not penalized: %+v %v", c.ID, after, err)
		}
	}
	if f.room(t, activeSlot) == nil {
		t.Fatal("active room was swept")
	}
}

// TestSystemRunSweepDeadlineAdvancesPastContendedRoomIntegration verifies with
// real MariaDB row locks that one contended room exhausting a tick deadline does
// not starve an unlocked overdue room ordered behind it, and that cursor wrap
// disposes the contended room once unlocked.
func TestSystemRunSweepDeadlineAdvancesPastContendedRoomIntegration(t *testing.T) {
	db := database.CreateTestDatabase(t, "runs", "run_receipts", "run_recipients", "run_enrollments", "characters",
		"replay_scene_sources", "replay_scenes", "replay_archive_copies", "replay_latest_slots")
	repo, err := database.NewRunRepository[sysRun](db)
	if err != nil {
		t.Fatal(err)
	}
	clock := &sysClock{}
	clock.nanos.Store(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC).UnixNano())
	var retain atomic.Bool
	retain.Store(true)
	room := sysRoom{capacity: 6, retain: &retain}
	svc, err := runhost.NewService[sysRun](runhost.Config[sysRun]{CombatRoom: runhost.PlainRoom[sysRun]{}, ObserveRoom: runhost.ObserveNothing[sysRun],
		Common:     noopCommon(clock),
		Kind:       "system-deadline-test",
		MaxMembers: 6,
		Store:      repo,
		Room:       room,
		SystemRoom: room,
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	olderSlot, newerSlot := "test:"+id.New(), "test:"+id.New()
	olderID, err := svc.Open(ctx, olderSlot, runhost.Admission{StageID: "king-test", Speed: 12}, nil)
	if err != nil {
		t.Fatal(err)
	}
	clock.nanos.Add(int64(time.Second))
	newerID, err := svc.Open(ctx, newerSlot, runhost.Admission{StageID: "king-test", Speed: 12}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if olderID == "" || newerID == "" {
		t.Fatalf("opened ids = %q, %q", olderID, newerID)
	}

	// Both rooms pass the 30-minute idle cutoff.
	clock.nanos.Add(int64(31 * time.Minute))

	// Hold the older room's row lock on a separate transaction.
	locked := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- repo.WithRunForUpdate(ctx, olderID, false, func(context.Context) error {
			close(locked)
			<-release
			return nil
		})
	}()
	var holderErr error
	var released, waited bool
	unlockAndWait := func() error {
		if !released {
			released = true
			close(release)
		}
		if !waited {
			waited = true
			holderErr = <-done
		}
		return holderErr
	}
	t.Cleanup(func() { _ = unlockAndWait() })
	select {
	case <-locked:
	case err := <-done:
		t.Fatalf("lock holder exited early: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out acquiring older room lock")
	}

	// Tick 1: older room blocks until the tick deadline expires; newer room is not yet swept.
	tick1Ctx, cancel1 := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel1()
	if err := svc.SweepIdle(tick1Ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("tick 1 SweepIdle error = %v, want context.DeadlineExceeded", err)
	}
	if r, err := svc.FindSlot(ctx, newerSlot); err != nil || r == nil {
		t.Fatalf("newer room after tick 1 = %v, %v; want still retained", r, err)
	}

	// Tick 2: while older room remains locked, the cursor starts past it and disposes newer room.
	tick2Ctx, cancel2 := context.WithTimeout(ctx, 5*time.Second)
	defer cancel2()
	if err := svc.SweepIdle(tick2Ctx); err != nil {
		t.Fatalf("tick 2 SweepIdle error = %v, want nil", err)
	}
	if r, err := svc.FindSlot(ctx, newerSlot); err != nil || r != nil {
		t.Fatalf("newer room after tick 2 = %v, %v; want disposed", r, err)
	}
	if r, err := svc.FindSlot(ctx, olderSlot); err != nil || r == nil {
		t.Fatalf("older room while locked = %v, %v; want still retained", r, err)
	}

	// Release the lock; Tick 3 wraps the cursor and disposes the older room.
	if err := unlockAndWait(); err != nil {
		t.Fatalf("lock holder error = %v", err)
	}
	if err := svc.SweepIdle(ctx); err != nil {
		t.Fatalf("tick 3 SweepIdle error = %v, want nil", err)
	}
	if r, err := svc.FindSlot(ctx, olderSlot); err != nil || r != nil {
		t.Fatalf("older room after unlock and tick 3 = %v, %v; want disposed", r, err)
	}
}
