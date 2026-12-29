package boss_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/boss"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/stagedata"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/battletest"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
)

type sealClock struct{ nanos atomic.Int64 }

func (c *sealClock) Now() time.Time      { return time.Unix(0, c.nanos.Load()).UTC() }
func (c *sealClock) Add(d time.Duration) { c.nanos.Add(int64(d)) }
func (c *sealClock) Set(t time.Time)     { c.nanos.Store(t.UnixNano()) }

type sealPenalty struct{}

// sealTamer accepts every capture; a boss defeat may roll one.
type sealTamer struct{}

func (sealTamer) TameMonster(context.Context, string, string, string) error { return nil }

// defeatRecorder keeps the monster book records of a room's defeats.
type defeatRecorder struct {
	records []battle.DefeatedMonsterRecord
}

func (d *defeatRecorder) RecordMonsterDefeat(_ context.Context, _ string, record battle.DefeatedMonsterRecord) (added, completed bool, err error) {
	d.records = append(d.records, record)
	return true, false, nil
}

func (sealPenalty) ExtendLockUntil(context.Context, string, string, time.Time) error { return nil }

// sealUnsealClock is a fixed unseal timestamp.
type sealUnsealClock struct{ at *time.Time }

func (c sealUnsealClock) GetUnsealedAt(context.Context) (*time.Time, error) { return c.at, nil }

// fixedRNG answers every draw with the same fraction, so an NPC selects its last choice when near 1.
type fixedRNG struct{ v float64 }

func (r fixedRNG) Float64() float64 { return r.v }
func (r fixedRNG) Intn(n int) int   { return min(n-1, int(r.v*float64(n))) }

// lossyStore reports one committed run transaction as failed (a lost acknowledgement),
// or forces one transaction to roll back and runs an optional post-rollback hook.
type lossyStore struct {
	runhost.Store[boss.Run]
	lose     *atomic.Bool
	rollback *atomic.Pointer[func() error]
	owned    map[string]bool
}

func (s lossyStore) ListRuns(ctx context.Context, kind string) ([]runhost.State, error) {
	if len(s.owned) == 0 {
		return nil, nil
	}
	runs, err := s.Store.ListRuns(ctx, kind)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(runs, func(r runhost.State) bool { return !s.owned[r.ID] }), nil
}

func (s lossyStore) ListIdleCandidates(ctx context.Context, kind string, cutoff time.Time, after string, limit int) ([]runhost.IdleCandidate, error) {
	var owned []runhost.IdleCandidate
	for len(owned) < min(limit, len(s.owned)) {
		remaining := limit - len(owned)
		page, err := s.Store.ListIdleCandidates(ctx, kind, cutoff, after, remaining)
		if err != nil {
			return nil, err
		}
		for _, candidate := range page {
			if s.owned[candidate.ID] {
				owned = append(owned, candidate)
			}
		}
		if len(page) < remaining {
			break
		}
		after = page[len(page)-1].Cursor
	}
	return owned, nil
}

// Retirement can delete other fixtures' rows. Database coverage lives in run_retention_test.go.
func (lossyStore) RetireDisposedRuns(context.Context, time.Duration, int) error { return nil }

type sweepScopeStore struct{ runhost.Store[boss.Run] }

func (sweepScopeStore) ListRuns(context.Context, string) ([]runhost.State, error) {
	return []runhost.State{{ID: "other"}, {ID: "owned"}}, nil
}

func (sweepScopeStore) ListIdleCandidates(_ context.Context, _ string, _ time.Time, after string, _ int) ([]runhost.IdleCandidate, error) {
	switch after {
	case "":
		return []runhost.IdleCandidate{{ID: "other", Cursor: "first"}}, nil
	case "first":
		return []runhost.IdleCandidate{{ID: "owned", Cursor: "second"}}, nil
	default:
		return nil, nil
	}
}

func (sweepScopeStore) RetireDisposedRuns(context.Context, time.Duration, int) error {
	return errors.New("global retirement called")
}

func TestSealingSweepStoreScopesRunOperations(t *testing.T) {
	ctx := context.Background()
	store := lossyStore{Store: sweepScopeStore{}, owned: map[string]bool{"owned": true}}
	runs, err := store.ListRuns(ctx, "boss")
	if err != nil || len(runs) != 1 || runs[0].ID != "owned" {
		t.Fatalf("runs = %+v, error = %v", runs, err)
	}
	candidates, err := store.ListIdleCandidates(ctx, "boss", time.Time{}, "", 1)
	if err != nil || len(candidates) != 1 || candidates[0].ID != "owned" {
		t.Fatalf("idle candidates = %+v, error = %v", candidates, err)
	}
	if err := store.RetireDisposedRuns(ctx, 24*time.Hour, 1); err != nil {
		t.Fatal(err)
	}
}

func (s lossyStore) WithRunForUpdate(ctx context.Context, id string, create bool, fn func(context.Context) error) error {
	if s.rollback != nil {
		if after := s.rollback.Swap(nil); after != nil {
			injected := errors.New("rolled back before commit")
			err := s.Store.WithRunForUpdate(ctx, id, create, func(ctx context.Context) error {
				if err := fn(ctx); err != nil {
					return err
				}
				return injected
			})
			if errors.Is(err, injected) {
				if hookErr := (*after)(); hookErr != nil {
					return hookErr
				}
			}
			return err
		}
	}
	err := s.Store.WithRunForUpdate(ctx, id, create, fn)
	if err == nil && s.lose.CompareAndSwap(true, false) {
		return errors.New("lost acknowledgement")
	}
	return err
}

type sealFixture struct {
	db       *sql.DB
	chars    *database.CharacterRepository
	invs     *database.InventoryRepository
	runner   *economy.Service
	clock    *sealClock
	lose     atomic.Bool
	rollback atomic.Pointer[func() error]
	owned    map[string]bool
	banquet  atomic.Int32
	news     atomic.Int32
	defeats  defeatRecorder
	stage    boss.BossStage
	cfg      boss.RunConfig
	svc      *boss.RunService
}

// newSealFixture runs one test-owned stage (a unique ID keeps its room slot
// apart on the shared database) whose bosses are weak unless strong is set.
func newSealFixture(t *testing.T, rng random.Generator, bosses ...boss.BossMonster) *sealFixture {
	t.Helper()
	if len(bosses) == 0 {
		bosses = []boss.BossMonster{{Name: "王", HP: 1, Attack: 1, Agility: 1, Crystals: 5, Species: "monster-190"}}
	}
	return newStageFixture(t, rng, boss.BossStage{Name: "@試練@", LeaderName: bosses[0].Name, Speed: 12, MaxMembers: 6,
		Treasures: stagedata.Treasure{Items: []string{"item-059"}}, Bosses: bosses})
}

func newStageFixture(t *testing.T, rng random.Generator, stage boss.BossStage) *sealFixture {
	t.Helper()
	f := &sealFixture{db: database.OpenTestDB(t), clock: &sealClock{}, owned: make(map[string]bool)}
	t0 := time.Date(2026, 4, 1, 3, 0, 0, 0, time.UTC)
	// The room opens 20 minutes after the unseal, so the clocks tell the multipliers apart.
	f.clock.Set(t0.Add(20 * time.Minute))
	var err error
	if f.chars, err = database.NewCharacterRepository(f.db); err != nil {
		t.Fatal(err)
	}
	if f.invs, err = database.NewInventoryRepository(f.db); err != nil {
		t.Fatal(err)
	}
	store, err := database.NewRunRepository[boss.Run](f.db)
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
	runner, err := economy.NewService(f.chars, f.invs, economy.WithTransactionProvider(tx))
	if err != nil {
		t.Fatal(err)
	}
	f.runner = runner
	jobs, err := job.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := battle.NewService(battletest.WithStubs(), battle.WithCharacterRepository(f.chars), battle.WithCustomSkillRepository(customs), battle.WithInventoryRepository(f.invs), battle.WithDepotRepository(depots), battle.WithEquipmentRepository(equips), battle.WithJobHistoryRepository(history), battle.WithTransactionProvider(tx), battle.WithTransactionRunner(runner))
	if err != nil {
		t.Fatal(err)
	}
	adapter.SetMonsterTamer(sealTamer{})
	adapter.SetMonsterDefeatRecorder(&f.defeats)
	stage.ID = "kt-" + id.New()[:12]
	f.stage = stage
	f.cfg = boss.RunConfig{
		Common: runhosttest.WithStubs(runhost.Common{
			Characters: f.chars, Inventories: f.invs, Builder: adapter, Settler: adapter,
			Jobs: jobs, Penalty: sealPenalty{}, Clock: f.clock, RNG: rng,
			JobAssetRunner: runner, JobAssetDepots: depots, JobAssetEquipment: equips,
			ExitEffects: func(context.Context, string) (*runhost.DeliveryOutcome, error) { return nil, nil },
		}),
		Store: lossyStore{Store: store, lose: &f.lose, rollback: &f.rollback, owned: f.owned}, UnsealClock: sealUnsealClock{at: &t0},
		News: func(context.Context, string, string) error {
			f.news.Add(1)
			return nil
		},
		Stages: []boss.BossStage{f.stage},
	}
	f.restart(t)
	return f
}

func (f *sealFixture) restart(t *testing.T) {
	t.Helper()
	var err error
	if f.svc, err = boss.NewRunService(f.cfg); err != nil {
		t.Fatal(err)
	}
	f.svc.SetBanquet(func(context.Context) error { f.banquet.Add(1); return nil })
}

func (f *sealFixture) open(t *testing.T) string {
	t.Helper()
	if err := f.svc.OpenSealingRooms(context.Background(), "テスト", []corebattle.LifetimeActor{{Participant: corebattle.Participant{ID: "u", Name: "U"}}}); err != nil {
		t.Fatal(err)
	}
	return f.room(t).ID
}

func (f *sealFixture) room(t *testing.T) *boss.Run {
	t.Helper()
	rooms, err := f.svc.Rooms(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rooms) == 0 {
		return nil
	}
	return &rooms[0]
}

// hero is a strong level-99 character, so defeat rewards never level it up.
func (f *sealFixture) hero(t *testing.T) corecharacter.Character {
	t.Helper()
	ctx := context.Background()
	c, err := database.CreateTestCharacterWithFunds(ctx, f.db, id.New()[:8], 0)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, f.db, c)
	c.Level, c.Stats = 99, corecharacter.Stats{HP: 900, MaxHP: 900, MP: 100, MaxMP: 100, Attack: 900, Defense: 900, Agility: 900}
	if err := f.chars.Update(ctx, c); err != nil {
		t.Fatal(err)
	}
	return c
}

func (f *sealFixture) join(t *testing.T, c corecharacter.Character, runID string) {
	t.Helper()
	if _, err := f.svc.Join(context.Background(), c.PlayerID, c.ID, runID, id.New()); err != nil {
		t.Fatal(err)
	}
}

func (f *sealFixture) command(c corecharacter.Character, runID, action, target string) (runhost.Receipt, error) {
	f.clock.Add(13 * time.Second)
	run, err := f.svc.FindSlot(context.Background(), "sealing:"+f.stage.ID)
	if err != nil {
		return runhost.Receipt{}, err
	}
	version := 0
	if run != nil {
		version = run.Version
	}
	return f.svc.Command(context.Background(), runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: id.New(), Version: version, Action: action, TargetID: target})
}

// defeat attacks target until it falls.
func (f *sealFixture) defeat(t *testing.T, c corecharacter.Character, runID, target string) {
	t.Helper()
	for range 30 {
		if a := f.room(t).Actor(target); a == nil || a.HP <= 0 {
			return
		}
		if _, err := f.command(c, runID, "attack", target); err != nil {
			t.Fatal(err)
		}
	}
	t.Fatalf("%s survived", target)
}

func (f *sealFixture) character(t *testing.T, characterID string) corecharacter.Character {
	t.Helper()
	c, err := f.chars.FindByID(context.Background(), characterID)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// editRun rewrites the saved room under its run lock.
func (f *sealFixture) editRun(t *testing.T, runID string, edit func(*boss.Run)) {
	t.Helper()
	store, err := database.NewRunRepository[boss.Run](f.db)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.WithRunForUpdate(context.Background(), runID, false, func(ctx context.Context) error {
		r, err := store.FindRun(ctx, runID)
		if err != nil {
			return err
		}
		edit(r)
		r.Version++
		return store.SaveRun(ctx, *r, r.Version-1)
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSealingRoomOperationLoop(t *testing.T) {
	f := newSealFixture(t, random.Default(), boss.BossMonster{Name: "王", HP: 1, Attack: 1, Agility: 1, EXP: 22, Gold: 10, Crystals: 5, Species: "monster-190"})
	ctx := context.Background()
	runID := f.open(t)
	a, ally, late := f.hero(t), f.hero(t), f.hero(t)
	key := id.New()
	joined, err := f.svc.Join(ctx, a.PlayerID, a.ID, runID, key)
	if err != nil || joined.JoinedRoomName != f.stage.Name {
		t.Fatalf("fresh join room name = %q, want %q, err=%v", joined.JoinedRoomName, f.stage.Name, err)
	}
	replayed, err := f.svc.Join(ctx, a.PlayerID, a.ID, runID, key)
	if err != nil || replayed.JoinedRoomName != "" || replayed.Version != joined.Version {
		t.Fatalf("replayed join = %+v, %v", replayed, err)
	}
	if got := f.character(t, a.ID).Tired; got != a.Tired+20 {
		t.Fatalf("join tired = %d, want %d", got, a.Tired+20)
	}
	f.assertQuestRow(t, runID, 1, true, a.Name)
	before := f.room(t).Version
	if _, err := f.svc.GetActorRun(ctx, a.PlayerID, a.ID); err != nil {
		t.Fatal(err)
	}
	if f.room(t).Version != before {
		t.Fatal("reading the room advanced it")
	}
	if _, err := f.command(a, runID, "seal", ""); !errors.Is(err, boss.ErrEnemiesRemain) {
		t.Fatalf("seal with enemies = %v", err)
	}
	f.join(t, ally, runID)
	leader := f.room(t).Leader
	f.defeat(t, a, runID, leader)
	run, err := f.svc.GetActorRun(ctx, a.PlayerID, a.ID)
	if err != nil || run == nil {
		t.Fatal(run, err)
	}
	// The boss's 5 crystals doubled 20 minutes after the unseal.
	want := runhost.Earnings{EXP: 22, Gold: 10, Crystals: 10}
	if got, stock := run.Recipient.Applied, f.room(t).Recipients[ally.ID].Pending; got != want || stock != want {
		t.Fatalf("credit = %+v, ally stock = %+v, want %+v each", got, stock, want)
	}
	if _, err := f.command(a, runID, "seal", ""); err != nil {
		t.Fatal(err)
	}
	r := f.room(t)
	if r.Round != 2 || len(r.Boxes) != 2 || f.character(t, a.ID).HeroCount != a.HeroCount+1 || f.news.Load() != 2 || f.banquet.Load() != 1 {
		t.Fatalf("sealed room: round=%d boxes=%v hero=%d news=%d banquet=%d", r.Round, r.Boxes, f.character(t, a.ID).HeroCount, f.news.Load(), f.banquet.Load())
	}
	if _, err := f.command(a, runID, "seal", ""); !errors.Is(err, boss.ErrSealed) {
		t.Fatalf("second seal = %v", err)
	}
	// The defeated leader boss still names the room.
	f.assertQuestRow(t, runID, 2, false, a.Name, ally.Name)
	if _, err := f.svc.Join(ctx, late.PlayerID, late.ID, runID, id.New()); !errors.Is(err, boss.ErrSealed) {
		t.Fatalf("join after sealing = %v", err)
	}
	receipt, err := f.command(a, runID, "chest", r.Boxes[0].ID)
	if err != nil || receipt.Box == nil || receipt.Box.DeliveredTo == "" {
		t.Fatalf("chest = %+v, %v", receipt.Box, err)
	}
	if _, err := f.command(a, runID, "exit", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.command(ally, runID, "exit", ""); err != nil {
		t.Fatal(err)
	}
	if f.room(t) != nil {
		t.Fatal("the last exit after sealing must delete the room")
	}
}

// assertQuestRow checks the room's quest-list row (quest.cgi:149–153).
func (f *sealFixture) assertQuestRow(t *testing.T, runID string, round int, joinable bool, members ...string) {
	t.Helper()
	rows, err := f.svc.QuestRooms(context.Background())
	if err != nil || len(rows) != 1 {
		t.Fatalf("quest rows = %+v, %v", rows, err)
	}
	row := rows[0]
	members = append([]string{}, members...)
	want := runhost.QuestRoom{RoomID: runID, Name: f.stage.Name, Speed: f.stage.Speed, StageID: f.stage.ID, NeedJoin: f.stage.NeedJoin, Round: round,
		LeaderName: f.stage.LeaderName, MemberNames: members, MaxMembers: f.stage.MaxMembers, AllowSpectators: true}
	if !reflect.DeepEqual(row.QuestRoom, want) || row.Joinable != joinable {
		t.Fatalf("quest row = %+v, want %+v joinable=%t", row, want, joinable)
	}
}

// A full room offers ＠けんがく instead of ＠さんか.
func TestSealingRoomFullRow(t *testing.T) {
	f := newStageFixture(t, random.Default(), boss.BossStage{Name: "@狭間@", LeaderName: "王", Speed: 12, MaxMembers: 1, NeedJoin: "hp_100_o",
		Bosses: []boss.BossMonster{{Name: "王", HP: 1, Attack: 1, Agility: 1, Species: "monster-190"}}})
	runID := f.open(t)
	a := f.hero(t)
	f.assertQuestRow(t, runID, 1, true)
	f.join(t, a, runID)
	f.assertQuestRow(t, runID, 1, false, a.Name)
}

func TestSealingRoomLastExitKeepsLivingLeader(t *testing.T) {
	f := newSealFixture(t, random.Default(),
		boss.BossMonster{Name: "王", HP: 1, Attack: 1, Agility: 1},
		boss.BossMonster{Name: "壁", HP: 900000, Defense: 900000, Attack: 1, Agility: 1})
	ctx := context.Background()
	runID := f.open(t)
	a, b, watcher := f.hero(t), f.hero(t), f.hero(t)
	watch := func() {
		t.Helper()
		before := f.room(t)
		if err := f.svc.AdmitSpectator(ctx, runID, ""); err != nil {
			t.Errorf("admit spectator: %v", err)
		}
		view, err := f.svc.SpectateRoom(ctx, watcher.ID, runID)
		if err != nil || view == nil || view.RunID != runID || len(view.Actors) != len(before.Battle.Actors) {
			t.Errorf("spectate room: %+v, %v", view, err)
		}
		if after := f.room(t); !reflect.DeepEqual(before, after) {
			t.Fatal("spectating changed the stored room")
		}
	}
	watch()
	f.assertQuestRow(t, runID, 1, true)
	f.join(t, a, runID)
	watch()
	if _, err := f.command(a, runID, "exit", ""); err != nil {
		t.Fatal(err)
	}
	r := f.room(t)
	if r == nil || len(r.Roster) != 0 || r.Actor(r.Leader) == nil {
		t.Fatalf("a room with its leader alive must survive its last exit: %+v", r)
	}
	watch()
	wall := r.Enemies[1]
	f.editRun(t, runID, func(r *boss.Run) { r.Actor(wall).HP = 777 })
	// A later joiner meets the stored enemy state.
	f.join(t, b, runID)
	if got := f.room(t).Actor(wall).HP; got != 777 {
		t.Fatalf("joiner saw wall HP %d", got)
	}
	f.defeat(t, b, runID, f.room(t).Leader)
	if _, err := f.command(b, runID, "exit", ""); err != nil {
		t.Fatal(err)
	}
	if f.room(t) != nil {
		t.Fatal("the last exit deletes the room once the leader is defeated, even before sealing")
	}
	if view, err := f.svc.SpectateRoom(ctx, watcher.ID, runID); err != nil || view != nil {
		t.Fatalf("spectating a disposed room: %+v, %v", view, err)
	}
	if err := f.svc.AdmitSpectator(ctx, runID, ""); !errors.Is(err, runhost.ErrNotFound) {
		t.Fatalf("admission to a disposed room: %v", err)
	}
}

// _add_monster_book.cgi prints 封印戦 for every king stage, never the room's name.
func TestSealingRoomCaptureHabitat(t *testing.T) {
	f := newSealFixture(t, fixedRNG{v: .004}) // wins the 1/200 capture roll; 0 would never hit
	runID := f.open(t)
	hero := f.hero(t)
	f.join(t, hero, runID)
	f.defeat(t, hero, runID, f.room(t).Enemies[0])
	if len(f.defeats.records) != 1 || f.defeats.records[0].Habitat != "封印戦" {
		t.Fatalf("monster book records = %+v", f.defeats.records)
	}
}

func TestSealingRoomDejonRemovesFallenPlayers(t *testing.T) {
	// The NPC draws its last choice, デジョン, from こうげき and デジョン.
	f := newSealFixture(t, fixedRNG{v: 0.99}, boss.BossMonster{Name: "王", HP: 900000, Defense: 900000, Attack: 1, Agility: 1})
	ctx := context.Background()
	runID := f.open(t)
	a, b, c := f.hero(t), f.hero(t), f.hero(t)
	f.join(t, a, runID)
	f.join(t, b, runID)
	f.join(t, c, runID)
	f.editRun(t, runID, func(r *boss.Run) {
		r.Actor(a.ID).HP = 0
		r.Actor(c.ID).HP = 0
		p := r.Recipients[a.ID]
		p.Pending.Gold = 7
		r.Recipients[a.ID] = p
	})
	leader := f.room(t).Leader
	if _, err := f.command(b, runID, "attack", leader); err != nil {
		t.Fatal(err)
	}
	r := f.room(t)
	if !r.HoldsPlace(a.ID) || !r.HoldsPlace(c.ID) || len(r.Roster) != 1 || r.Recipients[a.ID].Disposition != runhost.DispositionRemoved || !r.Retained {
		t.Fatalf("dejon: roster=%v recipient=%+v retained=%v", r.Roster, r.Recipients[a.ID], r.Retained)
	}
	wantOp := runhost.LoggedOperation{First: runhost.LoggedStep{Name: "空間追放"}}
	wantNarration := []runhost.LoggedNarration{
		{Kind: corebattle.NarrateBanished, Target: &runhost.LoggedName{Name: a.Name}},
		{Kind: corebattle.NarrateBanished, Target: &runhost.LoggedName{Name: c.Name}},
	}
	if len(r.Log) == 0 {
		t.Fatal("dejon: empty battle log")
	}
	if npc := r.Log[len(r.Log)-1]; npc.SpeakerKind != placelog.SpeakerNPC || npc.Name != "王" || npc.Operation == nil || *npc.Operation != wantOp || !reflect.DeepEqual(npc.Narration, wantNarration) {
		t.Fatalf("dejon NPC log row = %+v (op=%+v narration=%+v), want speaker=%q name=%q op=%+v narration=%+v", npc, npc.Operation, npc.Narration, placelog.SpeakerNPC, "王", wantOp, wantNarration)
	}
	if got := f.character(t, a.ID).Tired; got != a.Tired+50 {
		t.Fatalf("dejon tired = %d, want join 20 + dejon 30", got)
	}
	if run, err := f.svc.GetActorRun(ctx, a.PlayerID, a.ID); err != nil || run != nil {
		t.Fatalf("banished member still enrolled: %+v %v", run, err)
	}
	ledger := func() runhost.Earnings {
		t.Helper()
		var p runhost.Recipient
		var data []byte
		if err := f.db.QueryRowContext(ctx, `SELECT recipient_json FROM run_recipients WHERE run_id=? AND character_id=?`, runID, a.ID).Scan(&data); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &p); err != nil {
			t.Fatal(err)
		}
		return p.Pending
	}
	if got := ledger(); got.Gold != 7 {
		t.Fatalf("banished stock = %+v, want 7 gold retained", got)
	}
	// A retained claim elsewhere pays the stock from the ledger row; a later command
	// in this room must not restore it from the room's stale snapshot.
	if _, err := f.db.ExecContext(ctx, `UPDATE run_recipients SET recipient_json=JSON_SET(recipient_json,'$.pending.gold',0,'$.applied.gold',7) WHERE run_id=? AND character_id=?`, runID, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.command(b, runID, "attack", leader); err != nil {
		t.Fatal(err)
	}
	// The second Dejon meets both standing lines, then the response drops them.
	r = f.room(t)
	if npc := r.Log[len(r.Log)-1]; npc.SpeakerKind != placelog.SpeakerNPC || npc.Operation == nil || *npc.Operation != wantOp || !reflect.DeepEqual(npc.Narration, wantNarration) {
		t.Fatalf("second dejon log row = %+v (op=%+v narration=%+v)", npc, npc.Operation, npc.Narration)
	}
	if got := f.character(t, a.ID).Tired; got != a.Tired+80 || r.Actor(a.ID) != nil || r.Actor(c.ID) != nil {
		t.Fatalf("second dejon: tired = %d, want join 20 + 2 dejon 60; actors=%+v", got, r.Battle.Actors)
	}
	if _, err := f.command(b, runID, "attack", leader); err != nil {
		t.Fatal(err)
	}
	r = f.room(t)
	if npc := r.Log[len(r.Log)-1]; npc.Operation == nil || *npc.Operation != wantOp || len(npc.Narration) != 0 || f.character(t, a.ID).Tired != a.Tired+80 {
		t.Fatalf("dejon with no fallen lines: log row = %+v", npc)
	}
	if got := ledger(); got.Gold != 0 {
		t.Fatalf("paid stock came back: %+v", got)
	}
	// With the line gone the player may join again, carrying only the ledger's stock.
	f.join(t, a, runID)
	if got := f.room(t).Recipients[a.ID]; got.Disposition != "" || got.Pending.Gold != 0 {
		t.Fatalf("rejoined recipient = %+v", got)
	}
}

func TestSealingRoomDejonBanishesFallenNPCs(t *testing.T) {
	// The NPC draws its last choice, デジョン, from こうげき and デジョン.
	f := newSealFixture(t, fixedRNG{v: 0.99},
		boss.BossMonster{Name: "王", HP: 900000, Defense: 900000, Attack: 1, Agility: 1},
		boss.BossMonster{Name: "従者", HP: 1, Attack: 1, Agility: 1})
	runID := f.open(t)
	a, b := f.hero(t), f.hero(t)
	f.join(t, a, runID)
	f.join(t, b, runID)
	leader := f.room(t).Leader
	minion := f.room(t).Enemies[1]
	f.editRun(t, runID, func(r *boss.Run) {
		r.Actor(minion).HP = 0
		r.Actor(a.ID).HP = 0
		r.Battle.Actors = append(r.Battle.Actors,
			corebattle.LifetimeActor{
				Participant:    corebattle.Participant{ID: "summoned-1", Name: "援護者", TeamID: r.Actor(b.ID).TeamID, HP: 0, MaxHP: 100, Gear: &corebattle.BattleGearStats{}},
				RosterIdentity: "calling-59", Tension: 1,
			},
			corebattle.LifetimeActor{
				Participant: corebattle.Participant{ID: "summoned-2", Name: "召喚獣", TeamID: r.Actor(leader).TeamID, HP: 0, MaxHP: 100, Gear: &corebattle.BattleGearStats{}},
				NPC:         true, RosterIdentity: "calling-60", Tension: 1,
			},
		)
	})
	if _, err := f.command(b, runID, "attack", leader); err != nil {
		t.Fatal(err)
	}
	r := f.room(t)
	if r.Actor(minion) != nil || !r.HoldsPlace(a.ID) || r.Actor("summoned-1") != nil || r.Actor("summoned-2") != nil {
		t.Fatalf("fallen actors not removed after dejon: actors=%+v", r.Battle.Actors)
	}
	if !slices.Equal(r.Roster, []string{b.ID}) || !slices.Equal(r.Enemies, []string{leader}) {
		t.Fatalf("dejon: roster=%v enemies=%v, want [%s] / [%s]", r.Roster, r.Enemies, b.ID, leader)
	}
	if _, hasHelper := r.Recipients["summoned-1"]; hasHelper {
		t.Fatalf("player helper unexpectedly added to recipients: %+v", r.Recipients["summoned-1"])
	}
	if _, hasNPCHelper := r.Recipients["summoned-2"]; hasNPCHelper {
		t.Fatalf("NPC helper unexpectedly added to recipients: %+v", r.Recipients["summoned-2"])
	}
	if _, hasMinion := r.Recipients[minion]; hasMinion {
		t.Fatalf("enemy unexpectedly added to recipients: %+v", r.Recipients[minion])
	}
	if r.Recipients[a.ID].Disposition != runhost.DispositionRemoved {
		t.Fatalf("banished player disposition = %q, want %q", r.Recipients[a.ID].Disposition, runhost.DispositionRemoved)
	}
	if got := f.character(t, a.ID).Tired; got != a.Tired+50 {
		t.Fatalf("banished player tired = %d, want %d", got, a.Tired+50)
	}
	if got := f.character(t, b.ID).Tired; got != b.Tired+20 {
		t.Fatalf("surviving player tired = %d, want %d", got, b.Tired+20)
	}
	wantOp := runhost.LoggedOperation{First: runhost.LoggedStep{Name: "空間追放"}}
	wantNarration := []runhost.LoggedNarration{
		{Kind: corebattle.NarrateBanished, Target: &runhost.LoggedName{Name: "従者", NPC: true}},
		{Kind: corebattle.NarrateBanished, Target: &runhost.LoggedName{Name: a.Name}},
		{Kind: corebattle.NarrateBanished, Target: &runhost.LoggedName{Name: "援護者"}},
		{Kind: corebattle.NarrateBanished, Target: &runhost.LoggedName{Name: "召喚獣", NPC: true}},
	}
	if len(r.Log) == 0 {
		t.Fatal("dejon: empty battle log")
	}
	if npc := r.Log[len(r.Log)-1]; npc.SpeakerKind != placelog.SpeakerNPC || npc.Name != "王" || npc.Operation == nil || *npc.Operation != wantOp || !reflect.DeepEqual(npc.Narration, wantNarration) {
		t.Fatalf("dejon NPC log row = %+v (op=%+v narration=%+v), want speaker=%q name=%q op=%+v narration=%+v", npc, npc.Operation, npc.Narration, placelog.SpeakerNPC, "王", wantOp, wantNarration)
	}

	// Second phase: no member has fallen.
	f.editRun(t, runID, func(r *boss.Run) {
		r.Battle.Actors = append(r.Battle.Actors, corebattle.LifetimeActor{
			Participant: corebattle.Participant{ID: "summoned-3", Name: "身代わり", TeamID: r.Actor(b.ID).TeamID, HP: 0, MaxHP: 100, Gear: &corebattle.BattleGearStats{}},
			NPC:         true, RosterIdentity: "dummy", Tension: 1,
		})
	})
	if _, err := f.command(b, runID, "attack", leader); err != nil {
		t.Fatal(err)
	}
	r = f.room(t)
	if r.Actor("summoned-3") != nil || !slices.Equal(r.Roster, []string{b.ID}) {
		t.Fatalf("NPC-only dejon: actor=%+v roster=%v", r.Actor("summoned-3"), r.Roster)
	}
	if got := f.character(t, b.ID).Tired; got != b.Tired+20 {
		t.Fatalf("surviving player tired after NPC-only dejon = %d, want %d", got, b.Tired+20)
	}
	wantNPCOnlyNarration := []runhost.LoggedNarration{
		{Kind: corebattle.NarrateBanished, Target: &runhost.LoggedName{Name: a.Name}}, // the line still standing from the first phase
		{Kind: corebattle.NarrateBanished, Target: &runhost.LoggedName{Name: "身代わり", NPC: true}},
	}
	if npc := r.Log[len(r.Log)-1]; npc.SpeakerKind != placelog.SpeakerNPC || npc.Name != "王" || npc.Operation == nil || *npc.Operation != wantOp || !reflect.DeepEqual(npc.Narration, wantNPCOnlyNarration) {
		t.Fatalf("NPC-only dejon log row = %+v (op=%+v narration=%+v), want narration=%+v", npc, npc.Operation, npc.Narration, wantNPCOnlyNarration)
	}
}

// ＠ふういん reads the Chapel blessing set through runhost.Common:
// the treasure blessing adds a chest on a 1/5 roll (_npc_action.cgi:501).
func TestSealingRoomTreasureBlessing(t *testing.T) {
	f := newSealFixture(t, fixedRNG{v: 0})
	f.cfg.Blessings = dropBlessing{}
	f.restart(t)
	runID := f.open(t)
	a := f.hero(t)
	f.join(t, a, runID)
	f.editRun(t, runID, func(r *boss.Run) { r.Actor(r.Leader).HP = 0 })
	if _, err := f.command(a, runID, "seal", ""); err != nil {
		t.Fatal(err)
	}
	if got := len(f.room(t).Boxes); got != 2 {
		t.Fatalf("blessed chests = %d, want 2", got)
	}
}

type dropBlessing struct{}

func (dropBlessing) GetActiveBlessing(context.Context, string) (battle.Blessing, error) {
	return battle.BlessingTreasure, nil
}

// A level-up in ＠ふういん's action tail must keep the Hero Count the seal just added.
func TestSealingRoomSealLevelUpKeepsHeroCount(t *testing.T) {
	f := newSealFixture(t, random.Default())
	ctx := context.Background()
	runID := f.open(t)
	a := f.hero(t)
	a.Level, a.Experience = 10, 0
	if err := f.chars.Update(ctx, a); err != nil {
		t.Fatal(err)
	}
	f.join(t, a, runID)
	f.editRun(t, runID, func(r *boss.Run) {
		r.Actor(r.Leader).HP = 0
		p := r.Recipients[a.ID]
		p.Pending.EXP = 1000000
		r.Recipients[a.ID] = p
	})
	if _, err := f.command(a, runID, "seal", ""); err != nil {
		t.Fatal(err)
	}
	r := f.room(t)
	if n := r.Log[len(r.Log)-1].Narration; len(n) < 2 || n[0].Kind != corebattle.NarrateResealed || n[0].Actor.Name != r.Admission.Name || n[1].Kind != corebattle.NarrateLevelUp {
		t.Fatalf("seal notices = %+v", n)
	}
	if c := f.character(t, a.ID); c.Level != 11 || c.HeroCount != a.HeroCount+1 {
		t.Fatalf("level=%d hero=%d, want 11 and %d", c.Level, c.HeroCount, a.HeroCount+1)
	}
}

func TestSealingRoomStaleAndUnauthorizedCommands(t *testing.T) {
	f := newSealFixture(t, random.Default())
	ctx := context.Background()
	runID := f.open(t)
	a, other := f.hero(t), f.hero(t)
	f.join(t, a, runID)
	version := f.room(t).Version
	f.clock.Add(13 * time.Second)
	if _, err := f.svc.Command(ctx, runhost.Command{PlayerID: a.PlayerID, ActorID: a.ID, RunID: runID, ID: id.New(), Version: version - 1, Action: "seal"}); !errors.Is(err, runhost.ErrConflict) {
		t.Fatalf("stale command = %v", err)
	}
	if _, err := f.svc.Command(ctx, runhost.Command{PlayerID: other.PlayerID, ActorID: a.ID, RunID: runID, ID: id.New(), Version: version, Action: "seal"}); !errors.Is(err, runhost.ErrForbidden) {
		t.Fatalf("another player's actor = %v", err)
	}
	if _, err := f.svc.Join(ctx, other.PlayerID, a.ID, runID, id.New()); !errors.Is(err, runhost.ErrForbidden) {
		t.Fatalf("join as another player's character = %v", err)
	}
	if f.room(t).Version != version {
		t.Fatal("rejected commands changed the room")
	}
}

func TestSealingRoomLostAcknowledgementSealsOnce(t *testing.T) {
	f := newSealFixture(t, random.Default())
	ctx := context.Background()
	runID := f.open(t)
	a := f.hero(t)
	f.join(t, a, runID)
	f.defeat(t, a, runID, f.room(t).Leader)
	f.clock.Add(13 * time.Second)
	cmd := runhost.Command{PlayerID: a.PlayerID, ActorID: a.ID, RunID: runID, ID: id.New(), Version: f.room(t).Version, Action: "seal"}
	f.lose.Store(true)
	first, err := f.svc.Command(ctx, cmd)
	if err != nil {
		t.Fatalf("recovered seal = %v", err)
	}
	replay, err := f.svc.Command(ctx, cmd)
	if err != nil || replay.Version != first.Version {
		t.Fatalf("replay = %+v, %v", replay, err)
	}
	// Neither the unconfirmed commit nor the replay celebrates.
	if got := f.character(t, a.ID).HeroCount; got != a.HeroCount+1 || f.banquet.Load() != 0 {
		t.Fatalf("hero count = %d, banquet = %d", got, f.banquet.Load())
	}
}

func TestSealingRoomConcurrentSealStress(t *testing.T) {
	f := newSealFixture(t, random.Default())
	runID := f.open(t)
	heroes := make([]corecharacter.Character, 4)
	for i := range heroes {
		heroes[i] = f.hero(t)
		f.join(t, heroes[i], runID)
	}
	f.defeat(t, heroes[0], runID, f.room(t).Leader)
	f.clock.Add(13 * time.Second)
	version := f.room(t).Version
	var sealed atomic.Int32
	result := testutil.RunConcurrentStressTest(t, testutil.ConcurrencyStressConfig{Workers: len(heroes), OpsPerWorker: 3}, func(worker, _ int) error {
		c := heroes[worker]
		_, err := f.svc.Command(context.Background(), runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: id.New(), Version: version, Action: "seal"})
		switch {
		case err == nil:
			sealed.Add(1)
		case errors.Is(err, runhost.ErrConflict):
		default:
			return err
		}
		return nil
	})
	if result.Failures != 0 || sealed.Load() != 1 {
		t.Fatalf("failures=%d sealed=%d", result.Failures, sealed.Load())
	}
	for _, c := range heroes {
		if got := f.character(t, c.ID).HeroCount; got != c.HeroCount+1 {
			t.Fatalf("hero count of %s = %d, want %d", c.ID, got, c.HeroCount+1)
		}
	}
	if r := f.room(t); r.Round != 2 || len(r.Boxes) != len(heroes) {
		t.Fatalf("round=%d boxes=%d", r.Round, len(r.Boxes))
	}
}

// Every shipped boss must answer a command: an unsupported job entry in its
// NPC table would reject every command in its room.
func TestSealingCatalogBossesRespond(t *testing.T) {
	stages, err := boss.DefaultBossCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, stage := range stages {
		for _, b := range stage.Bosses {
			t.Run(stage.ID+"/"+b.Name, func(t *testing.T) {
				b.HP, b.Defense = 9000000, 9000000
				solo := stage
				solo.LeaderName, solo.Bosses, solo.NeedJoin = b.Name, []boss.BossMonster{b}, ""
				f := newStageFixture(t, random.Default(), solo)
				runID := f.open(t)
				a := f.hero(t)
				f.join(t, a, runID)
				if _, err := f.command(a, runID, "defend", ""); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestSealingRoomDoublesFieldDuration(t *testing.T) {
	f := newSealFixture(t, random.Default(), boss.BossMonster{Name: "王", HP: 900000, Defense: 900000, Attack: 1, Agility: 1})
	ctx := context.Background()
	runID := f.open(t)
	a := f.hero(t)
	a.JobID, a.SP = "job-84", 140
	if err := f.chars.Update(ctx, a); err != nil {
		t.Fatal(err)
	}
	f.join(t, a, runID)
	if r := f.room(t); !r.Battle.Fields.DoubleTurns || r.Battle.Fields.ExerciseWithoutResponse {
		t.Fatalf("sealing field flags = %+v", r.Battle.Fields)
	}
	if _, err := f.command(a, runID, "job-84-entry-4", ""); err != nil {
		t.Fatal(err)
	}
	r := f.room(t)
	if r.Battle.Fields.Temporary != "burn" || r.Battle.Fields.Turns != 9 || !r.Battle.Fields.DoubleTurns {
		t.Fatalf("sealing burn field = %+v, want burn with 9 turns and DoubleTurns=true", r.Battle.Fields)
	}
}

func TestSealingRoomJoinLostAcknowledgement(t *testing.T) {
	t.Run("healthy", func(t *testing.T) {
		f := newSealFixture(t, random.Default())
		ctx := context.Background()
		runID := f.open(t)
		a := f.hero(t)
		key := id.New()

		first, err := f.svc.Join(ctx, a.PlayerID, a.ID, runID, key)
		if err != nil || first.JoinedRoomName != f.stage.Name {
			t.Fatalf("healthy join = %+v, %v; want room name %q", first, err, f.stage.Name)
		}
		replay, err := f.svc.Join(ctx, a.PlayerID, a.ID, runID, key)
		if err != nil || replay.Version != first.Version || replay.JoinedRoomName != "" {
			t.Fatalf("replay join = %+v, %v; want empty room name and version %d", replay, err, first.Version)
		}
		if got := f.character(t, a.ID).Tired; got != a.Tired+20 {
			t.Fatalf("join tired = %d, want %d once", got, a.Tired+20)
		}
		if r := f.room(t); len(r.Roster) != 1 || r.Roster[0] != a.ID {
			t.Fatalf("roster = %v, want [%s]", r.Roster, a.ID)
		}
	})

	t.Run("lost_acknowledgement", func(t *testing.T) {
		f := newSealFixture(t, random.Default())
		ctx := context.Background()
		runID := f.open(t)
		a := f.hero(t)
		key := id.New()

		f.lose.Store(true)
		first, err := f.svc.Join(ctx, a.PlayerID, a.ID, runID, key)
		if err != nil || first.JoinedRoomName != f.stage.Name {
			t.Fatalf("recovered join = %+v, %v; want room name %q", first, err, f.stage.Name)
		}
		replay, err := f.svc.Join(ctx, a.PlayerID, a.ID, runID, key)
		if err != nil || replay.Version != first.Version || replay.JoinedRoomName != "" {
			t.Fatalf("replay join = %+v, %v; want empty room name and version %d", replay, err, first.Version)
		}
		if got := f.character(t, a.ID).Tired; got != a.Tired+20 {
			t.Fatalf("join tired = %d, want %d once", got, a.Tired+20)
		}
		if r := f.room(t); len(r.Roster) != 1 || r.Roster[0] != a.ID {
			t.Fatalf("roster = %v, want [%s]", r.Roster, a.ID)
		}
	})

	t.Run("rolled_back_then_competing_commit", func(t *testing.T) {
		f := newSealFixture(t, random.Default())
		ctx := context.Background()
		runID := f.open(t)
		a := f.hero(t)
		key := id.New()

		var winner runhost.Receipt
		compete := func() error {
			var err error
			winner, err = f.svc.Join(ctx, a.PlayerID, a.ID, runID, key)
			return err
		}
		f.rollback.Store(&compete)

		loser, err := f.svc.Join(ctx, a.PlayerID, a.ID, runID, key)
		if err != nil || loser.Version != winner.Version {
			t.Fatalf("rolled-back caller = %+v, %v; want committed version %d", loser, err, winner.Version)
		}
		if winner.JoinedRoomName != f.stage.Name {
			t.Fatalf("competing committer room name = %q, want %q", winner.JoinedRoomName, f.stage.Name)
		}
		if loser.JoinedRoomName != "" {
			t.Fatalf("rolled-back caller room name = %q, want empty", loser.JoinedRoomName)
		}
		replay, err := f.svc.Join(ctx, a.PlayerID, a.ID, runID, key)
		if err != nil || replay.Version != winner.Version || replay.JoinedRoomName != "" {
			t.Fatalf("replay join = %+v, %v; want empty room name and version %d", replay, err, winner.Version)
		}
		if got := f.character(t, a.ID).Tired; got != a.Tired+20 {
			t.Fatalf("join tired = %d, want %d once", got, a.Tired+20)
		}
		if r := f.room(t); len(r.Roster) != 1 || r.Roster[0] != a.ID {
			t.Fatalf("roster = %v, want [%s]", r.Roster, a.ID)
		}
	})
}

// TestSealingRoomTreasureRetry covers job78's トレハンのいじ on a sealing chest
// at the rand(5) < 3 boundary (_skill.cgi:6201–6234): success replaces the
// chests through add_treasure from the stage's @treasures plus the weekday orb.
func TestSealingRoomTreasureRetry(t *testing.T) {
	for _, tc := range []struct {
		draw    float64
		success bool
	}{{0.5, true}, {0.6, false}} {
		t.Run(map[bool]string{true: "success", false: "failure"}[tc.success], func(t *testing.T) {
			// Each draw is the same fraction: 0.5 picks the tool table (rng(4)=2)
			// and its third of four entries, a stage tool rather than the orb.
			pools := stagedata.Treasure{Weapons: []string{"weapon-007"}, Armors: []string{"armor-008"}, Items: []string{"item-001", "item-002", "item-003"}}
			f := newStageFixture(t, fixedRNG{v: tc.draw}, boss.BossStage{Name: "@試練@", LeaderName: "王", Speed: 12, MaxMembers: 6, Treasures: pools,
				Bosses: []boss.BossMonster{{Name: "王", HP: 1, Attack: 1, Agility: 1, Species: "monster-190"}}})
			runID := f.open(t)
			a, b := f.hero(t), f.hero(t)
			f.join(t, a, runID)
			f.join(t, b, runID)
			f.defeat(t, a, runID, f.room(t).Leader)
			if _, err := f.command(a, runID, "seal", ""); err != nil {
				t.Fatal(err)
			}
			marker := runhost.TreasureBox{ID: "owned-box", Name: "古い宝箱A", ItemID: "item-099"}
			f.editRun(t, runID, func(r *boss.Run) {
				r.Boxes = []runhost.TreasureBox{marker}
				r.Actor(a.ID).Jobs = corebattle.BattleJobs{JobID: "job-78", SP: 250}
				r.Actor(b.ID).Jobs = corebattle.BattleJobs{JobID: "job-78", SP: 450}
			})
			if _, err := f.command(a, runID, "job-78-entry-6", marker.ID); err != nil {
				t.Fatal(err)
			}
			r := f.room(t)
			allySP := 450
			if tc.success {
				allySP = 100
			}
			if r.Actor(a.ID).Jobs.SP != 100 || r.Actor(b.ID).Jobs.SP != allySP {
				t.Fatalf("SP = %d/%d, want 100/%d", r.Actor(a.ID).Jobs.SP, r.Actor(b.ID).Jobs.SP, allySP)
			}
			if !tc.success {
				if len(r.Boxes) != 1 || r.Boxes[0] != marker {
					t.Fatalf("failed retry changed chests: %+v", r.Boxes)
				}
				return
			}
			// Two living heroes: $#partys+1 chests, each the stage's third tool.
			if len(r.Boxes) != 2 || r.Boxes[0].ItemID != "item-003" || r.Boxes[1].ItemID != "item-003" || r.Boxes[0].ID == marker.ID {
				t.Fatalf("regenerated chests = %+v", r.Boxes)
			}
			saved := r.Boxes
			receipt, err := f.command(b, runID, "chest", saved[1].ID)
			if err != nil || receipt.Box == nil || receipt.Box.ItemID != saved[1].ItemID {
				t.Fatalf("reloaded chest = %+v, %v", receipt.Box, err)
			}
		})
	}
}

// TestSealingRoomBypassJumpFindsNoPassage: outside vs_monster job78's
// バイパスジャンプ pays its 10 MP and moves nothing (_skill.cgi:6116–6133).
func TestSealingRoomBypassJumpFindsNoPassage(t *testing.T) {
	f := newSealFixture(t, fixedRNG{v: 0}, boss.BossMonster{Name: "王", HP: 900000, Defense: 900000, Attack: 1, Agility: 1})
	runID := f.open(t)
	a := f.hero(t)
	f.join(t, a, runID)
	f.editRun(t, runID, func(r *boss.Run) {
		r.Actor(a.ID).Jobs = corebattle.BattleJobs{JobID: "job-78", SP: 250}
		r.Actor(a.ID).MP = 80
	})
	before := f.room(t)
	if _, err := f.command(a, runID, "job-78-entry-2", ""); err != nil {
		t.Fatal(err)
	}
	r := f.room(t)
	if r.Round != before.Round || r.Actor(a.ID).MP != 70 || r.Actor(r.Leader).HP != before.Actor(before.Leader).HP {
		t.Fatalf("round=%d mp=%d leader=%d", r.Round, r.Actor(a.ID).MP, r.Actor(r.Leader).HP)
	}
}
