package challenge_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/challenge"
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

type runClock struct{ nanos atomic.Int64 }

func (c *runClock) Now() time.Time      { return time.Unix(0, c.nanos.Load()).UTC() }
func (c *runClock) add(d time.Duration) { c.nanos.Add(int64(d)) }

type zeroRNG struct{}

func (zeroRNG) Intn(int) int     { return 0 }
func (zeroRNG) Float64() float64 { return 0 }

type summonRNG struct{ zeroRNG }

func (summonRNG) Float64() float64 { return .4 }

type runPenalty struct{}

func (runPenalty) ExtendLockUntil(context.Context, string, string, time.Time) error { return nil }

// runLobby hands a fixed roster to party admission.
type runLobby struct {
	ids  []string
	tier string
	rows runhost.ActorBuilder
}

func (l runLobby) WithRoster(ctx context.Context, actor, partyID string, fn func(context.Context, runhost.Admission) error) error {
	actors := make([]corebattle.LifetimeActor, len(l.ids))
	for i, id := range l.ids {
		var err error
		if actors[i], err = l.rows.BuildLifetimeActor(ctx, id, ""); err != nil {
			return err
		}
	}
	return fn(ctx, runhost.Admission{Generation: "party:" + partyID, PartyID: partyID, ActorID: actor, CharacterIDs: l.ids, StageID: l.tier, Speed: 3, Name: "trial", Actors: actors})
}
func (runLobby) CleanupLobby(context.Context, runhost.Admission) error { return nil }
func (runLobby) CheckSoloAdmission(context.Context, string) error      { return nil }

type noopMonsterTamer struct{}

func (noopMonsterTamer) TameMonster(context.Context, string, string, string) error { return nil }

type runFixture struct {
	db     *sql.DB
	chars  *database.CharacterRepository
	repo   *database.ChallengeRepository
	store  runhost.Store[challenge.Run]
	clock  *runClock
	tier   string
	cfg    challenge.RunConfig
	svc    *challenge.RunService
	actors []corecharacter.Character
	exits  atomic.Int64
}

// weakTier spawns one undodgeable HP-1 enemy per wave under the
// zero RNG and never reaches its treasure threshold. A negative stage number passes the creator's job-change gate and
// keeps this test's record apart from the shared database's.
func weakTier(tier string) map[string]challenge.ChallengeTier {
	weak := challenge.ChallengeTier{ID: tier, Name: "試練の塔", MaxParticipants: 4, TreasureRound: 1 << 20, Monsters: []challenge.ChallengeMonster{{
		Name: "Test", HP: 2, ExperienceReward: 20, GoldReward: 5,
		Combat: corebattle.LifetimeActor{Participant: corebattle.Participant{Status: corebattle.StatusKinju}, Jobs: corebattle.BattleJobs{JobID: "starter", OldJobID: "starter"}},
	}}}
	gated := weak
	gated.ID = "1"
	return map[string]challenge.ChallengeTier{tier: weak, "1": gated}
}

func newRunFixture(t *testing.T, count int) *runFixture {
	t.Helper()
	f := newRunFixtureAtStage(t, database.OpenTestDB(t), count, fmt.Sprintf("-%d", time.Now().UnixNano()))
	database.RegisterCharacterCleanup(t, f.db, f.actors...)
	return f
}

func newRunFixtureAtStage(t *testing.T, db *sql.DB, count int, stage string) *runFixture {
	t.Helper()
	ctx := context.Background()
	f := &runFixture{db: db, clock: &runClock{}, tier: stage}
	f.clock.nanos.Store(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC).UnixNano())
	var err error
	if f.chars, err = database.NewCharacterRepository(f.db); err != nil {
		t.Fatal(err)
	}
	if f.repo, err = database.NewChallengeRepository(f.db); err != nil {
		t.Fatal(err)
	}
	store, err := database.NewRunRepository[challenge.Run](f.db)
	if err != nil {
		t.Fatal(err)
	}
	f.store = store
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
		instance := id.New()
		if _, err := f.db.ExecContext(ctx, `INSERT INTO inventory_items (id,character_id,definition_id,quantity,enhancement_level) VALUES (?,?,'item-105',1,0)`, instance, c.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.db.ExecContext(ctx, `INSERT INTO equipment_slots (character_id,slot,instance_id) VALUES (?,'accessory',?)`, c.ID, instance); err != nil {
			t.Fatal(err)
		}
		f.actors, ids = append(f.actors, c), append(ids, c.ID)
	}
	f.cfg = challenge.RunConfig{
		Common: runhosttest.WithStubs(runhost.Common{
			Characters: f.chars, Inventories: invs, Builder: adapter, Settler: adapter,
			Jobs: jobs, Penalty: runPenalty{}, Clock: f.clock, RNG: zeroRNG{},
			JobAssetRunner: runner, JobAssetDepots: depots, JobAssetEquipment: equips,
			ExitEffects: func(context.Context, string) (*runhost.DeliveryOutcome, error) { f.exits.Add(1); return nil, nil },
		}),
		Store: f.store, HallOfFame: f.repo, Admission: runLobby{rows: adapter, ids: ids, tier: f.tier}, Tiers: weakTier(f.tier),
	}
	f.restart(t)
	t.Cleanup(func() {
		if _, err := f.db.ExecContext(context.Background(), `DELETE FROM challenge_hall_of_fame WHERE tier_id = ?`, f.tier); err != nil {
			t.Errorf("cleanup DELETE challenge_hall_of_fame %s: %v", f.tier, err)
		}
	})
	return f
}

// restart rebuilds the service; continuation comes only from saved state.
func (f *runFixture) restart(t *testing.T) {
	t.Helper()
	var err error
	if f.svc, err = challenge.NewRunService(f.cfg); err != nil {
		t.Fatal(err)
	}
}

// stage saves a direct edit of the run, as a crash-free prior command would.
func (f *runFixture) stage(t *testing.T, runID string, edit func(*challenge.Run)) {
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

func (f *runFixture) run(t *testing.T, runID string) *challenge.Run {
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

func TestRunChallengeHarpsUseAdventureStage(t *testing.T) {
	for _, tc := range []struct {
		name, stage, family, suffix string
		empty                       bool
		record                      int
		stats                       [6]int
	}{
		{name: "weighted with occupied suffix", stage: "0", family: "ordinary-00-monster-38", suffix: "O", stats: [6]int{6, 0, 10, 0, 8, 0}},
		{name: "uniform in empty encounter", stage: "3", family: "ordinary-03-monster-82", suffix: "P", empty: true, stats: [6]int{38, 40, 19, 76, 19, 0}},
		{name: "record suppresses summon", stage: "0", record: 4, empty: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := database.CreateTestDatabase(t,
				"players", "characters", "inventory_items", "equipment_slots", "character_custom_skills", "character_depots", "depot_items",
				"character_jobs", "character_job_masteries",
				"runs", "run_enrollments", "run_recipients", "run_receipts", "challenge_hall_of_fame")
			f := newRunFixtureAtStage(t, db, 1, tc.stage)
			ctx := context.Background()
			c := f.actors[0]
			if _, err := f.db.ExecContext(ctx, `UPDATE characters SET job_level = 5 WHERE id = ?`, c.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := f.db.ExecContext(ctx, `DELETE FROM equipment_slots WHERE character_id = ? AND slot = 'accessory'`, c.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := f.db.ExecContext(ctx, `UPDATE inventory_items SET definition_id = 'item-078' WHERE character_id = ? AND definition_id = 'item-105'`, c.ID); err != nil {
				t.Fatal(err)
			}
			raiseRecord := func() {
				t.Helper()
				if raised, err := f.repo.RaiseHallOfFame(ctx, challenge.HallOfFameEntry{TierID: tc.stage, HighestRound: 4, PartyName: "rival", ClearedAt: f.clock.Now()}); err != nil || !raised {
					t.Fatalf("set world record: raised=%t err=%v", raised, err)
				}
			}
			if tc.record != 0 {
				raiseRecord()
			}
			entry, err := f.svc.Enroll(ctx, c.PlayerID, "enter", runhost.Admission{ActorID: c.ID, Name: "trial", StageID: f.tier, Speed: 3})
			if err != nil {
				t.Fatal(err)
			}
			if tc.record == 0 {
				raiseRecord()
			}
			runID := entry.Command.RunID
			f.send(t, runID, 0, "advance", "")
			f.clock.add(3 * time.Second)
			f.stage(t, runID, func(r *challenge.Run) {
				if tc.empty {
					r.DiscardEncounter()
				} else {
					foe := r.Enemies[0]
					r.Actor(foe).RosterIdentity = tc.family + "-P"
					r.LastActions[foe] = f.clock.Now()
				}
			})
			f.cfg.RNG = summonRNG{}
			f.restart(t)
			before := f.run(t, runID)
			obs, err := f.svc.ObserveRun(ctx, c.PlayerID, c.ID)
			if err != nil || obs == nil || !slices.ContainsFunc(obs.Choices, func(choice runhost.OperationChoice) bool {
				return choice.Action == "tool" && choice.Submittable
			}) {
				t.Fatalf("harp not offered: %+v, err=%v", obs, err)
			}
			if !reflect.DeepEqual(before, f.run(t, runID)) {
				t.Fatal("harp discovery changed the run")
			}
			cmd := runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: "harp", Version: before.Version, Action: "tool"}
			receipt, err := f.svc.Command(ctx, cmd)
			if err != nil {
				t.Fatal(err)
			}
			if replay, err := f.svc.Command(ctx, cmd); err != nil || !reflect.DeepEqual(replay, receipt) {
				t.Fatalf("harp retry: %+v, err=%v", replay, err)
			}
			got := f.run(t, runID)
			if got.Round != before.Round || got.Record != tc.record || got.Version != before.Version+1 {
				t.Fatalf("harp changed round or record: round=%d record=%d version=%d", got.Round, got.Record, got.Version)
			}
			var remaining int
			if err := f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM inventory_items WHERE character_id = ? AND definition_id = 'item-078'`, c.ID).Scan(&remaining); err != nil || remaining != 0 {
				t.Fatalf("harp after use: count=%d err=%v", remaining, err)
			}
			if tc.record != 0 {
				if len(got.Enemies) != len(before.Enemies) {
					t.Fatalf("summoned under nonzero record: %v", got.Enemies)
				}
				return
			}
			var summoned *corebattle.LifetimeActor
			for _, id := range got.Enemies {
				if !slices.Contains(before.Enemies, id) {
					summoned = got.Actor(id)
				}
			}
			if len(got.Enemies) != len(before.Enemies)+1 || summoned == nil || summoned.TeamID != "enemies" || summoned.RosterIdentity != tc.family+"-"+tc.suffix {
				t.Fatalf("wrong summoned enemy: %+v; enemies=%v", summoned, got.Enemies)
			}
			if stats := [6]int{summoned.MaxHP, summoned.MaxMP, summoned.Attack, summoned.Defense, summoned.Agility, summoned.CMP}; stats != tc.stats {
				t.Fatalf("summoned stats = %v, want %v", stats, tc.stats)
			}
		})
	}
}

func TestRunWavesWithExplicitCommands(t *testing.T) {
	f := newRunFixture(t, 1)
	ctx := context.Background()
	c := f.actors[0]
	entry, err := f.svc.Enroll(ctx, c.PlayerID, "start", runhost.Admission{ActorID: c.ID, StageID: f.tier, Speed: 3, Name: "trial"})
	if err != nil {
		t.Fatal(err)
	}
	if a := entry.SoloAnnouncement; a == nil || a.StageName != "試練の塔" {
		t.Fatalf("solo announcement = %+v", a)
	}
	runID := entry.Command.RunID
	if r := f.run(t, runID); r.Round != 0 || len(r.Enemies) != 0 {
		t.Fatal("start resolved combat", r.Round, r.Enemies)
	}
	if _, err := f.svc.GetActorRun(ctx, c.PlayerID, c.ID); err != nil {
		t.Fatal(err)
	}

	f.send(t, runID, 0, "advance", "")
	r := f.run(t, runID)
	if r.Round != 1 || len(r.Enemies) != 1 || r.Actor(r.Enemies[0]).HP != 1 || r.Actor(c.ID).HP != f.character(t, 0).Stats.HP {
		t.Fatal("advance resolved combat or skipped the spawn", r.Round, r.Enemies)
	}
	enemy := r.Enemies[0]
	if _, err := f.command(t, runID, 0, "attack", enemy); !errors.Is(err, runhost.ErrCooldown) {
		t.Fatal("interval not enforced", err)
	}
	before := *f.run(t, runID)
	f.clock.add(3 * time.Second)
	if _, err := f.command(t, runID, 0, "advance", ""); !errors.Is(err, challenge.ErrEnemiesRemain) {
		t.Fatal(err)
	}
	if after := f.run(t, runID); !reflect.DeepEqual(before, *after) {
		t.Fatal("rejected advance changed the run")
	}

	// A kill pays the shared defeat reward, not a wave total.
	attack := f.send(t, runID, 0, "attack", enemy)
	if paid := f.character(t, 0); paid.Money != c.Money+5 {
		t.Fatal("kill reward", paid.Money)
	}
	f.restart(t)
	replay, err := f.svc.Command(ctx, attack)
	if err != nil || f.character(t, 0).Money != c.Money+5 {
		t.Fatal("receipt replay paid again", replay, err)
	}
	foreign := runhost.Command{PlayerID: "someone-else", ActorID: c.ID, RunID: runID, ID: id.New(), Version: f.run(t, runID).Version, Action: "advance"}
	if _, err := f.svc.Command(ctx, foreign); !errors.Is(err, runhost.ErrForbidden) {
		t.Fatal("foreign command", err)
	}

	// HP carries into the next wave with no recovery.
	f.stage(t, runID, func(r *challenge.Run) { r.Actor(c.ID).HP = 5 })
	f.send(t, runID, 0, "advance", "")
	hof, err := f.repo.GetHallOfFame(ctx, f.tier)
	if err != nil || hof == nil || hof.HighestRound != 1 || hof.PartyName != "trial" || len(hof.Members) != 1 {
		t.Fatal("record not raised once the first wave was cleared", hof, err)
	}
	if r := f.run(t, runID); r.Round != 2 || r.Record != 1 || r.Actor(c.ID).HP != 5 {
		t.Fatal(r.Round, r.Record, r.Actor(c.ID).HP)
	} else if n := r.Log[len(r.Log)-1].Narration; len(n) != 2 || n[0].Kind != corebattle.NarrateRecordRaised || n[0].Amount != 1 || n[1].Kind != corebattle.NarrateChallengeStarted || n[1].Amount != 2 || n[1].Actor.Name != "trial" {
		t.Fatalf("advance notices = %+v", n)
	}

	stayed := f.character(t, 0)
	exit := f.send(t, runID, 0, "exit", "")
	left := f.character(t, 0)
	if left.Tired != stayed.Tired+2*3+1 || left.Experience != stayed.Experience+2*20 || left.Stats.HP != 5 || f.exits.Load() != 1 {
		t.Fatal("exit effects", left.Tired, left.Experience, f.exits.Load())
	}
	if _, err := f.svc.Command(ctx, exit); err != nil || f.character(t, 0).Tired != left.Tired || f.exits.Load() != 1 {
		t.Fatal("exit replay settled twice", err)
	}
}

func TestRunFirstAdvanceIsLeaderOnlyAcrossHandoff(t *testing.T) {
	f := newRunFixture(t, 2)
	runID := f.enterParty(t)
	f.clock.add(3 * time.Second)
	if _, err := f.command(t, runID, 1, "advance", ""); !errors.Is(err, challenge.ErrLeaderOnly) {
		t.Fatal(err)
	}
	f.send(t, runID, 0, "exit", "")
	f.send(t, runID, 1, "advance", "")
	if r := f.run(t, runID); r.Round != 1 || r.LeaderID != f.actors[1].ID {
		t.Fatal(r.Round, r.LeaderID)
	}
}

// An all-fallen room stays open; each member leaves with the exit effects (#2656).
func TestRunAllFallenRoomStaysOpenForEachExit(t *testing.T) {
	f := newRunFixture(t, 2)
	ctx := context.Background()
	runID := f.enterParty(t)
	f.send(t, runID, 0, "advance", "")
	f.wipe(t, runID)
	f.clock.add(3 * time.Second)
	if _, err := f.command(t, runID, 0, "advance", ""); !errors.Is(err, challenge.ErrActorFallen) {
		t.Fatal(err)
	}
	for i := range f.actors {
		fallen := f.character(t, i)
		exit := f.send(t, runID, i, "exit", "")
		if _, err := f.svc.Command(ctx, exit); err != nil {
			t.Fatal(err)
		}
		c := f.character(t, i)
		if c.Tired != fallen.Tired+1*3+1 || c.Experience != fallen.Experience+1*20 {
			t.Fatal("fallen exit effects", i, c.Tired, c.Experience)
		}
	}
	if f.exits.Load() != 2 {
		t.Fatal("exit effects ran", f.exits.Load())
	}
}

func (f *runFixture) wipe(t *testing.T, runID string) {
	t.Helper()
	f.stage(t, runID, func(r *challenge.Run) {
		for _, c := range f.actors {
			r.Actor(c.ID).HP = 0
		}
	})
}

// Idle cleanup of an all-fallen room follows the shared room lifecycle (#2656).
func TestRunAllFallenRoomIdleCleanup(t *testing.T) {
	f := newRunFixture(t, 2)
	runID := f.enterParty(t)
	f.send(t, runID, 0, "advance", "")
	f.wipe(t, runID)
	f.clock.add(1801 * time.Second)
	f.send(t, runID, 1, "cleanup", "")
	if r, err := f.store.FindRun(context.Background(), runID); err != nil || r != nil || f.exits.Load() != 0 {
		t.Fatal("cleanup left the room or ran exit effects", r, err, f.exits.Load())
	}
	for _, c := range f.actors {
		p, err := f.svc.GetActorPenalty(context.Background(), c.PlayerID, c.ID)
		if err != nil || p == nil || p.Recipient.Disposition != "timeout" || p.Recipient.PenaltyUntil.IsZero() {
			t.Fatal(c.ID, p, err)
		}
	}
}

// Competing advances on one version apply once and spawn one wave.
func TestRunPairedAdvanceAppliesOnce(t *testing.T) {
	f := newRunFixture(t, 2)
	runID := f.enterParty(t)
	f.send(t, runID, 0, "advance", "")
	enemy := f.run(t, runID).Enemies[0]
	f.send(t, runID, 0, "attack", enemy)
	r := f.run(t, runID)
	if credit, stock := r.Recipients[f.actors[0].ID].Applied.EXP, r.Recipients[f.actors[1].ID].Pending.EXP; credit != 20 || stock != 20 {
		t.Fatal("defeat EXP and ally stock", credit, stock)
	}
	f.clock.add(3 * time.Second)
	version := r.Version
	stats := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(worker, op int) error {
		c := f.actors[(worker+op)%2]
		_, err := f.svc.Command(context.Background(), runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: "advance-" + c.ID, Version: version, Action: "advance"})
		if errors.Is(err, runhost.ErrConflict) {
			return nil
		}
		return err
	})
	if stats.Failures != 0 {
		t.Fatal(stats)
	}
	r = f.run(t, runID)
	if r.Round != 2 || len(r.Enemies) != 1 || r.Version != version+1 {
		t.Fatal("advance applied more than once", r.Round, r.Enemies, r.Version)
	}
	// The other member's share waits in its ledger until its own command.
	total := 0
	for i, c := range f.actors {
		total += f.character(t, i).Money + r.Recipients[c.ID].Pending.Gold
	}
	if total != 2*100+2*5 {
		t.Fatal("assets not conserved", total)
	}
}

// A solo room's creator meets the stage's job-change and level gates
// (quest.cgi:539–540,712). A Challenge lobby gated its members already, and
// the first すすむ re-checks no one (vs_challenge.cgi:36–55).
func TestRunAdmissionGates(t *testing.T) {
	f := newRunFixture(t, 2)
	ctx := context.Background()
	set := func(i, level, exp int) {
		t.Helper()
		if _, err := f.db.ExecContext(ctx, `UPDATE characters SET level = ?, experience = ? WHERE id = ?`, level, exp, f.actors[i].ID); err != nil {
			t.Fatal(err)
		}
	}
	a, b := f.actors[0], f.actors[1]
	if _, err := f.svc.Enroll(ctx, a.PlayerID, "bad-name", runhost.Admission{ActorID: a.ID, Name: "a b", StageID: f.tier, Speed: 3}); !errors.Is(err, challenge.ErrInvalidName) {
		t.Fatal(err)
	}
	if _, err := f.svc.Enroll(ctx, a.PlayerID, "stage-1", runhost.Admission{ActorID: a.ID, Name: "trial", StageID: "1", Speed: 3}); !errors.Is(err, challenge.ErrJobLevelTooLow) {
		t.Fatal(err)
	}
	set(1, 100, 0)
	if _, err := f.svc.Enroll(ctx, b.PlayerID, "creator", runhost.Admission{ActorID: b.ID, Name: "trial", StageID: f.tier, Speed: 3}); !errors.Is(err, challenge.ErrLevelTooHigh) {
		t.Fatal(err)
	}
	set(1, 1, 10)
	if _, err := f.svc.EnterParty(ctx, a.PlayerID, a.ID, id.New()); err != nil {
		t.Fatal("a lobby member was re-checked at the start", err)
	}
}

func TestRaiseHallOfFameKeepsTheHigherRound(t *testing.T) {
	dsn := os.Getenv("PARTY2_DB_DSN")
	if dsn == "" {
		t.Skip("PARTY2_DB_DSN is not configured")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	for _, foundRows := range []bool{false, true} {
		t.Run(fmt.Sprintf("clientFoundRows=%t", foundRows), func(t *testing.T) {
			cfg.ClientFoundRows = foundRows
			t.Setenv("PARTY2_DB_DSN", cfg.FormatDSN())
			t.Run("sequence", testHallOfFameRaises)
			t.Run("competing-raises", testHallOfFameContention)
		})
	}
}

func testHallOfFameRaises(t *testing.T) {
	f := newRunFixture(t, 0)
	ctx := context.Background()
	rollback := errors.New("rollback run")
	err := database.RunInTx(ctx, f.db, func(ctx context.Context) error {
		wrote, err := f.repo.RaiseHallOfFame(ctx, challenge.HallOfFameEntry{TierID: f.tier, HighestRound: 5, PartyName: "rolled back", ClearedAt: f.clock.Now()})
		if err != nil || !wrote {
			return fmt.Errorf("raise before rollback: wrote=%t err=%v", wrote, err)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	if hof, err := f.repo.GetHallOfFame(ctx, f.tier); err != nil || hof != nil {
		t.Fatalf("record after rollback: %+v, %v", hof, err)
	}
	wantName := ""
	for _, step := range []struct {
		round  int
		name   string
		raised bool
		want   int
	}{{0, "first", true, 0}, {3, "higher", true, 3}, {2, "lower", false, 3}, {3, "equal", false, 3}} {
		raised, err := f.repo.RaiseHallOfFame(ctx, challenge.HallOfFameEntry{TierID: f.tier, HighestRound: step.round, PartyName: step.name, ClearedAt: f.clock.Now()})
		if err != nil || raised != step.raised {
			t.Fatal(step.name, raised, err)
		}
		if step.raised {
			wantName = step.name
		}
		hof, err := f.repo.GetHallOfFame(ctx, f.tier)
		if err != nil || hof == nil || hof.HighestRound != step.want || hof.PartyName != wantName {
			t.Fatal(step.name, hof, err)
		}
	}
}

func testHallOfFameContention(t *testing.T) {
	f := newRunFixture(t, 0)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	winners := [3]atomic.Pointer[challenge.HallOfFameEntry]{}
	res := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(worker, op int) error {
		round := 1 + (worker+op)%len(winners)
		entry := challenge.HallOfFameEntry{
			TierID: f.tier, HighestRound: round, PartyName: fmt.Sprintf("party-%d-%d", worker, op),
			PartyColor: fmt.Sprintf("#%06x", worker), ClearedAt: f.clock.Now().Add(time.Duration(op) * time.Second),
			Members: []challenge.HallOfFameMember{{CharacterName: fmt.Sprintf("member-%d", worker)}},
		}
		raised, err := f.repo.RaiseHallOfFame(ctx, entry)
		if err != nil {
			return err
		}
		if raised && !winners[round-1].CompareAndSwap(nil, &entry) {
			return fmt.Errorf("more than one successful raise to round %d", round)
		}
		return nil
	})
	if res.Failures != 0 {
		t.Fatalf("competing raises: %+v", res)
	}
	got, err := f.repo.GetHallOfFame(ctx, f.tier)
	want := winners[len(winners)-1].Load()
	if err != nil || want == nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("highest record = %+v, want %+v; err=%v", got, want, err)
	}
}

func TestRunReturnWingConsumedOutsideAdventure(t *testing.T) {
	f := newRunFixture(t, 1)
	ctx := context.Background()
	actor := f.actors[0]
	if _, err := f.db.ExecContext(ctx, `UPDATE inventory_items SET definition_id = 'item-083' WHERE character_id = ? AND definition_id = 'item-105'`, actor.ID); err != nil {
		t.Fatal(err)
	}
	runID := f.enterParty(t)
	f.send(t, runID, 0, "advance", "")
	obs, err := f.svc.ObserveRun(ctx, actor.PlayerID, actor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(obs.Choices, func(c runhost.OperationChoice) bool { return c.Action == "tool" }) {
		t.Fatalf("expected tool choice for held item-083, got %+v", obs.Choices)
	}
	f.clock.add(3 * time.Second)
	cmd := runhost.Command{PlayerID: actor.PlayerID, ActorID: actor.ID, RunID: runID, ID: id.New(), Version: f.run(t, runID).Version, Action: "tool"}
	if _, err := f.svc.Command(ctx, cmd); err != nil {
		t.Fatalf("use item-083 in challenge: %v", err)
	}
	if got := f.owned(t, 0, "item-083"); got != 0 {
		t.Fatalf("owned item-083 = %d, want 0", got)
	}
	r := f.run(t, runID)
	if r.Round != 1 {
		t.Fatalf("round = %d, want 1", r.Round)
	}
	if held := r.Actor(actor.ID).HeldToolID; held != nil && *held != "" {
		t.Fatalf("held tool = %q, want empty", *held)
	}
	obs, err = f.svc.ObserveRun(ctx, actor.PlayerID, actor.ID)
	if err != nil {
		t.Fatal(err)
	}
	var actionRow *runhost.LogRow
	for i := range obs.Log {
		if slices.ContainsFunc(obs.Log[i].Narration, func(n runhost.LoggedNarration) bool { return n.Kind == corebattle.NarrateWingThrown }) {
			actionRow = &obs.Log[i]
			break
		}
	}
	if actionRow == nil {
		t.Fatalf("wing_thrown row not found in log: %+v", obs.Log)
	}
	var kinds []corebattle.NarrationKind
	for _, n := range actionRow.Narration {
		kinds = append(kinds, n.Kind)
	}
	wantPrefix := []corebattle.NarrationKind{corebattle.NarrateToolUsed, corebattle.NarrateWingThrown, corebattle.NarrateErased}
	if len(kinds) < len(wantPrefix) || !slices.Equal(kinds[:len(wantPrefix)], wantPrefix) {
		t.Fatalf("narration kinds = %v, want prefix %v", kinds, wantPrefix)
	}
}
