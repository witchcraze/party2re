package runhost

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/random"
)

func ordinaryTestOperation(t *testing.T, r *State, ctx OperationContext, cmd Command) (*corebattle.PlayerOperation, error) {
	t.Helper()
	ops, err := r.operations(cmd, ctx, nil)
	if err != nil {
		return nil, err
	}
	parsed, err := ops.parseTyped(cmd)
	if err != nil {
		return nil, err
	}
	if parsed.Kind != OperationBattle {
		t.Fatalf("expected battle action, got %+v", parsed)
	}
	targets := ops.ctx.Callback.TargetContext
	damage := corebattle.DamageContext{EffectContext: corebattle.EffectContext{TargetContext: targets, RequesterLevel: ctx.Callback.Damage.RequesterLevel}}
	defeat := &corebattle.DefeatContext{EquipmentResetContext: corebattle.EquipmentResetContext{TargetContext: targets}}
	return &corebattle.PlayerOperation{First: parsed.First.PlayerAction, Tail: corebattle.PlayerTailContext{DamageContext: damage, DefeatContext: defeat}, ResponseEnabled: true}, nil
}

// applyTestOperation saves an operation with the opposing side a formation rebuilt.
func applyTestOperation(r *State, op *corebattle.PlayerOperation, rng random.Generator) (corebattle.PlayerOperationResult, error) {
	result, err := r.Battle.ApplyPlayerOperation(op, rng)
	if err == nil && result.NormalAction && (op.First.EntryID == "front" || op.First.EntryID == "back") {
		r.Enemies = slices.Clone(result.Target.EnemyIDs)
		r.syncFormation()
	}
	return result, err
}

func applyOrdinaryTestAction(t *testing.T, r *State, ctx OperationContext, cmd Command, rng random.Generator) (corebattle.PlayerOperationResult, error) {
	t.Helper()
	op, err := ordinaryTestOperation(t, r, ctx, cmd)
	if err != nil {
		return corebattle.PlayerOperationResult{}, err
	}
	return applyTestOperation(r, op, rng)
}

func TestOrdinaryFormationUsesMemberScanAndSurvivesReload(t *testing.T) {
	r, ctx := operationFixture()
	r.Roster = []string{"a", "d", "b"}
	r.Enemies = []string{"c", "e"}
	d := r.Actor("b").Clone()
	d.ID = "d"
	e, fallen := r.Actor("c").Clone(), r.Actor("c").Clone()
	e.ID, fallen.ID, fallen.HP, fallen.NPC = "e", "fallen", 0, false
	r.Battle.Actors = slices.Insert(r.Battle.Actors, 1, d, fallen, e)
	r.Battle.SkillBans = map[string]int{"unrelated": 2}
	r.Actor("d").CMPNeedCharge = 3
	r.Admission.Speed = 10
	now := time.Unix(100, 0)
	r.LastActions = map[string]time.Time{"e": now}
	rng := &fixedRNG{value: .5}

	result, err := applyOrdinaryTestAction(t, r, ctx, Command{ActorID: "d", Action: "front"}, rng)
	if err != nil || !result.Accepted || !result.ResponseReached || r.Battle.SkillBans["unrelated"] != 1 {
		t.Fatalf("formation did not reach the ordinary tail: %+v %v", result, err)
	}
	if !slices.Equal(r.Roster, []string{"d", "a", "b"}) || !slices.Equal(r.Enemies, []string{"fallen", "e", "c"}) || r.NextNPC(now, time.Duration(r.Admission.Speed)*time.Second) != "c" {
		t.Fatalf("first formation: party %v enemies %v next %s", r.Roster, r.Enemies, r.NextNPC(now, time.Duration(r.Admission.Speed)*time.Second))
	}
	if err := r.RecordNPCResponse("c", now); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var loaded State
	if err := json.Unmarshal(data, &loaded); err != nil {
		t.Fatal(err)
	}
	result, err = applyOrdinaryTestAction(t, &loaded, ctx, Command{ActorID: "a", Action: "back"}, rng)
	var members []string
	for _, a := range loaded.Battle.Actors {
		members = append(members, a.ID)
	}
	if err != nil || !result.Accepted || !slices.Equal(loaded.Roster, []string{"d", "b", "a"}) ||
		!slices.Equal(members, []string{"d", "b", "a", "e", "c", "fallen"}) || loaded.LeaderID != "a" {
		t.Fatalf("second formation: party %v members %v result %+v error %v", loaded.Roster, members, result, err)
	}
	if !slices.Equal(loaded.Enemies, []string{"e", "c", "fallen"}) || loaded.NextNPC(now.Add(10*time.Second), time.Duration(loaded.Admission.Speed)*time.Second) != "e" {
		t.Fatalf("reloaded NPC order: %v", loaded.Enemies)
	}
}

func TestOrdinarySurvivalUsesSharedHealingAndLateCost(t *testing.T) {
	for _, tc := range []struct {
		name            string
		jobs            corebattle.BattleJobs
		encounter       bool
		mp, hp, df, pay int
	}{
		{"current", corebattle.BattleJobs{JobID: "job-78", SP: 55}, false, 10, 181, 100, 10},
		{"previous", corebattle.BattleJobs{OldJobID: "job-78", OldSP: 55}, false, 10, 181, 100, 10},
		{"combat", corebattle.BattleJobs{JobID: "job-78", SP: 55}, true, 14, 408, 80, 14},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, ctx := operationFixture()
			ctx.Definitions.RegisterTreatmentMischief(&corebattle.TreatmentMischiefContext{})
			a := r.Actor("a")
			a.Jobs, a.MP, a.HP, a.MaxHP, a.Defense, a.Tension = tc.jobs, tc.mp, 30, 500, 100, 1
			a.Status, a.ItemDefinitionIDs = corebattle.StatusMagicSeal, []string{"item-146"}
			a.CMPNeedCharge = 3
			if !tc.encounter {
				r.Actor("c").HP = 0
			}
			action := "between-encounter-survival"
			if tc.encounter {
				action = "job-78-entry-3"
			}
			cmd := Command{ActorID: "a", Action: action, TargetID: "b"}
			parsed, err := r.parseOperation(cmd, ctx, nil)
			if err != nil || parsed.First.Cost != tc.pay || (parsed.First.EntryID == "job-78-entry-3") != tc.encounter {
				t.Fatalf("survival binding: %+v %v", parsed, err)
			}
			if tc.encounter {
				// The existing job callback has its own port and identity.
				frame := corebattle.CallbackContext{TargetContext: corebattle.TargetContext{ActorID: "a", PartyIDs: []string{"a", "b"}, EnemyIDs: []string{"c"}}}
				err = r.Battle.ApplyInvocations(&frame, ctx.Definitions.Invocations, []corebattle.CallbackInvocation{parsed.First.Invocation}, &fixedRNG{value: .5})
			} else {
				op, err := ordinaryTestOperation(t, r, ctx, cmd)
				if err != nil {
					t.Fatal(err)
				}
				execute := op.First.Execute
				op.First.Execute = func(state *corebattle.LifetimeState, rng random.Generator) (corebattle.PlayerActionFacts, error) {
					facts, err := execute(state, rng)
					if r.Actor("a").MP != tc.pay || facts.HealCalls != 1 {
						t.Errorf("callback must return before the late charge, MP %d facts %+v", r.Actor("a").MP, facts)
					}
					return facts, err
				}
				result, applyErr := applyTestOperation(r, op, &fixedRNG{value: .5})
				if applyErr != nil || !result.Accepted || result.ResponseReached {
					t.Fatalf("survival result: %+v %v", result, applyErr)
				}
			}
			a = r.Actor("a")
			if err != nil || a.HP != tc.hp || a.Defense != tc.df || !tc.encounter && a.MP != 0 || r.Actor("b").HP != 100 {
				t.Fatalf("survival result: HP %d DF %d MP %d ally HP %d error %v", a.HP, a.Defense, a.MP, r.Actor("b").HP, err)
			}
		})
	}
}

func TestOrdinarySeparatorIsHiddenAndUnselectable(t *testing.T) {
	r, ctx := operationFixture()
	a := r.Actor("a")
	a.Jobs.OldJobID, a.Jobs.OldSP = "job-01", 1
	a.Custom = &corebattle.CustomLoadout{Name: "br", Gems: [3]string{"missing"}}
	cmd := Command{ActorID: "a", Action: "br"}
	choices, err := r.DiscoverOperations(cmd, ctx, nil)
	if err != nil || slices.ContainsFunc(choices, func(c OperationChoice) bool { return c.Action == "br" || c.Action == "custom" }) {
		t.Fatalf("separator is visible: %+v %v", choices, err)
	}
	if _, err := r.parseOperation(cmd, ctx, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("separator selectable: %v", err)
	}
}

func TestOrdinaryActionsRejectWithoutChangingTheRun(t *testing.T) {
	r, ctx := operationFixture()
	a := r.Actor("a")
	a.Jobs.JobID, a.Jobs.SP, a.MP = "job-78", 55, 9
	r.Actor("c").HP = 0
	r.Battle.SkillBans = map[string]int{"front": 2}
	before, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	rng := &fixedRNG{}
	for _, action := range []string{"front", "between-encounter-survival"} {
		if _, err := applyOrdinaryTestAction(t, r, ctx, Command{ActorID: "a", Action: action}, rng); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("%s rejected with %v", action, err)
		}
	}
	after, err := json.Marshal(r)
	if err != nil || !slices.Equal(before, after) || rng.calls != 0 {
		t.Fatalf("rejected action mutated the run or drew randomness: %v, draws %d", err, rng.calls)
	}

	r.Actor("c").HP = 100
	delete(r.Battle.SkillBans, "front")
	op, err := ordinaryTestOperation(t, r, ctx, Command{ActorID: "b", Action: "front"})
	if err != nil {
		t.Fatal(err)
	}
	failure := errors.New("test tail failure")
	op.LevelUp = func(state *corebattle.LifetimeState, _ random.Generator) (bool, error) {
		if state.Actors[0].ID != "b" {
			t.Error("tail ran before the formation")
		}
		return false, failure
	}
	before, err = json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = applyTestOperation(r, op, rng); !errors.Is(err, failure) {
		t.Fatalf("operation returned %v", err)
	}
	after, err = json.Marshal(r)
	if err != nil || !slices.Equal(before, after) {
		t.Fatalf("failed tail changed saved formation: %v", err)
	}
}

// fixedRNG draws value for every float and its scaled integer.
type fixedRNG struct {
	value float64
	calls int
}

func (r *fixedRNG) Float64() float64 { r.calls++; return r.value }
func (r *fixedRNG) Intn(n int) int   { return int(r.Float64() * float64(n)) }

func TestFallenHeadEnemyPreservesNPCHeadRotation(t *testing.T) {
	now := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	makeEnemy := func(id, name string, hp int) corebattle.LifetimeActor {
		return corebattle.LifetimeActor{
			Participant: corebattle.Participant{
				ID: id, Name: name, TeamID: "enemy",
				HP: hp, MaxHP: 500, MP: 50, MaxMP: 50,
				Attack: 20, Defense: 10, Agility: 10,
				Gear: &corebattle.BattleGearStats{},
			},
			NPC: true, Hit: 95, Tension: 1,
		}
	}

	t.Run("rotates fallen head A to tail before pruning to [B C]", func(t *testing.T) {
		run := &testRun{State: State{
			ID:        "run-head-rotation",
			Kind:      "normal",
			Round:     1,
			Admission: Admission{Name: "冒険", Speed: 10},
			LeaderID:  "player",
			Roster:    []string{"player"},
			Enemies:   []string{"foe-a", "foe-b", "foe-c"},
			LastActions: map[string]time.Time{
				"player": now.Add(-20 * time.Second),
				"foe-a":  now.Add(-20 * time.Second),
				"foe-b":  now.Add(-20 * time.Second),
				"foe-c":  now.Add(-20 * time.Second),
			},
			Recipients: map[string]Recipient{
				"player": {PlayerID: "owner"},
			},
			Battle: corebattle.LifetimeState{
				Actors: []corebattle.LifetimeActor{
					{
						Participant: corebattle.Participant{
							ID: "player", Name: "Alice", TeamID: "party",
							HP: 500, MaxHP: 500, Attack: 300, Defense: 50, Agility: 50,
							Gear: &corebattle.BattleGearStats{},
						},
						Jobs: corebattle.BattleJobs{JobID: "job-1"},
						Hit:  95, Tension: 1,
					},
					makeEnemy("foe-a", "SlimeA", 1),
					makeEnemy("foe-b", "SlimeB", 500),
					makeEnemy("foe-c", "SlimeC", 500),
				},
			},
		}}
		settled := false
		room := cursorCombatRoom{combat: RoomCombat{
			Settle: func() (bool, error) {
				settled = true
				return false, nil
			},
		}}
		svc := &Service[testRun, *testRun]{cfg: Config[testRun]{ObserveRoom: ObserveNothing[testRun],
			Common: Common{
				Jobs: cursorJobProvider{}, Blessings: unadorned{}, Appearances: unadorned{},
				Clock: fixedClock{now: now},
				RNG:   &fixedRNG{value: 0.5},
			},
			Kind:       "normal",
			Room:       room,
			CombatRoom: room,
		}}
		requester := &corecharacter.Character{ID: "player", PlayerID: "owner", Name: "Alice", JobID: "job-1", Level: 20, Stats: corecharacter.Stats{MaxHP: 500}}
		cmd := Command{RunID: run.ID, PlayerID: "owner", ActorID: "player", Action: "attack", TargetID: "foe-a"}

		fx, err := svc.execute(context.Background(), run, cmd, requester, &corebattle.JobAssets{RequesterID: cmd.ActorID})
		if err != nil {
			t.Fatalf("execute failed: %v", err)
		}
		if fx.Responder != "SlimeB" {
			t.Fatalf("Responder = %q, want SlimeB", fx.Responder)
		}
		if !settled {
			t.Fatal("Settle was not called")
		}
		if !slices.Equal(run.Enemies, []string{"foe-b", "foe-c", "foe-a"}) {
			t.Fatalf("pre-prune Enemies = %v, want [foe-b foe-c foe-a]", run.Enemies)
		}

		run.PruneFallenNPCs("player")
		if !slices.Equal(run.Enemies, []string{"foe-b", "foe-c"}) {
			t.Fatalf("post-prune Enemies = %v, want [foe-b foe-c]", run.Enemies)
		}
		if run.Actor("foe-a") != nil {
			t.Fatal("fallen foe-a survived PruneFallenNPCs")
		}
		if _, ok := run.LastActions["foe-a"]; ok {
			t.Fatal("fallen foe-a timestamp survived PruneFallenNPCs")
		}
		if !run.LastActions["foe-b"].Equal(now) {
			t.Fatalf("foe-b LastActions = %v, want %v", run.LastActions["foe-b"], now)
		}
		if !run.LivingEnemies() {
			t.Fatal("LivingEnemies() = false with [foe-b foe-c] alive")
		}
	})

	t.Run("sole fallen enemy settles defeat and prunes cleanly", func(t *testing.T) {
		run := &testRun{State: State{
			ID:        "run-sole-defeat",
			Kind:      "normal",
			Round:     1,
			Admission: Admission{Name: "冒険", Speed: 10},
			LeaderID:  "player",
			Roster:    []string{"player"},
			Enemies:   []string{"foe-a"},
			LastActions: map[string]time.Time{
				"player": now.Add(-20 * time.Second),
				"foe-a":  now.Add(-20 * time.Second),
			},
			Recipients: map[string]Recipient{
				"player": {PlayerID: "owner"},
			},
			Battle: corebattle.LifetimeState{
				Actors: []corebattle.LifetimeActor{
					{
						Participant: corebattle.Participant{
							ID: "player", Name: "Alice", TeamID: "party",
							HP: 500, MaxHP: 500, Attack: 300, Defense: 50, Agility: 50,
							Gear: &corebattle.BattleGearStats{},
						},
						Jobs: corebattle.BattleJobs{JobID: "job-1"},
						Hit:  95, Tension: 1,
					},
					makeEnemy("foe-a", "SlimeA", 1),
				},
			},
		}}
		settled := false
		room := cursorCombatRoom{combat: RoomCombat{
			Settle: func() (bool, error) {
				settled = true
				return false, nil
			},
		}}
		svc := &Service[testRun, *testRun]{cfg: Config[testRun]{ObserveRoom: ObserveNothing[testRun],
			Common: Common{
				Jobs: cursorJobProvider{}, Blessings: unadorned{}, Appearances: unadorned{},
				Clock: fixedClock{now: now},
				RNG:   &fixedRNG{value: 0.5},
			},
			Kind:       "normal",
			Room:       room,
			CombatRoom: room,
		}}
		requester := &corecharacter.Character{ID: "player", PlayerID: "owner", Name: "Alice", JobID: "job-1", Level: 20, Stats: corecharacter.Stats{MaxHP: 500}}
		cmd := Command{RunID: run.ID, PlayerID: "owner", ActorID: "player", Action: "attack", TargetID: "foe-a"}

		fx, err := svc.execute(context.Background(), run, cmd, requester, &corebattle.JobAssets{RequesterID: cmd.ActorID})
		if err != nil {
			t.Fatalf("execute failed: %v", err)
		}
		if fx.Responder != "" {
			t.Fatalf("Responder = %q, want empty", fx.Responder)
		}
		if !settled {
			t.Fatal("settled = false after sole enemy fell")
		}
		if run.LivingEnemies() {
			t.Fatal("LivingEnemies() = true after sole enemy fell")
		}
		run.PruneFallenNPCs("player")
		if len(run.Enemies) != 0 || run.Actor("foe-a") != nil {
			t.Fatalf("post-prune state not empty: enemies=%v actor=%v", run.Enemies, run.Actor("foe-a"))
		}
	})
}
