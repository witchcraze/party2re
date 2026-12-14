package runhost

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

func ordinaryTestOperation(t *testing.T, r *State, ctx OperationContext, cmd Command) (*corebattle.PlayerOperation, error) {
	t.Helper()
	ops, err := r.operations(cmd, ctx, nil)
	if err != nil {
		return nil, err
	}
	parsed, err := ops.parse(cmd)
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

	result, err := applyOrdinaryTestAction(t, r, ctx, Command{ActorID: "d", Input: "＠まえ"}, rng)
	if err != nil || !result.Accepted || !result.ResponseReached || r.Battle.SkillBans["unrelated"] != 1 {
		t.Fatalf("formation did not reach the ordinary tail: %+v %v", result, err)
	}
	if !slices.Equal(r.Roster, []string{"d", "a", "b"}) || !slices.Equal(r.Enemies, []string{"fallen", "e", "c"}) || r.NextNPC(now) != "c" {
		t.Fatalf("first formation: party %v enemies %v next %s", r.Roster, r.Enemies, r.NextNPC(now))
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
	if !slices.Equal(loaded.Enemies, []string{"e", "c", "fallen"}) || loaded.NextNPC(now.Add(10*time.Second)) != "e" {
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
			cmd := Command{ActorID: "a", Input: "＠サバイバル>Bob"}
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

func TestOrdinarySeparatorIsHiddenButRunsTheTail(t *testing.T) {
	r, ctx := operationFixture()
	a := r.Actor("a")
	a.Jobs.OldJobID, a.Jobs.OldSP, a.CMPNeedCharge = "job-01", 1, 3
	a.Custom = &corebattle.CustomLoadout{Name: "br", Gems: [3]string{"missing"}}
	a.Temporary = corebattle.TemporaryDefense
	cmd := Command{ActorID: "a", Input: "＠br"}
	choices, err := r.DiscoverOperations(cmd, ctx, nil)
	if err != nil || slices.ContainsFunc(choices, func(c OperationChoice) bool { return c.Action == "br" || c.Action == "custom" }) {
		t.Fatalf("separator is visible: %+v %v", choices, err)
	}
	comment, err := r.parseOperation(Command{ActorID: "a", Input: "＠unknown"}, ctx, nil)
	if err != nil || comment.Kind != OperationComment {
		t.Fatalf("unknown command: %+v %v", comment, err)
	}
	result, err := applyOrdinaryTestAction(t, r, ctx, cmd, &fixedRNG{value: .5})
	if err != nil || !result.Accepted || !result.NormalAction || !result.ResponseReached || r.Actor("a").Temporary != "" || r.Actor("a").CMPCharge != 1 {
		t.Fatalf("separator did not reach the ordinary tail: %+v %v", result, err)
	}
	a = r.Actor("a")
	a.Abilities = []string{"cursed"}
	comment, err = r.parseOperation(cmd, ctx, nil)
	if err != nil || comment.Kind != OperationComment {
		t.Fatalf("unlisted separator: %+v %v", comment, err)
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
func (r *fixedRNG) IntN(n int) int   { return r.Intn(n) }
