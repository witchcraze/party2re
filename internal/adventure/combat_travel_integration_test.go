package adventure_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil"
)

// installTravel gives the requester an asset session for held travel tools.
func installTravel(t *testing.T, f *normalFixture) {
	t.Helper()
	withAssetSession(t, f)
	f.restart(t)
}

func addTravelTool(t *testing.T, f *normalFixture, actor int, definition string) coreitem.Instance {
	t.Helper()
	inv, err := f.invs.FindByCharacterID(context.Background(), f.actors[actor].ID)
	if err != nil {
		t.Fatal(err)
	}
	tool, err := coreitem.NewInstance(definition, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := inv.Add(tool); err != nil {
		t.Fatal(err)
	}
	if err := f.invs.Save(context.Background(), inv); err != nil {
		t.Fatal(err)
	}
	return tool
}

// travelCommand uses the actor's single held tool (どうぐ) with a destination.
func travelCommand(t *testing.T, f *normalFixture, run string, actor int, input string) runhost.Command {
	t.Helper()
	r, err := f.store.FindRun(context.Background(), run)
	if err != nil || r == nil {
		t.Fatal(r, err)
	}
	f.clock.add(3 * time.Second)
	a := f.actors[actor]
	return runhost.Command{RunID: run, ID: id.New(), PlayerID: a.PlayerID, ActorID: a.ID, Version: r.Version, Action: "tool", Input: input}
}

func TestCombatTravelSQLReceiptRollbackAndTryConversion(t *testing.T) {
	f := newNormalFixture(t, 1)
	installTravel(t, f)
	tool := addTravelTool(t, f, 0, "item-107")
	entry := f.enter(t, "try")
	run := entry.Command.RunID
	f.earn(t, run, 0)
	before, err := f.store.FindRun(context.Background(), run)
	if err != nil {
		t.Fatal(err)
	}
	cmd := travelCommand(t, f, run, 0, `{}`)
	f.store.failWrite.Store(true)
	if _, err := f.svc.Command(context.Background(), cmd); err == nil {
		t.Fatal("SQL failure accepted")
	}
	after, err := f.store.FindRun(context.Background(), run)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("rollback changed run", err)
	}
	inv, err := f.invs.FindByCharacterID(context.Background(), cmd.ActorID)
	if _, ok := inv.Find(tool.ID); err != nil || !ok {
		t.Fatal("rollback consumed tool", err)
	}
	f.store.failWrite.Store(false)
	f.store.loseCommit.Store(true)
	first, err := f.svc.Command(context.Background(), cmd)
	if err != nil || first.Round != 10 {
		t.Fatal(first, err)
	}
	f.restart(t)
	calls := f.rng.calls.Load()
	again, err := f.svc.Command(context.Background(), cmd)
	if err != nil || !reflect.DeepEqual(first, again) || calls != f.rng.calls.Load() {
		t.Fatal("receipt replay changed facts", err)
	}
	inv, err = f.invs.FindByCharacterID(context.Background(), cmd.ActorID)
	if _, ok := inv.Find(tool.ID); err != nil || ok {
		t.Fatal("tool not consumed", err)
	}
	f.clock.add(3 * time.Second)
	advance := cmd
	advance.ID, advance.Version, advance.Action, advance.TargetID, advance.Input = "treasure", first.Version, "advance", "", ""
	created, err := f.svc.Command(context.Background(), advance)
	if err != nil {
		t.Fatal(err)
	}
	f.restart(t)
	if retry, err := f.svc.Command(context.Background(), advance); err != nil || !reflect.DeepEqual(created, retry) {
		t.Fatal(retry, err)
	}
	r, err := f.store.FindRun(context.Background(), run)
	if err != nil || r.Round != 11 || len(r.Enemies) != 0 || r.ClearPending || r.StageCleared || r.Mode != "normal" || r.Recipients[cmd.ActorID].Pending.Gold != 7 || r.Recipients[cmd.ActorID].Conditional.Gold != 0 {
		t.Fatal(r, err)
	}
	assertNPCRow(t, r, corebattle.NarrateStageAdvanced)
	if n := r.Log[len(r.Log)-2].Narration; len(n) != 1 || n[0].Kind != corebattle.NarrateTryEarned || n[0].Reward.Currency != 7 {
		t.Fatalf("try settlement row = %+v", n)
	}
	f.send(t, run, 0, "exit", "")
	c, err := f.chars.FindByID(context.Background(), cmd.ActorID)
	if err != nil || c.Money != f.actors[0].Money+7 || c.Tired != 34 {
		t.Fatal(c, err)
	}
}

func TestCombatTravelSQLNPCSummonsFromCurrentStage(t *testing.T) {
	for _, tc := range []struct {
		name, stage, summon string
		travel, delayed     bool
	}{
		{"without travel", "stage-04", "ordinary-04-monster-95", false, false},
		{"during travel", "stage-16", "ordinary-16-monster-75", true, false},
		{"after travel", "stage-16", "ordinary-16-monster-75", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, _ := lowRunCombat(t, 1)
			rng := &scriptRNG{}
			f.cfg.RNG = rng
			f.restart(t)
			stage, err := f.cfg.Stages.FindByID("stage-04")
			if err != nil {
				t.Fatal(err)
			}
			monster, err := f.cfg.Monsters.FindByID(tc.summon)
			if err != nil {
				t.Fatal(err)
			}
			want := monster.NPCPayload()
			pool := make([]corebattle.LifetimeActor, 0, len(stage.Ordinary.MonsterIDs))
			for _, id := range stage.Ordinary.MonsterIDs {
				m, err := f.cfg.Monsters.FindByID(id)
				if err != nil {
					t.Fatal(err)
				}
				pool = append(pool, m.NPCPayload())
			}
			if tc.travel {
				grantHeldTo(t, f, 0, "item-067")
			}
			summoner := runEnemy("summoner", 5000)
			summoner.EncounterIdentity = "ordinary-04-monster-37"
			summoner.Jobs.JobID, summoner.MP, summoner.MaxMP = "job-95", 50, 50
			guard := runEnemy("guard", 5000)
			cmd := combatRoom(t, f, f.actors[0], func(r *adventure.NormalRun) {
				r.Stage, r.EncounterStageID = stage, stage.ID
				r.EncounterPool = pool
				r.Actor(f.actors[0].ID).CMPNeedCharge = 9
				if tc.delayed {
					for _, id := range r.Enemies {
						r.LastActions[id] = f.clock.Now().Add(time.Second)
					}
				}
			}, summoner, guard)
			before := readStockRoom(t, f, cmd.RunID)
			use := combatCommand(cmd, "defend", "defend", "", "")
			if tc.travel {
				use = combatCommand(cmd, "travel", "tool", "", "")
			}
			// .5 selects weighted position 4 in stage04 and position 0 in stage16.
			draws := []float64{.5, .5, .99, .5, 0, .5}
			rng.draws = draws
			if tc.delayed {
				rng.draws = draws[:2]
			}
			receipt, err := f.svc.Command(t.Context(), use)
			if err != nil {
				t.Fatal(err)
			}
			f.restart(t)
			r := readStockRoom(t, f, cmd.RunID)
			if r.Stage.ID != tc.stage || r.EncounterStageID != stage.ID || r.Round != 1 || r.EncounterFloor != 1 {
				t.Fatalf("unexpected coordinates: stage=%s floor=%d encounter=%s/%d", r.Stage.ID, r.Round, r.EncounterStageID, r.EncounterFloor)
			}
			if again, err := f.svc.Command(t.Context(), use); err != nil || !reflect.DeepEqual(again, receipt) {
				t.Fatalf("tool receipt replay: %+v %v", again, err)
			}
			if got := heldItems(t, f, 0); len(got) != 0 || !reflect.DeepEqual(readStockRoom(t, f, cmd.RunID), r) {
				t.Fatalf("tool or room changed unexpectedly after replay: held=%v", got)
			}
			if tc.delayed {
				if !slices.Equal(r.Enemies, before.Enemies) || !r.LastActions[summoner.ID].Equal(before.LastActions[summoner.ID]) {
					t.Fatalf("travel ran a response before cooldown ended: %v %v", r.Enemies, r.LastActions)
				}
				f.clock.add(3 * time.Second)
				cmd.Version = r.Version
				rng.draws = draws
				r = accepted(t, f, combatCommand(cmd, "respond", "defend", "", ""))
			}
			if len(r.Enemies) != 3 || r.Enemies[0] != guard.ID || r.Enemies[2] != summoner.ID ||
				!r.LastActions[summoner.ID].Equal(f.clock.Now()) || !r.LastActions[guard.ID].Equal(before.LastActions[guard.ID]) {
				t.Fatalf("summoner did not respond and rotate after guard and summon: enemies=%v actions=%v", r.Enemies, r.LastActions)
			}
			a := r.Actor(r.Enemies[1])
			if a == nil {
				t.Fatalf("summoned actor %s is missing", r.Enemies[1])
			}
			if a.EncounterIdentity != want.EncounterIdentity || a.NPCLoadout == nil || a.NPCLoadout.Source != want.NPCLoadout.Source || a.TeamID != summoner.TeamID {
				t.Fatalf("wanted %s on %s, got identity=%s team=%s loadout=%+v", tc.summon, summoner.TeamID, a.EncounterIdentity, a.TeamID, a.NPCLoadout)
			}
		})
	}
}

func TestCombatTravelSQL150KeepsGeneratedEncounter(t *testing.T) {
	f := newNormalFixture(t, 1)
	installTravel(t, f)
	addTravelTool(t, f, 0, "item-150")
	run := f.enter(t, "normal").Command.RunID
	f.send(t, run, 0, "advance", "")
	f.stage(t, run, func(r *adventure.NormalRun) {
		r.Battle.SkillBans = map[string]int{"job-79-entry-2": 2}
		r.Battle.Fields.AntiTurns = 3
	})
	before := readStockRoom(t, f, run)
	if before.NextNPC(f.clock.Now()) == "" {
		t.Fatal("fixture needs a ready enemy")
	}
	cmd := travelCommand(t, f, run, 0, `{"floor":10}`)
	f.store.failWrite.Store(true)
	if _, err := f.svc.Command(context.Background(), cmd); err == nil {
		t.Fatal("failed SQL accepted")
	}
	f.store.failWrite.Store(false)
	f.restart(t)
	if _, err := f.svc.Command(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	r, err := f.store.FindRun(context.Background(), run)
	if err != nil {
		t.Fatal(err)
	}
	if r.Actor(before.Enemies[0]) != nil || !r.ClearPending || r.EncounterFloor != 10 || r.Round != 10 || len(r.Enemies) == 0 || len(r.EncounterPool) == 0 {
		t.Fatal("wrong persisted roster/generation flags", r)
	}
	npc := r.Log[len(r.Log)-1]
	if len(npc.Narration) != 1 || npc.Narration[0].Kind != corebattle.NarrateWarped || npc.Narration[0].Amount != 10 || npc.Name != "" {
		t.Fatalf("warp row: %+v", npc)
	}
	if r.Battle.SkillBans["job-79-entry-2"] != 2 || r.Battle.Fields.AntiTurns != 2 {
		t.Fatal("warp must tick the anti-field and skip skill-ban expiry")
	}
	for _, enemy := range r.Enemies {
		if !r.LastActions[enemy].IsZero() {
			t.Fatal("generated member answered", enemy)
		}
	}
	data, _ := json.Marshal(r)
	calls := f.rng.calls.Load()
	f.restart(t)
	if _, err := f.svc.Command(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	loaded, err := f.store.FindRun(context.Background(), run)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := json.Marshal(loaded)
	if string(data) != string(again) || calls != f.rng.calls.Load() {
		t.Fatal("replay repeated generation/response")
	}
}

func TestCombatTravelSQLNoEffectSkipAndRejection(t *testing.T) {
	for _, scenario := range []string{"no-effect", "skip", "invalid"} {
		t.Run(scenario, func(t *testing.T) {
			f := newNormalFixture(t, 1)
			installTravel(t, f)
			definition := "item-083"
			if scenario == "invalid" {
				definition = "item-150"
			}
			tool := addTravelTool(t, f, 0, definition)
			run := f.enter(t, "normal").Command.RunID
			f.stage(t, run, travel10)
			if scenario == "skip" {
				// Dofuu always skips the callback (and its consumption) but completes the tail.
				skipNextCallback(t, f, run, f.actors[0].ID)
			}
			before, err := f.store.FindRun(context.Background(), run)
			if err != nil {
				t.Fatal(err)
			}
			cmd := travelCommand(t, f, run, 0, `{}`)
			_, err = f.svc.Command(context.Background(), cmd)
			if (err != nil) != (scenario == "invalid") {
				t.Fatal(err)
			}
			after, readErr := f.store.FindRun(context.Background(), run)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if after.Round != 10 || scenario == "invalid" && !reflect.DeepEqual(before, after) {
				t.Fatal("wrong no-effect/rejection", after)
			}
			inv, err := f.invs.FindByCharacterID(context.Background(), cmd.ActorID)
			if err != nil {
				t.Fatal(err)
			}
			_, exists := inv.Find(tool.ID)
			if exists != (scenario != "no-effect") {
				t.Fatal("wrong consumption", scenario)
			}
		})
	}
}

func TestCombatTravelSQLPairedTravelAndExit(t *testing.T) {
	f := newNormalFixture(t, 2)
	installTravel(t, f)
	tools := []coreitem.Instance{addTravelTool(t, f, 0, "item-107"), addTravelTool(t, f, 1, "item-107")}
	_, lobby := f.waitingParty(t, "normal")
	leader := f.actors[0]
	entry, err := f.svc.EnterParty(context.Background(), leader.PlayerID, leader.ID, lobby)
	if err != nil {
		t.Fatal(err)
	}
	run := entry.Command.RunID
	commands := []runhost.Command{travelCommand(t, f, run, 0, `{}`), travelCommand(t, f, run, 1, `{}`)}
	stats := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(worker, op int) error {
		_, err := f.svc.Command(context.Background(), commands[(worker+op)%2])
		if errors.Is(err, runhost.ErrConflict) {
			return nil
		}
		return err
	})
	if stats.Failures != 0 {
		t.Fatal(stats)
	}
	remaining := 0
	for _, actor := range f.actors {
		inv, err := f.invs.FindByCharacterID(context.Background(), actor.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range inv.Items {
			remaining += item.Quantity
		}
	}
	if remaining != 1 {
		t.Fatal("competing commands consumed wrong quantity", remaining)
	}
	// Next version races the surviving tool command against the other actor's exit.
	r, err := f.store.FindRun(context.Background(), run)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := f.invs.FindByCharacterID(context.Background(), leader.ID)
	if err != nil {
		t.Fatal(err)
	}
	owner := 0
	if _, ok := inv.Find(tools[0].ID); !ok {
		owner = 1
	}
	travel := travelCommand(t, f, run, owner, `{}`)
	other := f.actors[1-owner]
	exit := runhost.Command{RunID: run, ID: "racing-exit", PlayerID: other.PlayerID, ActorID: other.ID, Version: r.Version, Action: "exit"}
	stats = testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(worker, op int) error {
		cmd := travel
		if (worker+op)%2 == 1 {
			cmd = exit
		}
		_, err := f.svc.Command(context.Background(), cmd)
		if errors.Is(err, runhost.ErrConflict) {
			return nil
		}
		return err
	})
	if stats.Failures != 0 {
		t.Fatal(stats)
	}
	r, err = f.store.FindRun(context.Background(), run)
	if err != nil || r == nil {
		t.Fatal(r, err)
	}
	if r.Version != travel.Version+1 || !slices.Contains(r.Roster, f.actors[owner].ID) {
		t.Fatal("race lost surviving roster", r)
	}
	inv, err = f.invs.FindByCharacterID(context.Background(), f.actors[owner].ID)
	if err != nil {
		t.Fatal(err)
	}
	_, exists := inv.Find(tools[owner].ID)
	if exists != (len(r.Roster) == 1) {
		t.Fatal("exit race duplicated/lost a tool", r)
	}
}

func TestCombatTravelSQLTreasureEncounterSurvivesCoordinates(t *testing.T) {
	f := newNormalFixture(t, 1)
	installTravel(t, f)
	addTravelTool(t, f, 0, "item-107")
	run := f.enter(t, "normal").Command.RunID
	f.stage(t, run, travel10)
	f.send(t, run, 0, "advance", "")
	before, err := f.store.FindRun(context.Background(), run)
	if err != nil || len(before.Boxes) == 0 {
		t.Fatal(before, err)
	}
	cmd := travelCommand(t, f, run, 0, `{}`)
	if _, err := f.svc.Command(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	after, err := f.store.FindRun(context.Background(), run)
	if err != nil || after.Round != 10 || !reflect.DeepEqual(before.Boxes, after.Boxes) {
		t.Fatal("treasure encounter lost", after, err)
	}
	f.clock.add(3 * time.Second)
	advance := cmd
	advance.Action, advance.TargetID, advance.Input, advance.ID, advance.Version = "advance", "", "", "blocked-advance", after.Version
	if _, err := f.svc.Command(context.Background(), advance); !errors.Is(err, adventure.ErrInvalidFloorAction) {
		t.Fatal("unopened treasure was treated as no enemies", err)
	}
	addTravelTool(t, f, 0, "item-150")
	if _, err := f.svc.Command(context.Background(), travelCommand(t, f, run, 0, `{"floor":1}`)); err != nil {
		t.Fatal(err)
	}
	after, err = f.store.FindRun(context.Background(), run)
	if err != nil || len(after.Boxes) != 0 || len(after.Enemies) == 0 {
		t.Fatal("tool150 retained replaced chests", after, err)
	}
}

func skipNextCallback(t *testing.T, f *normalFixture, run, actor string) {
	t.Helper()
	if err := f.store.WithRunForUpdate(context.Background(), run, false, func(ctx context.Context) error {
		r, err := f.store.FindRun(ctx, run)
		if err != nil {
			return err
		}
		runActorByID(r, actor).Status = corebattle.StatusDofuu
		r.Version++
		return f.store.SaveRun(ctx, *r, r.Version-1)
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCombatTravelSQL150TemporaryFieldUsesOriginalEnemies(t *testing.T) {
	for _, tc := range []struct {
		name      string
		empty     bool
		wantField string
		wantTurns int
	}{
		{name: "empty", empty: true, wantField: "burn", wantTurns: 1},
		{name: "occupied", empty: false, wantField: "", wantTurns: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newNormalFixture(t, 1)
			installTravel(t, f)
			addTravelTool(t, f, 0, "item-150")
			run := f.enter(t, "normal").Command.RunID
			if tc.empty {
				f.stage(t, run, func(r *adventure.NormalRun) {
					r.DiscardEncounter()
					r.Round = 2
				})
			} else {
				f.send(t, run, 0, "advance", "")
			}
			f.stage(t, run, func(r *adventure.NormalRun) {
				r.Battle.Fields = corebattle.LifetimeFields{Temporary: "burn", Turns: 1}
			})
			cmd := travelCommand(t, f, run, 0, `{"floor":1}`)
			if _, err := f.svc.Command(context.Background(), cmd); err != nil {
				t.Fatal(err)
			}
			r, err := f.store.FindRun(context.Background(), run)
			if err != nil {
				t.Fatal(err)
			}
			if r.Battle.Fields.Temporary != tc.wantField || r.Battle.Fields.Turns != tc.wantTurns {
				t.Fatalf("fields=%+v, want temp=%q turns=%d", r.Battle.Fields, tc.wantField, tc.wantTurns)
			}
			if len(r.Enemies) == 0 || r.Round != 1 || r.EncounterFloor != 1 {
				t.Fatalf("generated encounter not saved: round=%d floor=%d enemies=%v", r.Round, r.EncounterFloor, r.Enemies)
			}
			for _, enemy := range r.Enemies {
				if !r.LastActions[enemy].IsZero() {
					t.Fatalf("generated member answered: %s", enemy)
				}
			}
			var expired bool
			for _, entry := range r.Log {
				for _, n := range entry.Narration {
					if n.Kind == corebattle.NarrateFieldExpired {
						expired = true
					}
				}
			}
			if expired == tc.empty {
				t.Fatalf("NarrateFieldExpired=%v, empty=%v", expired, tc.empty)
			}
			f.restart(t)
			reloaded, err := f.store.FindRun(context.Background(), run)
			if err != nil || !slices.Equal(reloaded.Enemies, r.Enemies) || reloaded.Battle.Fields != r.Battle.Fields {
				t.Fatalf("reload mismatch: err=%v reloaded=%+v", err, reloaded)
			}
		})
	}
}
