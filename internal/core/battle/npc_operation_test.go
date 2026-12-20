package battle

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestNPCResponseCureSkipsActionButReachesFieldAndItemTails(t *testing.T) {
	s, c := equipmentTailFixture(true, 1)
	a := s.actor("self")
	a.Status, a.ItemDefinitionIDs = StatusSleep, []string{"item-202"}
	s.Fields.Default = "burn"
	var err error
	c.Snapshot, err = s.CaptureEquipmentTail(c.TargetContext)
	if err != nil {
		t.Fatal(err)
	}
	rng := &targetRNG{t: t, draws: []float64{0, 0, 0}}
	decision, err := s.BeginNPCAction(&c, rng)
	if err != nil || decision.NormalAction || a.Status != "" {
		t.Fatal(decision, a, err)
	}
	if n := s.TakeNarration(); !reflect.DeepEqual(n, []Narration{{Kind: NarrateWoke, Target: "self"}}) {
		t.Fatal(n)
	}
	// Reload after the cure-only branch; no normal callback, poison or regen ran.
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var loaded LifetimeState
	if err := json.Unmarshal(data, &loaded); err != nil {
		t.Fatal(err)
	}
	field := &NamedFieldContext{DamageContext: c.DamageContext, Death: &DefeatContext{}}
	want := TargetCursor{Source: "item159", ActorID: "enemy"}
	c.Cursor = want
	c.Defeat = &DefeatContext{}
	if err := loaded.FinishNPCTails(&c, field, NamedFieldTail{Before: "burn"}, rng); err != nil {
		t.Fatal(err)
	}
	if loaded.actor("self").HP != 28 || loaded.Fields.Current() != "burn" {
		t.Fatal(loaded)
	}
	if field.Cursor != want || field.Death.Cursor != want || c.Cursor != want || c.Defeat.Cursor != want {
		t.Fatal(field.Cursor, field.Death.Cursor, c.Cursor, c.Defeat.Cursor)
	}
	rng.done()
}

func TestNPCNormalBlockPoisonAndRegenerationOrder(t *testing.T) {
	for _, row := range []struct {
		status string
		want   int
		draws  []float64
	}{{StatusPoison, 810, []float64{0, .9}}, {StatusDeadlyPoison, 850, []float64{0}}, {StatusVirulentPoison, 850, []float64{0}}} {
		s, c := equipmentTailFixture(true, 1)
		a := s.actor("self")
		a.MaxHP, a.HP = 900, 850
		a.Status, a.Temporary = StatusEffect(row.status), TemporaryRegeneration
		rng := &targetRNG{t: t, draws: row.draws}
		if err := s.FinishNPCNormalAction(&c, rng); err != nil || a.HP != row.want {
			t.Fatal(row, a, err)
		}
		want := []NarrationKind{NarrateStatusDamage, NarrateHealed}
		if row.status == StatusPoison {
			want = []NarrationKind{NarrateHealed, NarrateStatusDamage}
		}
		wantKinds(t, s.TakeNarration(), want...)
		rng.done()
	}
	// Ordinary NPCs never run the player's other-ally virulent-poison pass.
	s, c := equipmentTailFixture(true, 2)
	s.actor("ally-1").Status = StatusVirulentPoison
	if err := s.FinishNPCNormalAction(&c, &targetRNG{t: t}); err != nil || s.actor("ally-1").HP != 100 {
		t.Fatal(s, err)
	}
}

func TestNPCActualConfusionAndPurificationBoundaries(t *testing.T) {
	s, c := equipmentTailFixture(true, 1)
	a := s.actor("self")
	a.Status = StatusConfusion
	rng := &targetRNG{t: t, draws: []float64{.25, .9}}
	d, err := s.BeginNPCAction(&c, rng)
	if err != nil || !d.NormalAction || a.Status != "" {
		t.Fatal(d, a, err)
	}
	rng.done()
	player := *a
	player.Status = StatusConfusion
	if _, err := player.CheckIncapacitation(IncapacitationContext{}, &targetRNG{t: t, draws: []float64{.25}}); err != nil || player.Status == "" {
		t.Fatal(player, err)
	}
	a.Status, a.Extended, a.ExtendedTurns = StatusSleep, ExtendedPurification, 1
	rng = &targetRNG{t: t, draws: []float64{.9}}
	d, err = s.BeginNPCAction(&c, rng)
	if err != nil || !d.NormalAction || a.Status != "" {
		t.Fatal(d, a, err)
	}
	field := &NamedFieldContext{DamageContext: c.DamageContext}
	if err := s.FinishNPCTails(&c, field, NamedFieldTail{}, rng); err != nil || a.Extended != "" || a.ExtendedTurns != 0 {
		t.Fatal(a, err)
	}
	rng.done()
}

func TestOrdinarySpecialBossFieldCapsAndResetExcludesDefault(t *testing.T) {
	s, c := equipmentTailFixture(false, 2)
	for i := 0; i < 2; i++ {
		a := &s.Actors[i]
		a.MaxHP, a.MaxMP = 3000, 4000
		a.HP, a.MP = 2100, 2200
		a.BaseStats = BattleBaseStats{600, 700, 800}
		a.OverLevel = i == 1
		a.Status, a.Temporary, a.Extended = StatusPoison, TemporaryRegeneration, ExtendedBow
		a.Tension = 8
	}
	reset := &EquipmentResetContext{TargetContext: c.TargetContext}
	if err := s.ApplySpecialBossField(reset, &targetRNG{t: t}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		a := s.Actors[i]
		rate := i + 1
		if a.MaxHP != 999*rate || a.MaxMP != 999*rate || a.Attack != 255*rate || a.Defense != 255*rate || a.Agility != 255*rate || a.Status != "" || a.Extended != "" || a.Temporary != "" || a.Tension != 1 || a.HP != 2100 || a.MP != 2200 {
			t.Fatal(a)
		}
	}
	if !s.SpecialBossField || s.Fields.Default != "" || s.actor("enemy").MaxHP != 1000 {
		t.Fatal("ordinary marker incorrectly became an EX default field or capped NPCs")
	}
	// An unsupported reset must reject before applying any cap or marker.
	s, c = equipmentTailFixture(false, 1)
	s.actor("self").Gear.AccessoryID = "item-110"
	before := s.callbackCopy()
	if err := s.ApplySpecialBossField(&EquipmentResetContext{TargetContext: c.TargetContext}, &targetRNG{t: t}); !errors.Is(err, ErrUnsupportedEffect) || !reflect.DeepEqual(s, before) {
		t.Fatal(s, err)
	}
}

func TestNPCPoisonGatesPrecedeMutation(t *testing.T) {
	s, c := equipmentTailFixture(true, 1)
	a := s.actor("self")
	a.Status, a.HP = StatusPoison, 10
	before := s.callbackCopy()
	rng := &targetRNG{t: t}
	if err := s.FinishNPCNormalAction(&c, rng); !errors.Is(err, ErrUnsupportedEffect) || !reflect.DeepEqual(s, before) {
		t.Fatal(s, err)
	}
	a.Status = StatusKinju
	before = s.callbackCopy()
	if _, err := s.BeginNPCAction(&c, rng); !errors.Is(err, ErrUnsupportedEffect) || !reflect.DeepEqual(s, before) {
		t.Fatal(s, err)
	}
	rng.done()
}

func TestNPCActionPlanSelectChoiceBounds(t *testing.T) {
	if _, err := (NPCActionPlan{}).SelectChoice(nil); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("nil rng err=%v, want %v", err, ErrInvalidRequest)
	}
	if _, err := (NPCActionPlan{}).SelectChoice(&targetRNG{t: t}); !errors.Is(err, ErrUnsupportedEffect) {
		t.Fatalf("empty choices err=%v, want %v", err, ErrUnsupportedEffect)
	}
	plan := NPCActionPlan{Choices: []NPCChoice{
		{CallbackBinding: CallbackBinding{CallbackEntry: CallbackEntry{ID: "first"}}},
		{CallbackBinding: CallbackBinding{CallbackEntry: CallbackEntry{ID: "second"}}},
		{CallbackBinding: CallbackBinding{CallbackEntry: CallbackEntry{ID: "third"}}},
	}}
	for _, tc := range []struct {
		draw float64
		want string
	}{
		{-0.5, "first"},
		{0.0, "first"},
		{0.5, "second"},
		{0.999, "third"},
		{1.0, "third"},
	} {
		rng := &targetRNG{t: t, draws: []float64{tc.draw}}
		got, err := plan.SelectChoice(rng)
		if err != nil || got.ID != tc.want {
			t.Fatalf("draw=%v: got=%+v want=%q err=%v", tc.draw, got, tc.want, err)
		}
		rng.done()
	}
}

func TestNPCLoadoutNegativeCostsRejectedAndClamped(t *testing.T) {
	if got := CustomGemCost([3]string{"g1", "g2"}, [3]int{-20, 10}); got != 11 {
		t.Fatalf("CustomGemCost clamped=%d, want 11", got)
	}
	if got := CustomGemCost([3]string{"g1"}, [3]int{-5}); got != 0 {
		t.Fatalf("CustomGemCost single negative=%d, want 0", got)
	}
	for _, loadout := range []*NPCLoadout{
		{CustomName: "neg-custom", CustomCost: -1},
		{CustomName: "neg-gem", GemCosts: [3]int{0, -5, 0}},
	} {
		s, c := equipmentTailFixture(true, 1)
		s.actor("self").NPCLoadout = loadout
		before := s.callbackCopy()
		rng := &targetRNG{t: t}
		if _, err := s.BeginNPCAction(&c, rng); !errors.Is(err, ErrInvalidParticipant) || !reflect.DeepEqual(s, before) {
			t.Fatalf("loadout=%+v: err=%v state=%+v", loadout, err, s)
		}
		rng.done()
	}
	actor := LifetimeActor{Participant: Participant{CMP: 10}, NPCLoadout: &NPCLoadout{CustomCost: -25}}
	NPCChoice{Custom: true, ChargeCustom: true}.charge(&actor)
	if actor.CMP != 10 {
		t.Fatalf("charge with negative CustomCost mutated CMP: %d", actor.CMP)
	}
}

func TestNPCOperationCarriesDefeatCursor(t *testing.T) {
	for _, tc := range []struct {
		curse  int
		poison bool
	}{{}, {curse: 1}, {poison: true}} {
		s, c := equipmentTailFixture(true, 1)
		a := s.actor("self")
		a.Curse = tc.curse
		if tc.poison {
			a.Status = StatusPoison
			a.Gear.AccessoryID = "item-159"
			a.ItemDefinitionIDs = []string{"item-159"}
		}
		c.GuaranteedHit = true
		enemy := s.actor("enemy")
		enemy.HP = 1
		enemy.Gear.AccessoryID = "item-159"
		enemy.ItemDefinitionIDs = []string{"item-159"}
		if tc.curse > 0 {
			other := enemy.Clone()
			other.ID, other.HP = "other", 9999
			other.MaxHP = other.HP
			s.Actors = append(s.Actors, other)
			c.EnemyIDs = append(c.EnemyIDs, other.ID)
		}
		op := NPCOperation{Damage: c.DamageContext, Defeat: &DefeatContext{}}
		op.Field.Death = op.Defeat
		var frame *CallbackContext
		var before TargetCursor
		prepare := func(_ *LifetimeState, f *CallbackContext) (NPCActionPlan, error) {
			frame, before = f, f.Damage.Cursor
			return NPCActionPlan{Choices: []NPCChoice{{CallbackBinding: CallbackBinding{CallbackEntry: CallbackEntry{ID: "npc-normal-attack"}}}}}, nil
		}
		res, err := s.ApplyNPCOperation(op, nil, prepare, &playerOperationRNG{})
		if err != nil || !res.NormalAction || s.actor("enemy").HP > 0 {
			t.Fatalf("case=%+v result=%+v err=%v", tc, res, err)
		}
		want := TargetCursor{Source: "item159", ActorID: "enemy"}
		final := want
		if tc.poison {
			final.ActorID = "self"
		}
		if (tc.curse > 0 && before != want) || frame.Damage.Cursor != want || frame.Defeat.Cursor != final || op.Defeat.Cursor != (TargetCursor{}) {
			t.Fatalf("case=%+v before=%+v damage=%+v defeat=%+v caller=%+v", tc, before, frame.Damage.Cursor, frame.Defeat.Cursor, op.Defeat.Cursor)
		}
	}
}
