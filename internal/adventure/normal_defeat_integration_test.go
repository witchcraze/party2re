package adventure_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/collection"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/monster"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
)

// slimeCommand adds a tameable Test Slime (monster-002) at 1 HP that any
// attack fells and returns the leader's attack on it. Its crystal comes from
// the drop roll.
func slimeCommand(t *testing.T, f *normalFixture, runID string) runhost.Command {
	t.Helper()
	slime := runEnemy("slime-"+id.New()[:8], 1)
	slime.Status, slime.Name, slime.EncounterIdentity = corebattle.StatusKinju, "Test Slime", "monster-002"
	slime.ExperienceReward, slime.GoldReward, slime.MaxHP = 3, 15, 500 // strong against the leader
	f.stage(t, runID, func(r *adventure.NormalRun) {
		r.Round = max(r.Round, 1)
		r.Battle.Actors = append(r.Battle.Actors, slime)
		r.Enemies = append(r.Enemies, slime.ID)
	})
	cmd := exCommand(t, f, runID, id.New(), "attack")
	cmd.TargetID = slime.ID
	return cmd
}

type explicitRunMonsterTamer struct{ svc *monster.Service }

func (t explicitRunMonsterTamer) TameMonster(ctx context.Context, characterID, monsterID, name string) error {
	_, err := t.svc.TameMonster(ctx, characterID, monsterID, name)
	if errors.Is(err, monster.ErrBoxFull) {
		return battle.ErrMonsterBoxFull
	}
	return err
}

func TestNormalRunDefeatRewardsSettleAndReplay(t *testing.T) {
	f := newNormalFixture(t, 2)
	ctx := context.Background()
	leader, ally := f.actors[0], f.actors[1]
	repo, err := database.NewMonsterRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	tamer, err := monster.NewService(f.chars, repo, socialtest.Monster(), monster.WithTransactionProvider(database.NewTransactionProvider(f.db)))
	if err != nil {
		t.Fatal(err)
	}
	f.cfg.Settler.(*battle.Service).SetMonsterTamer(explicitRunMonsterTamer{tamer})
	f.restart(t)
	_, lobby := f.waitingParty(t, "normal")
	entry, err := f.svc.EnterParty(ctx, leader.PlayerID, leader.ID, lobby)
	if err != nil {
		t.Fatal(err)
	}
	runID := entry.Command.RunID
	survivor := runEnemy("ready-survivor", 1000)
	f.stage(t, runID, func(r *adventure.NormalRun) {
		r.Battle.Actors = append(r.Battle.Actors, survivor)
		r.Enemies = append(r.Enemies, survivor.ID)
		r.Battle.SkillBans = map[string]int{"job-79-entry-2": 2}
	})
	assertCaptureSkipsTail := func() {
		t.Helper()
		r := readStockRoom(t, f, runID)
		if !r.LastActions[survivor.ID].IsZero() || r.Battle.SkillBans["job-79-entry-2"] != 2 {
			t.Fatal("capture reached the late tail or the ready enemy answered", r.LastActions, r.Battle.SkillBans)
		}
	}
	assertBalances := func(wantGrants int) {
		t.Helper()
		got, err := f.chars.FindByID(ctx, leader.ID)
		if err != nil || got.Experience != leader.Experience+3*wantGrants || got.Money != leader.Money+16*wantGrants || got.Crystal != leader.Crystal+wantGrants || got.MonsterKills != leader.MonsterKills+wantGrants {
			t.Fatal("actor balances", got, err)
		}
	}
	bad := slimeCommand(t, f, runID)
	before, err := f.store.FindRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	f.store.failWrite.Store(true)
	if _, err := f.svc.Command(ctx, bad); err == nil {
		t.Fatal("failed defeat committed")
	}
	f.store.failWrite.Store(false)
	if after, err := f.store.FindRun(ctx, runID); err != nil || !reflect.DeepEqual(after, before) {
		t.Fatal("failed defeat was saved", after, err)
	}
	assertBalances(0)
	if count, err := repo.CountByLocation(ctx, leader.ID, monster.LocationBox); err != nil || count != 0 {
		t.Fatal("failed defeat tamed a monster", count, err)
	}
	first, err := f.svc.Command(ctx, bad)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.MonsterTames) != 1 || !first.MonsterTames[0].Success || first.MonsterTames[0].MonsterID != "monster-002" || first.MonsterTames[0].MonsterName != "Test Slime" {
		t.Fatal(first.MonsterTames)
	}
	assertCaptureSkipsTail()
	assertNPCRow(t, readStockRoom(t, f, runID), corebattle.NarrateMonsterRose, corebattle.NarrateMonsterJoined)
	if count, err := repo.CountByLocation(ctx, leader.ID, monster.LocationBox); err != nil || count != 1 {
		t.Fatal("accepted defeat did not tame a monster", count, err)
	}
	assertBalances(1)
	f.restart(t)
	draws := f.rng.calls.Load()
	if replay, err := f.svc.Command(ctx, first.Command); err != nil || !reflect.DeepEqual(replay, first) || f.rng.calls.Load() != draws {
		t.Fatal("replay changed the defeat", replay, err)
	}
	for range monster.BoxCapacityForCharacter(leader) - 1 {
		now := time.Now().UTC()
		if err := repo.Save(ctx, monster.MonsterInstance{ID: id.New(), CharacterID: leader.ID, MonsterID: "monster-002", CustomName: "Slime", Location: monster.LocationBox, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	second, err := f.svc.Command(ctx, slimeCommand(t, f, runID))
	if err != nil {
		t.Fatal(err)
	}
	if len(second.MonsterTames) != 1 || second.MonsterTames[0].Success || !second.MonsterTames[0].BoxFull {
		t.Fatal(second.MonsterTames)
	}
	assertCaptureSkipsTail()
	assertNPCRow(t, readStockRoom(t, f, runID), corebattle.NarrateMonsterRose, corebattle.NarrateMonsterTurnedAway)
	assertBalances(2)
	// The ally's own operation releases the stock it earned; a fall keeps it.
	if _, err := f.svc.Command(ctx, f.idleCommand(t, runID, 1)); err != nil {
		t.Fatal(err)
	}
	f.stage(t, runID, fall(ally.ID))
	if got, err := f.chars.FindByID(ctx, ally.ID); err != nil || got.Experience != ally.Experience+6 || got.Money != ally.Money+32 || got.Crystal != ally.Crystal+2 || got.MonsterKills != ally.MonsterKills {
		t.Fatal("ally lost previously earned stock when falling", got, err)
	}
}

func TestNormalRunStage26DefeatAdjustsRowEXP(t *testing.T) {
	for _, tc := range []struct {
		stage string
		exp   int
	}{{adventure.StarterAdventure, 28}, {"stage-26", 30}} {
		t.Run(tc.stage, func(t *testing.T) {
			f := newNormalFixture(t, 1)
			actor := f.actors[0]
			stage, err := f.cfg.Stages.FindByID(tc.stage)
			if err != nil {
				t.Fatal(err)
			}
			enemy := runEnemy("target", 1)
			enemy.NPC = false // Keep the fallen row observable in the saved run.
			enemy.Status, enemy.ExperienceReward, enemy.GoldReward = corebattle.StatusKinju, 24, 10
			cmd := combatRoom(t, f, actor, func(r *adventure.NormalRun) {
				r.Stage = stage
				a := r.Actor(actor.ID)
				a.SetHeldTool("item-167")
				helper := runEnemy("fallen-helper", 0)
				helper.TeamID, helper.MaxHP, helper.RosterIdentity = a.TeamID, 10, "fallen-helper"
				r.Battle.Actors = append(r.Battle.Actors, helper)
			}, enemy)
			cmd.ID, cmd.Action, cmd.TargetID = id.New(), "attack", enemy.ID
			if tc.stage == "stage-26" {
				f.store.failWrite.Store(true)
				_, err := f.svc.Command(t.Context(), cmd)
				f.store.failWrite.Store(false)
				if err == nil {
					t.Fatal("failed save accepted")
				}
				r, err := f.store.FindRun(t.Context(), cmd.RunID)
				if err != nil || r.Version != cmd.Version || r.Actor(enemy.ID).ExperienceReward != 24 || r.Recipients[actor.ID].Applied != (runhost.Earnings{}) {
					t.Fatal("failed save leaked row EXP or credit", r, err)
				}
			}
			credit, err := f.svc.Command(t.Context(), cmd)
			if err != nil {
				t.Fatal(err)
			}
			r, err := f.store.FindRun(t.Context(), cmd.RunID)
			if err != nil {
				t.Fatal(err)
			}
			if row, earned := r.Actor(enemy.ID), credit.Recipient.Applied; row.HP != 0 || row.ExperienceReward != tc.exp || row.GoldReward != 10 || earned.EXP != tc.exp || earned.Gold != 10 {
				t.Fatal("defeat row and credit", row, earned)
			}
		})
	}
}

type explicitRunMonsterRecorder struct{ svc *collection.Service }

func (r explicitRunMonsterRecorder) RecordMonsterDefeat(ctx context.Context, characterID string, record battle.DefeatedMonsterRecord) (bool, bool, error) {
	return r.svc.RecordMonsterDefeat(ctx, characterID, collection.DefeatedMonsterRecord{
		MonsterID:        record.MonsterID,
		SpeciesID:        record.SpeciesID,
		MonsterName:      record.MonsterName,
		Habitat:          record.Habitat,
		Icon:             record.Icon,
		Strong:           record.Strong,
		HP:               record.HP,
		MP:               record.MP,
		Attack:           record.Attack,
		Defense:          record.Defense,
		Agility:          record.Agility,
		ExperienceReward: record.ExperienceReward,
		GoldReward:       record.GoldReward,
	})
}

func TestNormalRunStage15AndOrdinaryCaptureThroughSettlement(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name            string
		setup           func(t *testing.T, f *normalFixture, leaderID string) (adventure.Stage, corebattle.LifetimeActor)
		wantCaptured    bool
		wantMonsterID   string
		wantMonsterName string
		wantIcon        string
	}{
		{
			name: "stage15 generated enemy",
			setup: func(t *testing.T, f *normalFixture, leaderID string) (adventure.Stage, corebattle.LifetimeActor) {
				stage15, err := f.cfg.Stages.FindByID("stage-15")
				if err != nil {
					t.Fatal(err)
				}
				member := corebattle.LifetimeActor{
					Participant: corebattle.Participant{ID: leaderID, Name: "Alice", Icon: "chr_012", TeamID: "party", HP: 100, MaxHP: 100, MP: 50, MaxMP: 50, Attack: 10, Defense: 10, Agility: 10},
					Jobs:        corebattle.BattleJobs{JobID: "job-01", SP: 10},
				}
				enc, err := stage15.BuildOrdinaryEncounter(f.cfg.Monsters, []corebattle.LifetimeActor{member}, member, 1, adventure.CrawlModeNormal, "gen", &scriptedFloatRNG{draws: []float64{0.1, 14.1 / 88.0}})
				if err != nil || len(enc.Actors) == 0 {
					t.Fatalf("stage15 ordinary encounter: %+v %v", enc, err)
				}
				enemy := enc.Actors[0]
				enemy.HP, enemy.Status = 1, corebattle.StatusKinju
				return stage15, enemy
			},
			wantCaptured: true, wantMonsterID: "generated-job:job-14", wantMonsterName: "踊り子", wantIcon: "job_14_f",
		},
		{
			name: "stage15 boss echo",
			setup: func(t *testing.T, f *normalFixture, leaderID string) (adventure.Stage, corebattle.LifetimeActor) {
				stage15, err := f.cfg.Stages.FindByID("stage-15")
				if err != nil {
					t.Fatal(err)
				}
				member := corebattle.LifetimeActor{
					Participant: corebattle.Participant{ID: leaderID, Name: "Alice", Icon: "chr_012", TeamID: "party", HP: 100, MaxHP: 100, MP: 50, MaxMP: 50, Attack: 10, Defense: 10, Agility: 10},
					Jobs:        corebattle.BattleJobs{JobID: "job-01", SP: 10},
				}
				enc, err := stage15.BuildOrdinaryEncounter(f.cfg.Monsters, []corebattle.LifetimeActor{member}, member, adventure.BossFloor, adventure.CrawlModeNormal, "echo", &scriptedFloatRNG{draws: []float64{0.1}})
				if err != nil || len(enc.Actors) != 1 {
					t.Fatalf("stage15 boss encounter: %+v %v", enc, err)
				}
				enemy := enc.Actors[0]
				enemy.HP, enemy.Status = 1, corebattle.StatusKinju
				return stage15, enemy
			},
			wantCaptured: true, wantMonsterID: "party-echo:%s", wantMonsterName: "Alice", wantIcon: "chr_012",
		},
		{
			name: "stage15 uploaded echo refused",
			setup: func(t *testing.T, f *normalFixture, leaderID string) (adventure.Stage, corebattle.LifetimeActor) {
				stage15, err := f.cfg.Stages.FindByID("stage-15")
				if err != nil {
					t.Fatal(err)
				}
				member := corebattle.LifetimeActor{
					Participant: corebattle.Participant{ID: leaderID, Name: "Alice", Icon: "upload/alice.gif", TeamID: "party", HP: 100, MaxHP: 100, MP: 50, MaxMP: 50, Attack: 10, Defense: 10, Agility: 10},
					Jobs:        corebattle.BattleJobs{JobID: "job-01", SP: 10},
				}
				enc, err := stage15.BuildOrdinaryEncounter(f.cfg.Monsters, []corebattle.LifetimeActor{member}, member, adventure.BossFloor, adventure.CrawlModeNormal, "echo-up", &scriptedFloatRNG{draws: []float64{0.1}})
				if err != nil || len(enc.Actors) != 1 {
					t.Fatalf("stage15 boss encounter: %+v %v", enc, err)
				}
				enemy := enc.Actors[0]
				enemy.HP, enemy.Status = 1, corebattle.StatusKinju
				return stage15, enemy
			},
			wantCaptured: false,
		},
		{
			name: "ordinary enemy strips suffix",
			setup: func(t *testing.T, f *normalFixture, leaderID string) (adventure.Stage, corebattle.LifetimeActor) {
				stage0, err := f.cfg.Stages.FindByID("stage-00")
				if err != nil {
					t.Fatal(err)
				}
				member := corebattle.LifetimeActor{
					Participant: corebattle.Participant{ID: leaderID, Name: "Alice", Icon: "chr_012", TeamID: "party", HP: 100, MaxHP: 100},
				}
				enc, err := stage0.BuildOrdinaryEncounter(f.cfg.Monsters, []corebattle.LifetimeActor{member}, member, 1, adventure.CrawlModeNormal, "ord", &scriptedFloatRNG{draws: []float64{0.0}})
				if err != nil || len(enc.Actors) == 0 {
					t.Fatalf("stage0 ordinary encounter: %+v %v", enc, err)
				}
				enemy := enc.Actors[0]
				enemy.HP, enemy.Status = 1, corebattle.StatusKinju
				if enemy.Name != battle.CleanMonsterName(enemy.Name)+"A" {
					t.Fatalf("ordinary enemy name = %q, want suffix A", enemy.Name)
				}
				return stage0, enemy
			},
			wantCaptured: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newNormalFixture(t, 1)
			leader := f.actors[0]
			monRepo, err := database.NewMonsterRepository(f.db)
			if err != nil {
				t.Fatal(err)
			}
			tamer, err := monster.NewService(f.chars, monRepo, socialtest.Monster(), monster.WithTransactionProvider(database.NewTransactionProvider(f.db)))
			if err != nil {
				t.Fatal(err)
			}
			colRepo, err := database.NewCollectionRepository(f.db)
			if err != nil {
				t.Fatal(err)
			}
			colSvc, err := collection.NewService(colRepo, 100, 100, socialtest.Collection())
			if err != nil {
				t.Fatal(err)
			}
			settler := f.cfg.Settler.(*battle.Service)
			settler.SetMonsterTamer(explicitRunMonsterTamer{tamer})
			settler.SetMonsterDefeatRecorder(explicitRunMonsterRecorder{colSvc})

			stage, enemy := tc.setup(t, f, leader.ID)
			cmd := combatRoom(t, f, leader, func(r *adventure.NormalRun) {
				r.Stage = stage
			}, enemy)
			cmd.ID, cmd.Action, cmd.TargetID = id.New(), "attack", enemy.ID
			res, err := f.svc.Command(ctx, cmd)
			if err != nil {
				t.Fatal(err)
			}
			box, err := monRepo.ListByCharacterID(ctx, leader.ID)
			if err != nil {
				t.Fatal(err)
			}
			book, _, err := colSvc.GetMonsterBook(ctx, leader.ID)
			if err != nil {
				t.Fatal(err)
			}
			if !tc.wantCaptured {
				if len(res.MonsterTames) != 0 || len(box) != 0 || len(book) != 0 {
					t.Fatalf("uploaded icon capture was not refused: tames=%+v box=%+v book=%+v", res.MonsterTames, box, book)
				}
				return
			}
			wantID := tc.wantMonsterID
			if wantID == "party-echo:%s" {
				wantID = "party-echo:" + leader.ID
			}
			if wantID == "" {
				wantID = enemy.SpeciesID
			}
			wantName := tc.wantMonsterName
			if wantName == "" {
				wantName = battle.CleanMonsterName(enemy.Name)
			}
			wantIcon := tc.wantIcon
			if wantIcon == "" {
				wantIcon = enemy.Icon
			}
			if len(res.MonsterTames) != 1 || !res.MonsterTames[0].Success || res.MonsterTames[0].MonsterID != wantID || res.MonsterTames[0].MonsterName != wantName {
				t.Fatalf("tames = %+v, want id=%q name=%q", res.MonsterTames, wantID, wantName)
			}
			if len(box) != 1 || box[0].MonsterID != wantID || box[0].CustomName != wantName {
				t.Fatalf("ranch = %+v, want id=%q name=%q", box, wantID, wantName)
			}
			if len(book) != 1 || book[0].MonsterID != wantID || book[0].MonsterName != wantName || book[0].Icon != wantIcon {
				t.Fatalf("monster book = %+v, want (%q, %q, %q)", book, wantID, wantName, wantIcon)
			}
		})
	}
}

type scriptedFloatRNG struct {
	draws []float64
	idx   int
}

func (r *scriptedFloatRNG) Float64() float64 {
	v := r.draws[r.idx%len(r.draws)]
	r.idx++
	return v
}

func (r *scriptedFloatRNG) Intn(n int) int { return int(r.Float64() * float64(n)) }
