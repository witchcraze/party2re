package dungeon_test

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/progression"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/battletest"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type runClock struct{ nanos atomic.Int64 }

func (c *runClock) Now() time.Time      { return time.Unix(0, c.nanos.Load()).UTC() }
func (c *runClock) add(d time.Duration) { c.nanos.Add(int64(d)) }

type runPenalty struct{}

func (runPenalty) ExtendLockUntil(context.Context, string, string, time.Time) error { return nil }

// runLobby hands a fixed consented roster to party admission.
type runLobby struct {
	ids     []string
	stageID string
	rows    runhost.ActorBuilder
}

func (l runLobby) WithRoster(ctx context.Context, actor, partyID string, fn func(context.Context, runhost.Admission) error) error {
	stageID := l.stageID
	if stageID == "" {
		stageID = testDungeonID
	}
	actors := make([]corebattle.LifetimeActor, len(l.ids))
	for i, id := range l.ids {
		var err error
		if actors[i], err = l.rows.BuildLifetimeActor(ctx, id, ""); err != nil {
			return err
		}
	}
	return fn(ctx, runhost.Admission{Generation: "party:" + partyID, PartyID: partyID, ActorID: actor, CharacterIDs: l.ids, StageID: stageID, Speed: 3, Name: "delve", Actors: actors})
}
func (runLobby) CleanupLobby(context.Context, runhost.Admission) error { return nil }
func (runLobby) CheckSoloAdmission(context.Context, string) error      { return nil }

// failingStore fails the receipt write of armed commands, rolling back the
// whole command transaction after its effects ran.
type failingStore struct {
	runhost.Store[dungeon.Run]
	armed         atomic.Bool
	loseCommit    atomic.Bool
	failReconcile atomic.Bool
	failRead      atomic.Bool
	onFail        func()
}

var errInjected = errors.New("injected failure before commit")

func (s *failingStore) SaveRunReceipt(ctx context.Context, r runhost.Receipt) error {
	if err := s.Store.SaveRunReceipt(ctx, r); err != nil {
		return err
	}
	if s.armed.Load() {
		if s.onFail != nil {
			s.onFail()
		}
		return errInjected
	}
	return nil
}

func (s *failingStore) FindRunReceipt(ctx context.Context, id, key string) (*runhost.Receipt, error) {
	if s.failRead.Load() {
		return nil, errors.New("run receipt read unavailable")
	}
	return s.Store.FindRunReceipt(ctx, id, key)
}

func (s *failingStore) WithRunForUpdate(ctx context.Context, id string, create bool, fn func(context.Context) error) error {
	outer := database.TxFromContext(ctx) == nil
	err := s.Store.WithRunForUpdate(ctx, id, create, fn)
	if err == nil && outer && s.loseCommit.CompareAndSwap(true, false) {
		if s.failReconcile.CompareAndSwap(true, false) {
			s.failRead.Store(true)
		}
		return errors.New("SQL commit acknowledgement lost")
	}
	return err
}

func (s *failingStore) WithSoloStartForUpdate(ctx context.Context, startKey, newRunID string, fn func(context.Context, string) error) error {
	outer := database.TxFromContext(ctx) == nil
	err := s.Store.WithSoloStartForUpdate(ctx, startKey, newRunID, fn)
	if err == nil && outer && s.loseCommit.CompareAndSwap(true, false) {
		if s.failReconcile.CompareAndSwap(true, false) {
			s.failRead.Store(true)
		}
		return errors.New("SQL commit acknowledgement lost")
	}
	return err
}

type hookQuotaStore struct {
	timer.OnceQuotaStore
	onRelease func(targetID, token string)
}

func (s *hookQuotaStore) ReleaseLockWithToken(ctx context.Context, category, targetID, token string) (bool, error) {
	if s.onRelease != nil && category == timer.CategoryDungeonOnce {
		s.onRelease(targetID, token)
	}
	return s.OnceQuotaStore.ReleaseLockWithToken(ctx, category, targetID, token)
}

const testDungeonID = "test-delve"

// testDungeon is a 3×3 corridor: S at the bottom, a passage that spawns one
// monster under the zero RNG, and a boss B at the top. Its monsters are
// undodgeable and die to one hit, each paying 20 EXP and 5 G.
func testDungeon() dungeon.Dungeon {
	weak := func(id, name string) dungeon.DungeonMonster {
		return dungeon.DungeonMonster{ID: id, Name: name, HP: 2, ExpReward: 20, GoldReward: 5}.WithCombatForTest(corebattle.LifetimeActor{
			Participant: corebattle.Participant{Status: corebattle.StatusKinju},
		})
	}
	return dungeon.Dungeon{ID: testDungeonID, Name: "Delve", RoundLimit: 20, Variants: []dungeon.Floor{{
		Width: 3, Height: 3, StartX: 1, StartY: 2, Grid: []string{"1B1", "101", "1S1"},
		Pools: []dungeon.EncounterPool{{Monsters: []dungeon.DungeonMonster{weak("test-slime", "Slime")}, Bosses: []dungeon.DungeonMonster{weak("test-king", "King")}}},
	}}}
}

type noopMonsterTamer struct{}

func (noopMonsterTamer) TameMonster(context.Context, string, string, string) error { return nil }

type runFixture struct {
	db     *sql.DB
	chars  *database.CharacterRepository
	store  *failingStore
	depots *database.DepotRepository
	clock  *runClock
	cfg    dungeon.RunConfig
	svc    *dungeon.RunService
	actors []corecharacter.Character
	exits  atomic.Int64
}

func newRunFixture(t *testing.T, count int) *runFixture {
	t.Helper()
	ctx := context.Background()
	f := &runFixture{db: database.OpenTestDB(t), clock: &runClock{}}
	f.clock.nanos.Store(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC).UnixNano())
	var err error
	if f.chars, err = database.NewCharacterRepository(f.db); err != nil {
		t.Fatal(err)
	}
	store, err := database.NewRunRepository[dungeon.Run](f.db)
	if err != nil {
		t.Fatal(err)
	}
	f.store = &failingStore{Store: store}
	if f.depots, err = database.NewDepotRepository(f.db); err != nil {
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
	tx := database.NewTransactionProvider(f.db)
	runner, err := economy.NewService(f.chars, invs, economy.WithTransactionProvider(tx))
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
	adapter, err := battle.NewService(battletest.WithStubs(), battle.WithCharacterRepository(f.chars), battle.WithCustomSkillRepository(customs), battle.WithInventoryRepository(invs), battle.WithDepotRepository(depots), battle.WithEquipmentRepository(equips), battle.WithJobHistoryRepository(history), battle.WithTransactionProvider(tx), battle.WithTransactionRunner(runner))
	if err != nil {
		t.Fatal(err)
	}
	adapter.SetMonsterTamer(noopMonsterTamer{})
	jobs, err := job.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for range count {
		c, err := database.CreateTestCharacterWithFunds(ctx, f.db, id.New()[:8], 100)
		if err != nil {
			t.Fatal(err)
		}
		database.RegisterCharacterCleanup(t, f.db, c)
		f.actors, ids = append(f.actors, c), append(ids, c.ID)
	}
	f.cfg = dungeon.RunConfig{
		Common: runhosttest.WithStubs(runhost.Common{
			Characters: f.chars, Inventories: invs, Builder: adapter, Settler: adapter,
			Jobs: jobs, Penalty: runPenalty{}, Clock: f.clock, RNG: zeroRNG{},
			ExitEffects:       func(context.Context, string) (*runhost.DeliveryOutcome, error) { f.exits.Add(1); return nil, nil },
			JobAssetRunner:    runner,
			JobAssetDepots:    depots,
			JobAssetEquipment: equips,
			JobAssetHelpers:   func(context.Context) ([]int, error) { return []int{}, nil },
		}),
		Store: f.store, Admission: runLobby{rows: adapter, ids: ids}, Dungeons: []dungeon.Dungeon{testDungeon()},
		Quota: timer.NewOnceQuota(timertest.NewMemoryService()), LoginMessage: noLoginMessage,
	}
	f.restart(t)
	return f
}

func TestNewRunServiceRequiresDependencies(t *testing.T) {
	f := newRunFixture(t, 1)
	for name, drop := range map[string]func(*dungeon.RunConfig){
		"quota":         func(c *dungeon.RunConfig) { c.Quota = nil },
		"login message": func(c *dungeon.RunConfig) { c.LoginMessage = nil },
	} {
		cfg := f.cfg
		drop(&cfg)
		if _, err := dungeon.NewRunService(cfg); !errors.Is(err, runhost.ErrMissingDependency) {
			t.Errorf("without %s: err = %v, want ErrMissingDependency", name, err)
		}
	}
}

// restart rebuilds the service; continuation comes only from saved state.
func (f *runFixture) restart(t *testing.T) {
	t.Helper()
	var err error
	if f.svc, err = dungeon.NewRunService(f.cfg); err != nil {
		t.Fatal(err)
	}
}

func (f *runFixture) run(t *testing.T, runID string) *dungeon.Run {
	t.Helper()
	r, err := f.store.FindRun(context.Background(), runID)
	if err != nil || r == nil {
		t.Fatal(r, err)
	}
	return r
}

func (f *runFixture) command(t *testing.T, runID string, actor int, action, target string) (runhost.Command, error) {
	t.Helper()
	c := f.actors[actor]
	cmd := runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: id.New(), Version: f.run(t, runID).Version, Action: action, TargetID: target}
	_, err := f.svc.Command(context.Background(), cmd)
	return cmd, err
}

func (f *runFixture) send(t *testing.T, runID string, actor int, action, target string) runhost.Command {
	t.Helper()
	f.clock.add(3 * time.Second)
	cmd, err := f.command(t, runID, actor, action, target)
	if err != nil {
		t.Fatal(action, err)
	}
	return cmd
}

// rejects asserts that action fails with want and changes nothing.
func (f *runFixture) rejects(t *testing.T, runID string, actor int, action string, want error) {
	t.Helper()
	before := *f.run(t, runID)
	f.clock.add(3 * time.Second)
	if _, err := f.command(t, runID, actor, action, ""); !errors.Is(err, want) {
		t.Fatalf("%s: got %v, want %v", action, err, want)
	}
	if after := f.run(t, runID); !reflect.DeepEqual(before, *after) {
		t.Fatalf("rejected %s changed the run", action)
	}
}

func (f *runFixture) enterSolo(t *testing.T) string {
	t.Helper()
	c := f.actors[0]
	entry, err := f.svc.Enroll(context.Background(), c.PlayerID, "start-"+c.ID, runhost.Admission{ActorID: c.ID, Name: "delve", StageID: testDungeonID, Speed: 3})
	if err != nil {
		t.Fatal(err)
	}
	return entry.Command.RunID
}

func (f *runFixture) enterParty(t *testing.T) string {
	t.Helper()
	a := f.actors[0]
	entry, err := f.svc.EnterParty(context.Background(), a.PlayerID, a.ID, id.New())
	if err != nil {
		t.Fatal(err)
	}
	return entry.Command.RunID
}

func (f *runFixture) character(t *testing.T, i int) corecharacter.Character {
	t.Helper()
	c, err := f.chars.FindByID(context.Background(), f.actors[i].ID)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (f *runFixture) enemy(t *testing.T, runID string) string {
	t.Helper()
	r := f.run(t, runID)
	if len(r.Enemies) != 1 {
		t.Fatal("want one enemy", r.Enemies)
	}
	return r.Enemies[0]
}

// The operation loop: start, すすむ, moves, an event encounter fought by
// explicit commands, a consumed boss event that stays consumed after a restart,
// and the leader's exit.
func TestRunExpeditionWithExplicitCommands(t *testing.T) {
	f := newRunFixture(t, 1)
	ctx := context.Background()
	c := f.actors[0]
	runID := f.enterSolo(t)
	if r := f.run(t, runID); r.Round != 0 || len(r.Enemies) != 0 || r.PosX != 1 || r.PosY != 2 || r.RoundLimit != 20 {
		t.Fatal("start dispatched an event or resolved combat", r.Round, r.Enemies, r.PosX, r.PosY)
	}
	f.rejects(t, runID, 0, "north", dungeon.ErrNotStarted)
	f.send(t, runID, 0, "advance", "")
	if r := f.run(t, runID); r.Round != 1 || len(r.Enemies) != 0 {
		t.Fatal("advance", r.Round, r.Enemies)
	}
	f.rejects(t, runID, 0, "advance", dungeon.ErrAlreadyAdvanced)
	bump := f.send(t, runID, 0, "east", "")
	committed, err := f.store.FindRunReceipt(ctx, runID, bump.ID)
	if err != nil || committed == nil || committed.Version != bump.Version+1 || committed.Round != 1 {
		t.Fatalf("wall receipt: %+v, err=%v", committed, err)
	}
	log := f.run(t, runID).Log
	if n := len(log); n != 2 || log[1].Name != c.Name || log[1].Operation.First.Name != "ひがし" || log[1].WallBump != "＞＜" {
		t.Fatalf("wall row: %+v", log)
	}
	f.restart(t)
	if r := f.run(t, runID); r.PosX != 1 || r.PosY != 2 || r.Actor(c.ID).Face != "＞＜" ||
		r.Actor(c.ID).Status != "" || r.LastActions[c.ID] != f.clock.Now() {
		t.Fatalf("wall snapshot: %+v", r)
	}
	if _, err := f.command(t, runID, 0, "north", ""); !errors.Is(err, runhost.ErrCooldown) {
		t.Fatal("wall did not start the interval", err)
	}
	if replay, err := f.svc.Command(ctx, bump); err != nil || !reflect.DeepEqual(replay, *committed) || f.run(t, runID).Version != committed.Version || !reflect.DeepEqual(f.run(t, runID).Log, log) {
		t.Fatalf("wall replay: %+v, err=%v", replay, err)
	}

	f.send(t, runID, 0, "north", "")
	r := f.run(t, runID)
	enemy := f.enemy(t, runID)
	if r.Round != 2 || r.PosY != 1 || r.Actor(enemy).HP != 1 || r.Actor(c.ID).HP != f.character(t, 0).Stats.HP || r.Actor(c.ID).Face != "" ||
		len(r.Log) != 4 || !reflect.DeepEqual(r.Log[:2], log) || r.Log[2].WallBump != "" {
		t.Fatal("move resolved combat or skipped the event", r.Round, r.PosY, r.Actor(enemy).HP)
	}
	if _, err := f.command(t, runID, 0, "attack", enemy); !errors.Is(err, runhost.ErrCooldown) {
		t.Fatal("interval not enforced", err)
	}
	f.rejects(t, runID, 0, "north", dungeon.ErrCombatActive)
	obs, err := f.svc.ObserveRun(ctx, c.PlayerID, c.ID)
	if err != nil || f.run(t, runID).Version != r.Version {
		t.Fatal("observation advanced the run", err)
	}
	if room, ok := obs.Room.(dungeon.RoomObservation); !ok || room.Round != 2 || room.Map == nil || room.Map.Radius != 1 {
		t.Fatalf("room observation %+v", obs.Room)
	}

	attack := f.send(t, runID, 0, "attack", enemy)
	paid := f.character(t, 0)
	if paid.Money != c.Money+5 {
		t.Fatal("kill reward", paid.Money)
	}
	f.restart(t)
	if _, err := f.svc.Command(ctx, attack); err != nil || f.character(t, 0).Money != paid.Money {
		t.Fatal("receipt replay paid again", err)
	}
	foreign := runhost.Command{PlayerID: "someone-else", ActorID: c.ID, RunID: runID, ID: id.New(), Version: f.run(t, runID).Version, Action: "north"}
	if _, err := f.svc.Command(ctx, foreign); !errors.Is(err, runhost.ErrForbidden) {
		t.Fatal("foreign command", err)
	}

	// The boss event is consumed when it spawns and never again after a restart.
	f.send(t, runID, 0, "north", "")
	f.send(t, runID, 0, "attack", f.enemy(t, runID))
	f.send(t, runID, 0, "south", "")
	f.send(t, runID, 0, "attack", f.enemy(t, runID))
	f.restart(t)
	f.send(t, runID, 0, "north", "")
	if r := f.run(t, runID); r.Round != 5 || r.PosY != 0 || len(r.Enemies) != 0 {
		t.Fatal("consumed boss spawned again", r.Round, r.PosY, r.Enemies)
	}

	stayed := f.character(t, 0)
	exit := f.send(t, runID, 0, "exit", "")
	left := f.character(t, 0)
	if left.Tired != stayed.Tired+5*3+1 || f.exits.Load() != 1 {
		t.Fatal("exit effects", left.Tired, f.exits.Load())
	}
	if gone, err := f.store.FindRun(ctx, runID); err != nil || gone != nil {
		t.Fatal("last exit kept the room", gone, err)
	}
	if _, err := f.svc.Command(ctx, exit); err != nil || f.character(t, 0).Tired != left.Tired || f.exits.Load() != 1 {
		t.Fatal("exit replay settled twice", err)
	}
}

// Any member departs personally: the leader's exit settles only the leader and
// hands over to the first remaining member, the rest keep round and position,
// and the last player's exit disposes the room.
func TestRunPersonalDepartureAndHandover(t *testing.T) {
	f := newRunFixture(t, 3)
	ctx := context.Background()
	runID := f.enterParty(t)
	f.clock.add(3 * time.Second)
	if _, err := f.command(t, runID, 1, "advance", ""); !errors.Is(err, dungeon.ErrLeaderOnly) {
		t.Fatal(err)
	}
	f.send(t, runID, 0, "advance", "")
	f.send(t, runID, 1, "north", "")
	enemy := f.enemy(t, runID)

	others := []corecharacter.Character{f.character(t, 1), f.character(t, 2)}
	f.send(t, runID, 0, "exit", "")
	r := f.run(t, runID)
	if r.LeaderID != f.actors[1].ID || r.Round != 2 || r.PosY != 1 || r.Actor(f.actors[0].ID) != nil || r.Actor(enemy) == nil {
		t.Fatal("handover", r.LeaderID, r.Round, r.PosY)
	}
	if f.character(t, 1).Tired != others[0].Tired || f.character(t, 2).Tired != others[1].Tired || f.exits.Load() != 1 {
		t.Fatal("leader exit settled other members")
	}

	f.send(t, runID, 2, "attack", enemy)
	if got := f.character(t, 2).Money; got != others[1].Money+5 {
		t.Fatal("killer share", got)
	}
	if p := f.run(t, runID).Recipients[f.actors[1].ID].Pending; p.Gold != 5 {
		t.Fatal("other member's share not stocked", p)
	}
	f.send(t, runID, 1, "exit", "")
	if got := f.character(t, 1).Money; got != others[0].Money+5 {
		t.Fatal("exit did not pay the stock", got)
	}
	if r := f.run(t, runID); r.LeaderID != f.actors[2].ID || len(r.Roster) != 1 {
		t.Fatal("second handover", r.LeaderID, r.Roster)
	}
	f.send(t, runID, 2, "exit", "")
	if gone, err := f.store.FindRun(ctx, runID); err != nil || gone != nil || f.exits.Load() != 3 {
		t.Fatal("last departure kept the room", gone, err, f.exits.Load())
	}
}

// The #2121 failure case: a killing command that fails before commit grants
// nothing, its retry grants once, and later retries replay its receipt.
func TestRunKillFailureRetryGrantsOnce(t *testing.T) {
	setup := func(t *testing.T) (*runFixture, string, runhost.Command, [2]corecharacter.Character) {
		f := newRunFixture(t, 2)
		runID := f.enterParty(t)
		f.send(t, runID, 0, "advance", "")
		f.send(t, runID, 0, "north", "")
		before := [2]corecharacter.Character{f.character(t, 0), f.character(t, 1)}
		version := f.run(t, runID).Version
		f.store.armed.Store(true)
		f.clock.add(3 * time.Second)
		cmd, err := f.command(t, runID, 0, "attack", f.enemy(t, runID))
		f.store.armed.Store(false)
		if !errors.Is(err, errInjected) {
			t.Fatal(err)
		}
		if r := f.run(t, runID); r.Version != version || r.Actor(f.enemy(t, runID)).HP <= 0 {
			t.Fatal("failed kill committed", r.Version)
		}
		f.assertAssets(t, before[0])
		return f, runID, cmd, before
	}

	t.Run("retry before cleanup", func(t *testing.T) {
		f, runID, cmd, before := setup(t)
		ctx := context.Background()
		first, err := f.svc.Command(ctx, cmd)
		if err != nil {
			t.Fatal(err)
		}
		granted := f.character(t, 0)
		if granted.Experience != before[0].Experience+20 || granted.Money != before[0].Money+5 || granted.Crystal != before[0].Crystal+1 {
			t.Fatal("kill reward", granted.Experience, granted.Money, granted.Crystal)
		}
		for range 2 {
			f.restart(t)
			again, err := f.svc.Command(ctx, cmd)
			if err != nil || !reflect.DeepEqual(again, first) {
				t.Fatal("retry did not replay the receipt", again, err)
			}
		}
		f.assertAssets(t, granted)
		if r := f.run(t, runID); r.Version != cmd.Version+1 || r.Recipients[f.actors[1].ID].Pending.EXP != 20 {
			t.Fatal("defeat retry version or ally EXP", r.Version, r.Recipients[f.actors[1].ID])
		}

		// Idle cleanup keeps the receipt and the other member's unpaid stock.
		f.clock.add(30 * time.Minute)
		if _, err := f.command(t, runID, 1, "cleanup", ""); !errors.Is(err, runhost.ErrConflict) {
			t.Fatal("cleanup at exactly 30 minutes", err)
		}
		f.clock.add(time.Second)
		if _, err := f.command(t, runID, 1, "cleanup", ""); err != nil {
			t.Fatal(err)
		}
		if gone, err := f.store.FindRun(ctx, runID); err != nil || gone != nil || f.exits.Load() != 0 {
			t.Fatal("cleanup kept the room or ran exit effects", gone, err)
		}
		p, err := f.svc.GetActorPenalty(ctx, f.actors[1].PlayerID, f.actors[1].ID)
		if err != nil || p == nil || p.Recipient.Disposition != "timeout" || p.Recipient.PenaltyUntil.IsZero() || p.Recipient.Pending.Gold != 5 {
			t.Fatal("timed-out member's stock or penalty", p, err)
		}
		if again, err := f.svc.Command(ctx, cmd); err != nil || !reflect.DeepEqual(again, first) {
			t.Fatal("retry after cleanup", again, err)
		}
		f.assertAssets(t, granted)
	})

	t.Run("retry after cleanup", func(t *testing.T) {
		f, runID, cmd, before := setup(t)
		ctx := context.Background()
		f.clock.add(31 * time.Minute)
		if _, err := f.command(t, runID, 1, "cleanup", ""); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if _, err := f.svc.Command(ctx, cmd); err == nil {
				t.Fatal("a never-committed kill ran after cleanup")
			}
		}
		f.assertAssets(t, before[0])
		if receipt, err := f.store.FindRunReceipt(ctx, runID, cmd.ID); err != nil || receipt != nil {
			t.Fatal("failed command left a receipt", receipt, err)
		}
	})
}

// assertAssets compares actor 0's persisted EXP, gold, crystals and monsters with want.
func (f *runFixture) assertAssets(t *testing.T, want corecharacter.Character) {
	t.Helper()
	c := f.character(t, 0)
	if c.Experience != want.Experience || c.Money != want.Money || c.Crystal != want.Crystal {
		t.Fatalf("assets exp %d/%d gold %d/%d crystals %d/%d", c.Experience, want.Experience, c.Money, want.Money, c.Crystal, want.Crystal)
	}
	var monsters int
	if err := f.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM character_monsters WHERE character_id = ?`, c.ID).Scan(&monsters); err != nil || monsters != 0 {
		t.Fatal("captured", monsters, err)
	}
}

func TestRunRejectsUnknownMapAndName(t *testing.T) {
	f := newRunFixture(t, 1)
	ctx := context.Background()
	c := f.actors[0]
	if _, err := f.svc.Enroll(ctx, c.PlayerID, "bad-name", runhost.Admission{ActorID: c.ID, Name: "a b", StageID: testDungeonID, Speed: 3}); !errors.Is(err, dungeon.ErrInvalidQuestName) {
		t.Fatal(err)
	}
	if _, err := f.svc.Enroll(ctx, c.PlayerID, "bad-map", runhost.Admission{ActorID: c.ID, Name: "delve", StageID: "nowhere", Speed: 3}); !errors.Is(err, dungeon.ErrDungeonNotFound) {
		t.Fatal(err)
	}
	gated := testDungeon()
	gated.ID, gated.LeaderJobLevel = "test-gated", 99
	f.cfg.Dungeons = append(f.cfg.Dungeons, gated)
	f.restart(t)
	if _, err := f.svc.Enroll(ctx, c.PlayerID, "gated-"+c.ID, runhost.Admission{ActorID: c.ID, Name: "delve", StageID: gated.ID, Speed: 3}); !errors.Is(err, dungeon.ErrJobLevelRequired) {
		t.Fatal(err)
	}
}

// reached counts the level thresholds exp has reached from level.
func reached(t *testing.T, level, exp int) int {
	t.Helper()
	n := 0
	for ; ; level++ {
		next, err := progression.ExperienceForNextLevel(level)
		if err != nil {
			t.Fatal(err)
		}
		if next > exp {
			return n
		}
		n++
	}
}

// Credited EXP levels the actor once at its own action tail with job growth,
// however many thresholds it crosses, including a living exit when the room
// survives (_battle.cgi:762,935–937,1331). Every action tail levels, so a
// measured member never acts between gaining EXP and the measured step.
func TestRunLevelsOnlyAtActionTail(t *testing.T) {
	f := newRunFixture(t, 3)
	ctx := context.Background()
	setLevel := func(i, exp int) {
		t.Helper()
		if _, err := f.db.ExecContext(ctx, `UPDATE characters SET level = 1, experience = ? WHERE id = ?`, exp, f.actors[i].ID); err != nil {
			t.Fatal(err)
		}
	}
	runID := f.enterParty(t)
	f.send(t, runID, 0, "advance", "")
	kill := func(exp int, wantCrossed func(int) bool) {
		t.Helper()
		setLevel(0, exp)
		before := f.character(t, 0)
		f.send(t, runID, 0, "attack", f.enemy(t, runID))
		after := f.character(t, 0)
		if n := reached(t, before.Level, after.Experience); !wantCrossed(n) || after.Level != before.Level+1 || after.Stats.MaxHP <= before.Stats.MaxHP {
			t.Fatalf("kill levelling: reached %d, level %d→%d, max HP %d→%d", n, before.Level, after.Level, before.Stats.MaxHP, after.Stats.MaxHP)
		}
	}
	exit := func(i int, wantCrossed func(int) bool) {
		t.Helper()
		before := f.character(t, i)
		f.send(t, runID, i, "exit", "")
		after := f.character(t, i)
		if n := reached(t, before.Level, after.Experience); !wantCrossed(n) || after.Level != before.Level+1 || after.Stats.MaxHP <= before.Stats.MaxHP {
			t.Fatalf("exit levelling: reached %d, level %d→%d, max HP %d→%d", n, before.Level, after.Level, before.Stats.MaxHP, after.Stats.MaxHP)
		}
	}
	one := func(n int) bool { return n == 1 }
	several := func(n int) bool { return n >= 2 }
	setLevel(1, 9)
	setLevel(2, 5)
	f.send(t, runID, 1, "north", "")
	kill(39, several)
	exit(1, one)
	f.send(t, runID, 0, "north", "")
	kill(9, one)
	exit(2, several)
}

// Kills, moves and a departure sent from one version each apply at most once,
// without deadlocks, and conserve every member's gold.
func TestRunPairedCommandsConserveAssets(t *testing.T) {
	f := newRunFixture(t, 2)
	runID := f.enterParty(t)
	f.send(t, runID, 0, "advance", "")
	f.send(t, runID, 0, "north", "")
	enemy := f.enemy(t, runID)
	f.clock.add(3 * time.Second)
	version := f.run(t, runID).Version
	actions := []string{"attack", "exit", "north"}
	stats := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(worker, op int) error {
		c := f.actors[(worker+op)%2]
		action := actions[(worker*7+op)%len(actions)]
		if action == "exit" && c.ID == f.actors[0].ID {
			action = "attack" // one member stays, and with it the run
		}
		target := ""
		if action == "attack" {
			target = enemy
		}
		_, err := f.svc.Command(context.Background(), runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: action + "-" + c.ID, Version: version, Action: action, TargetID: target})
		// A member acts once per version it saw, a fallen target or a left floor conflicts, nobody attacks without a foe, a move waits for the kill, and a departed member is no longer enrolled.
		if errors.Is(err, runhost.ErrConflict) || errors.Is(err, runhost.ErrUnavailable) || errors.Is(err, dungeon.ErrCombatActive) || errors.Is(err, runhost.ErrForbidden) {
			return nil
		}
		return err
	})
	if stats.Failures != 0 {
		t.Fatal(stats)
	}
	r := f.run(t, runID)
	// committed is the version a member's command left, or 0 when it was refused.
	committed := func(action string, actor int) int {
		t.Helper()
		receipt, err := f.store.FindRunReceipt(t.Context(), runID, action+"-"+f.actors[actor].ID)
		if err != nil {
			t.Fatal(err)
		}
		if receipt == nil {
			return 0
		}
		return receipt.Version
	}
	for i := range f.actors {
		applied := 0
		for _, action := range actions {
			if committed(action, i) > 0 {
				applied++
			}
		}
		if applied > 1 {
			t.Fatal("one member acted", applied, "times on what it saw once")
		}
	}
	// Each member alive at a defeat earns its full reward (_battle.cgi:200–215); one that left before it earns none.
	total, gained := 0, 0
	if a := r.Actor(enemy); a == nil || a.HP <= 0 {
		gained = 2 * 5
		if left := committed("exit", 1); left > 0 && left < committed("attack", 0) {
			gained = 5
		}
	}
	for i, c := range f.actors {
		total += f.character(t, i).Money + r.Recipients[c.ID].Pending.Gold
	}
	if total != 2*100+gained {
		t.Fatal("assets not conserved", total, gained)
	}
}

// Item 101 shows the map instead of restoring MP in a Dungeon (_data.cgi:1301–1309).
func TestRunDwarfBreadOnlyConsumes(t *testing.T) {
	f := newRunFixture(t, 1)
	ctx := context.Background()
	c := f.character(t, 0)
	c.Stats.MP = 1
	if err := f.chars.Update(ctx, c); err != nil {
		t.Fatal(err)
	}
	if _, err := f.cfg.JobAssetRunner.ExecuteTransaction(ctx, economy.TransactionRequest{CharacterID: c.ID, Grant: economy.ResourceGrant{ItemDefinitionID: "item-101", ItemQuantity: 1}}, nil); err != nil {
		t.Fatal(err)
	}
	runID := f.enterSolo(t)
	f.send(t, runID, 0, "advance", "")
	f.send(t, runID, 0, "north", "")
	mp := f.run(t, runID).Actor(c.ID).MP
	f.send(t, runID, 0, "tool", "")
	a := f.run(t, runID).Actor(c.ID)
	var held int
	if err := f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM inventory_items WHERE character_id = ? AND definition_id = 'item-101'`, c.ID).Scan(&held); err != nil {
		t.Fatal(err)
	}
	if a.MP != mp || held != 0 || a.HeldToolID == nil || *a.HeldToolID != "" {
		t.Fatal("dwarf bread", mp, a.MP, held, a.HeldToolID)
	}
}

// A Once map consumes the leader's quota with the room and rejects a second
// start until it is reset (quest.cgi:657); exit does not return it.
func TestRunOnceMapClaimsLeaderQuota(t *testing.T) {
	f := newRunFixture(t, 1)
	ctx := context.Background()
	once := testDungeon()
	once.Once = true
	timers := timertest.NewMemoryService()
	quota := timer.NewOnceQuota(timers)
	f.cfg.Dungeons, f.cfg.Quota = []dungeon.Dungeon{once}, quota
	f.restart(t)
	c := f.actors[0]
	runID := f.enterSolo(t)
	if used, err := quota.Used(ctx, c.ID); err != nil || !used {
		t.Fatalf("quota used=%v err=%v", used, err)
	}
	if _, err := quota.Acquire(ctx, c.ID, runID); !errors.Is(err, timer.ErrOnceQuotaUsed) {
		t.Fatalf("expected ErrOnceQuotaUsed, got %v", err)
	}
	f.send(t, runID, 0, "exit", "")
	if _, err := f.svc.Enroll(ctx, c.PlayerID, "again-"+c.ID, runhost.Admission{ActorID: c.ID, Name: testDungeonID, StageID: testDungeonID, Speed: 3}); !errors.Is(err, timer.ErrOnceQuotaUsed) {
		t.Fatal(err)
	}
}

// Verify solo-start rollback release, Party handoff non-claim, lost commit
// acknowledgement reconciliation, unreadable outcome retention, and successor
// token protection against the real MariaDB store and real Valkey timer.
func TestRunOnceMap_RealStoreAndValkeyOutcomes(t *testing.T) {
	f := newRunFixture(t, 1)
	ctx := context.Background()
	once := testDungeon()
	once.Once = true
	timers := timer.NewService(testutil.OpenValkey(t))
	quota := timer.NewOnceQuota(timers)
	f.cfg.Dungeons, f.cfg.Quota = []dungeon.Dungeon{once}, quota
	f.restart(t)
	c := f.actors[0]
	t.Cleanup(func() {
		//lint:ignore error-swallow test cleanup of leader quota
		_ = timers.ReleaseLock(context.Background(), timer.CategoryDungeonOnce, c.ID)
	})
	_ = timers.ReleaseLock(ctx, timer.CategoryDungeonOnce, c.ID)

	soloAdmission := func(name string) runhost.Admission {
		return runhost.Admission{ActorID: c.ID, Name: name, StageID: testDungeonID, Speed: 3}
	}
	soloRunID := func(key string) string {
		return f.svc.ID("solo:" + c.ID + ":" + key)
	}
	assertMariaDBAbsent := func(runID string) {
		t.Helper()
		if r, err := f.store.FindRun(ctx, runID); err != nil || r != nil {
			t.Fatalf("FindRun(%s) = %+v, %v; want nil", runID, r, err)
		}
		if r, err := f.store.FindActorRun(ctx, c.ID); err != nil || r != nil {
			t.Fatalf("FindActorRun(%s) = %+v, %v; want nil", c.ID, r, err)
		}
		if rec, err := f.store.FindRunReceipt(ctx, runID, "enroll"); err != nil || rec != nil {
			t.Fatalf("FindRunReceipt(%s) = %+v, %v; want nil", runID, rec, err)
		}
		if adm, err := f.store.FindAdmission(ctx, runID); err != nil || adm != nil {
			t.Fatalf("FindAdmission(%s) = %+v, %v; want nil", runID, adm, err)
		}
	}

	// 1. Definite rollback of a solo start releases the token and leaves MariaDB clean.
	f.store.armed.Store(true)
	if _, err := f.svc.Enroll(ctx, c.PlayerID, "solo-fail", soloAdmission("delve")); !errors.Is(err, errInjected) || errors.Is(err, runhost.ErrRecovery) {
		t.Fatalf("rollback Enroll err = %v, want %v without ErrRecovery", err, errInjected)
	}
	assertMariaDBAbsent(soloRunID("solo-fail"))
	if got, err := f.store.FindStartKey(ctx, soloRunID("solo-fail")); err != nil || got != "" {
		t.Fatalf("FindStartKey(solo-fail) = %q, %v; want empty", got, err)
	}
	if used, err := quota.Used(ctx, c.ID); err != nil || used {
		t.Fatalf("after rollback Used = %v, %v; want false", used, err)
	}
	if list, err := f.svc.ListDungeons(ctx, c); err != nil || len(list) != 1 || list[0].ID != once.ID {
		t.Fatalf("ListDungeons after rollback = %+v, %v", list, err)
	}

	// 2. Party handoff claims nothing on success and neither claims nor releases on failure.
	partyFailID := "party-fail-" + id.New()
	partyOKID := "party-ok-" + id.New()
	relLobby, err := quota.Acquire(ctx, c.ID, "lobby-token")
	if err != nil {
		t.Fatalf("Acquire lobby-token: %v", err)
	}
	if _, err := f.svc.EnterParty(ctx, c.PlayerID, c.ID, partyFailID); !errors.Is(err, errInjected) {
		t.Fatalf("failed EnterParty err = %v, want %v", err, errInjected)
	}
	assertMariaDBAbsent(f.svc.ID("party:" + partyFailID))
	if used, err := quota.Used(ctx, c.ID); err != nil || !used {
		t.Fatalf("failed EnterParty altered lobby quota: used=%v err=%v", used, err)
	}
	if err := relLobby(ctx); err != nil {
		t.Fatalf("lobby-token was not preserved across failed EnterParty: %v", err)
	}
	f.store.armed.Store(false)
	partyReceipt, err := f.svc.EnterParty(ctx, c.PlayerID, c.ID, partyOKID)
	if err != nil {
		t.Fatalf("EnterParty: %v", err)
	}
	if partyReceipt.SoloAnnouncement != nil {
		t.Fatalf("EnterParty SoloAnnouncement = %+v, want nil", partyReceipt.SoloAnnouncement)
	}
	if used, err := quota.Used(ctx, c.ID); err != nil || used {
		t.Fatalf("successful EnterParty claimed quota: used=%v err=%v", used, err)
	}
	f.send(t, partyReceipt.Command.RunID, 0, "exit", "")

	// 3. New start identity can claim; lost commit ack reconciles from MariaDB and retains token.
	f.store.loseCommit.Store(true)
	ackReceipt, err := f.svc.Enroll(ctx, c.PlayerID, "lost-ack", soloAdmission("delve"))
	if err != nil || ackReceipt.Command.RunID == "" || ackReceipt.Version != 1 {
		t.Fatalf("lost commit ack Enroll = %+v, %v", ackReceipt, err)
	}
	wantAckAnn := runhost.SoloAnnouncement{Name: "delve", StageName: once.Name, Speed: 3, HasPassword: false}
	if ackReceipt.SoloAnnouncement == nil || *ackReceipt.SoloAnnouncement != wantAckAnn {
		t.Fatalf("lost commit ack SoloAnnouncement = %+v, want %+v", ackReceipt.SoloAnnouncement, wantAckAnn)
	}
	if mapped, err := f.store.FindStartKey(ctx, soloRunID("lost-ack")); err != nil || mapped != ackReceipt.Command.RunID {
		t.Fatalf("FindStartKey(lost-ack) = %q, %v; want %q", mapped, err, ackReceipt.Command.RunID)
	}
	if r, err := f.store.FindActorRun(ctx, c.ID); err != nil || r == nil || r.ID != ackReceipt.Command.RunID {
		t.Fatalf("FindActorRun after lost ack = %+v, %v", r, err)
	}
	if rec, err := f.store.FindRunReceipt(ctx, ackReceipt.Command.RunID, "enroll"); err != nil || rec == nil {
		t.Fatalf("FindRunReceipt after lost ack = %+v, %v", rec, err)
	}
	if used, err := quota.Used(ctx, c.ID); err != nil || !used {
		t.Fatalf("after lost ack Used = %v, %v; want true", used, err)
	}
	if list, err := f.svc.ListDungeons(ctx, c); err != nil || len(list) != 0 {
		t.Fatalf("ListDungeons while consumed = %+v, %v", list, err)
	}
	f.send(t, ackReceipt.Command.RunID, 0, "exit", "")

	// 4. Unreadable reconciliation outcome after an uncertain commit returns ErrRecovery and keeps the token.
	if err := timers.ReleaseLock(ctx, timer.CategoryDungeonOnce, c.ID); err != nil {
		t.Fatal(err)
	}
	f.store.armed.Store(false)
	f.store.loseCommit.Store(true)
	f.store.failReconcile.Store(true)
	unreadableKey := "unreadable-" + id.New()
	if _, err := f.svc.Enroll(ctx, c.PlayerID, unreadableKey, soloAdmission("delve")); !errors.Is(err, runhost.ErrRecovery) {
		t.Fatalf("unreadable outcome err = %v, want ErrRecovery", err)
	}
	if used, err := quota.Used(ctx, c.ID); err != nil || !used {
		t.Fatalf("unreadable outcome released token: used=%v err=%v", used, err)
	}
	f.store.failRead.Store(false)
	// Because loseCommit actually committed in MariaDB before dropping the ack, exit the run cleanly.
	unreadableRunID, err := f.store.FindStartKey(ctx, soloRunID(unreadableKey))
	if err != nil || unreadableRunID == "" {
		t.Fatalf("FindStartKey(%s) = %q, %v", unreadableKey, unreadableRunID, err)
	}
	f.send(t, unreadableRunID, 0, "exit", "")

	// 5. Cleanup after rollback never releases a successor token.
	if err := timers.ReleaseLock(ctx, timer.CategoryDungeonOnce, c.ID); err != nil {
		t.Fatal(err)
	}
	f.store.armed.Store(true)
	var releaseSuccessor func(context.Context) error
	f.store.onFail = func() {
		f.store.onFail = nil
		if err := timers.ReleaseLock(ctx, timer.CategoryDungeonOnce, c.ID); err != nil {
			t.Errorf("wake reset during onFail: %v", err)
		}
		var err error
		releaseSuccessor, err = quota.Acquire(ctx, c.ID, "successor-token")
		if err != nil {
			t.Errorf("successor Acquire during onFail: %v", err)
		}
	}
	if _, err := f.svc.Enroll(ctx, c.PlayerID, "stale-start", soloAdmission("delve")); !errors.Is(err, errInjected) {
		t.Fatalf("stale-start err = %v, want %v", err, errInjected)
	}
	f.store.armed.Store(false)
	if used, err := quota.Used(ctx, c.ID); err != nil || !used {
		t.Fatalf("cleanup released successor token: used=%v err=%v", used, err)
	}
	if err := releaseSuccessor(ctx); err != nil {
		t.Fatalf("releaseSuccessor: %v", err)
	}
	if used, err := quota.Used(ctx, c.ID); err != nil || used {
		t.Fatalf("expected successor token to be the exact active token: used=%v err=%v", used, err)
	}

	// 6. Rollback compensation runs inside the root SQL lock and cannot clobber a same-key retry.
	hookStore := &hookQuotaStore{OnceQuotaStore: timers}
	hookQuota := timer.NewOnceQuota(hookStore)
	f.cfg.Quota = hookQuota
	f.restart(t)

	sameKey := "same-key-" + id.New()
	sameStartKey := soloRunID(sameKey)
	var inRollback atomic.Bool
	var rollbackReleases atomic.Int32
	var retryOnce sync.Once
	var retryErr error
	var retryReceipt runhost.Receipt
	retryDone := make(chan struct{})

	f.store.armed.Store(true)
	f.store.onFail = func() {
		f.store.onFail = nil
		f.store.armed.Store(false)
		inRollback.Store(true)
	}
	hookStore.onRelease = func(targetID, token string) {
		if !inRollback.CompareAndSwap(true, false) {
			return
		}
		rollbackReleases.Add(1)
		if _, err := f.db.ExecContext(ctx, `SELECT version FROM runs WHERE start_key=? FOR UPDATE NOWAIT`, sameStartKey); err == nil {
			t.Errorf("runs row lock was already released before rollback compensation")
		}
		if _, err := f.db.ExecContext(ctx, `SELECT id FROM characters WHERE id=? FOR UPDATE NOWAIT`, c.ID); err == nil {
			t.Errorf("character row lock was already released before rollback compensation")
		}
		retryOnce.Do(func() {
			go func() {
				defer close(retryDone)
				retryReceipt, retryErr = f.svc.Enroll(ctx, c.PlayerID, sameKey, soloAdmission("delve"))
			}()
		})
	}

	if _, err := f.svc.Enroll(ctx, c.PlayerID, sameKey, soloAdmission("delve")); !errors.Is(err, errInjected) {
		t.Fatalf("first same-key Enroll err = %v, want %v", err, errInjected)
	}
	<-retryDone
	if retryErr != nil || retryReceipt.Command.RunID == "" {
		t.Fatalf("same-key retry Enroll = (%+v, %v), want non-empty runID", retryReceipt, retryErr)
	}
	if mapped, err := f.store.FindStartKey(ctx, sameStartKey); err != nil || mapped != retryReceipt.Command.RunID {
		t.Fatalf("FindStartKey(sameStartKey) = %q, %v; want %q", mapped, err, retryReceipt.Command.RunID)
	}
	if got := rollbackReleases.Load(); got != 1 {
		t.Fatalf("rollbackReleases = %d, want 1", got)
	}
	if used, err := hookQuota.Used(ctx, c.ID); err != nil || !used {
		t.Fatalf("same-key retry lost its reacquired quota token: used=%v err=%v", used, err)
	}
	if rec, err := f.store.FindRunReceipt(ctx, retryReceipt.Command.RunID, "enroll"); err != nil || rec == nil {
		t.Fatalf("same-key retry receipt missing: %+v, %v", rec, err)
	}
	f.send(t, retryReceipt.Command.RunID, 0, "exit", "")
}

// stage saves a direct edit of the run, as a crash-free prior command would.
func (f *runFixture) stage(t *testing.T, runID string, edit func(*dungeon.Run)) {
	t.Helper()
	r := f.run(t, runID)
	edit(r)
	if err := f.store.WithRunForUpdate(context.Background(), runID, false, func(ctx context.Context) error {
		version := r.Version
		r.Version++
		return f.store.SaveRun(ctx, *r, version)
	}); err != nil {
		t.Fatal(err)
	}
}

// Job 50's アイテムアラカルト runs a stored tool's own effect (exe_alacarte,
// _skill.cgi:3612–3627), so a stored item 101 also only shows the map.
func TestRunStoredDwarfBreadOnlyConsumes(t *testing.T) {
	f := newRunFixture(t, 1)
	ctx := context.Background()
	c := f.actors[0]
	if err := f.depots.Save(ctx, depot.Depot{CharacterID: c.ID, Capacity: depot.MinDepotCapacity, Items: []item.Instance{{ID: id.New(), DefinitionID: "item-101", Quantity: 1}}}); err != nil {
		t.Fatal(err)
	}
	runID := f.enterSolo(t)
	f.send(t, runID, 0, "advance", "")
	f.send(t, runID, 0, "north", "")
	f.stage(t, runID, func(r *dungeon.Run) {
		a := r.Actor(c.ID)
		// Item 158 opens the extended entry; MP 10 of 100 leaves room for a heal.
		a.Jobs.JobID, a.Jobs.SP, a.MP, a.MaxMP = "job-50", 250, 10, 100
		a.ItemDefinitionIDs = append(a.ItemDefinitionIDs, "item-158")
	})
	f.clock.add(3 * time.Second)
	cmd := runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: id.New(), Version: f.run(t, runID).Version, Action: "job-50-entry-7", TargetID: "item-101", Input: c.ID}
	if _, err := f.svc.Command(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	stored, err := f.depots.FindByCharacterID(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if mp := f.run(t, runID).Actor(c.ID).MP; mp >= 10 || len(stored.Items) != 0 {
		t.Fatal("stored dwarf bread", mp, stored.Items)
	}
}

// A summon on map15 draws from _data.cgi through the room command path
// (_skill.cgi:9832–9861): zero draws pick appearance slot 0, PR-4, scaled
// for a solo party by 1 + (1 − 2) × 0.05.
func TestRunMap15SummonDrawsFromDataFile(t *testing.T) {
	for _, tc := range []struct {
		name      string
		encounter bool
	}{{"empty room", false}, {"existing enemy", true}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRunFixture(t, 1)
			c := f.actors[0]
			if _, err := f.cfg.JobAssetRunner.ExecuteTransaction(context.Background(), economy.TransactionRequest{CharacterID: c.ID, Grant: economy.ResourceGrant{ItemDefinitionID: "item-078", ItemQuantity: 1}}, nil); err != nil {
				t.Fatal(err)
			}
			runID := f.enterMap(t, mapDef(t, dungeon.NativeMap15ID))
			wantTeam := "enemies"
			if tc.encounter {
				f.send(t, runID, 0, "north", "")
			}
			f.restart(t)
			before := f.run(t, runID)
			if tc.encounter {
				wantTeam = enemyAt(t, before, 0).TeamID
			} else if len(before.Enemies) != 0 {
				t.Fatal("expected empty room before tool", before.Enemies)
			}
			f.send(t, runID, 0, "tool", "")
			f.restart(t)
			after := f.run(t, runID)
			if after.Version != before.Version+1 || len(after.Enemies) != len(before.Enemies)+1 {
				t.Fatalf("after tool: version %d, enemies %v", after.Version, after.Enemies)
			}
			if held := after.Actor(c.ID).HeldToolID; held != nil && *held != "" {
				t.Fatalf("still holding %q after tool", *held)
			}
			index := slices.IndexFunc(after.Enemies, func(id string) bool { return !slices.Contains(before.Enemies, id) })
			if index == -1 {
				t.Fatal("no new enemy", after.Enemies)
			}
			a := enemyAt(t, after, index)
			if a.Name != "PR-4 I" || a.HP != 142 || a.TeamID != wantTeam {
				t.Fatalf("summoned %s with HP %d on team %q, want PR-4 I with HP 142 on team %q", a.Name, a.HP, a.TeamID, wantTeam)
			}
		})
	}
}

func TestDungeonSoloAnnouncementFacts(t *testing.T) {
	f := newRunFixture(t, 1)
	d := testDungeon()
	c := f.actors[0]
	ctx := context.Background()

	protected := runhost.Admission{ActorID: c.ID, Name: "solo-delve", StageID: " " + d.ID + " ", Speed: 25, Password: "secret"}
	entry, err := f.svc.Enroll(ctx, c.PlayerID, "solo-delve-"+c.ID, protected)
	if err != nil {
		t.Fatal(err)
	}
	want := runhost.SoloAnnouncement{Name: "solo-delve", StageName: d.Name, Speed: 25, HasPassword: true}
	if entry.SoloAnnouncement == nil || *entry.SoloAnnouncement != want {
		t.Fatalf("fresh protected dungeon SoloAnnouncement = %+v, want %+v", entry.SoloAnnouncement, want)
	}
	dup, err := f.svc.Enroll(ctx, c.PlayerID, "solo-delve-"+c.ID, protected)
	if err != nil || dup.SoloAnnouncement != nil {
		t.Fatalf("duplicate dungeon Enroll: announcement=%+v err=%v", dup.SoloAnnouncement, err)
	}
	replayed, err := f.svc.ReplaySolo(ctx, c.PlayerID, "solo-delve-"+c.ID, protected)
	if err != nil || replayed == nil || replayed.SoloAnnouncement != nil {
		t.Fatalf("dungeon ReplaySolo: receipt=%+v err=%v", replayed, err)
	}
	saved, err := f.store.FindRunReceipt(ctx, entry.Command.RunID, "enroll")
	if err != nil || saved == nil || saved.SoloAnnouncement != nil || strings.Contains(saved.Command.Input, "secret") || strings.Contains(saved.Command.Input, "password_hash") {
		t.Fatalf("saved dungeon receipt leaked password or kept announcement: %+v err=%v", saved, err)
	}
}
