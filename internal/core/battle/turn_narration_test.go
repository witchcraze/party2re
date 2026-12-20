package battle

import (
	"reflect"
	"slices"
	"testing"
)

// Turn-start status handling narrates its cure or block (_battle.cgi:678–739,
// _skill.cgi state_ability_exe).
func TestIncapacitationNarratesStatusHandling(t *testing.T) {
	for _, tc := range []struct {
		name      string
		status    string
		items     []string
		abilities []string
		draws     []float64
		normal    bool
		want      []NarrationKind
	}{
		{"sealed", StatusDofuu, nil, nil, nil, false, []NarrationKind{NarrateImmobile}},
		{"paralysis cured", StatusParalyze, nil, nil, []float64{0}, false, []NarrationKind{NarrateParalysisCured}},
		{"paralysed", StatusParalyze, nil, nil, []float64{.5}, false, []NarrationKind{NarrateParalyzed}},
		{"woke", StatusSleep, nil, nil, []float64{0}, false, []NarrationKind{NarrateWoke}},
		{"asleep", StatusSleep, nil, nil, []float64{.5}, false, []NarrationKind{NarrateAsleep}},
		{"chain freed", StatusSabaku, nil, nil, []float64{0, 0}, false, []NarrationKind{NarrateImmobile, NarrateChainFreed}},
		{"chained", StatusSabaku, nil, nil, []float64{0, .9}, false, []NarrationKind{NarrateImmobile}},
		{"chain acts", StatusSabaku, nil, nil, []float64{.5}, true, nil},
		{"confusion cured", StatusConfusion, nil, nil, []float64{0}, true, []NarrationKind{NarrateConfusionCured}},
		{"confused", StatusConfusion, nil, nil, []float64{.5}, true, []NarrationKind{NarrateConfused}},
		{"curse", StatusKinju, nil, nil, []float64{0}, false, []NarrationKind{NarrateStatusDamage, NarrateFell}},
		{"accessory cure", StatusParalyze, []string{"item-246"}, nil, []float64{0}, true, []NarrationKind{NarrateStatusCured}},
		{"ability cure", StatusSleep, nil, []string{"sleep1"}, []float64{0}, true, []NarrationKind{NarrateStatusCured}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := LifetimeActor{Participant: Participant{ID: "a", HP: 5, MaxHP: 100, Status: StatusEffect(tc.status), ItemDefinitionIDs: tc.items, Abilities: tc.abilities}}
			rng := &targetRNG{t: t, draws: tc.draws}
			d, err := a.CheckPlayerIncapacitation(rng)
			if err != nil || d.NormalAction != tc.normal {
				t.Fatal(d, err)
			}
			if got := kinds(d.Narration); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("narration %v, want %v", got, tc.want)
			}
			for _, n := range d.Narration {
				if n.Target != "a" {
					t.Fatal(n)
				}
			}
			if len(d.Narration) > 0 && d.Narration[0].Kind == NarrateStatusCured && d.Narration[0].Status != tc.status {
				t.Fatal(d.Narration)
			}
			if tc.status == StatusKinju && (!d.NeedsDefeat || d.Narration[0].Amount != 10 || d.Narration[0].Status != StatusKinju) {
				t.Fatal(d)
			}
			rng.done()
		})
	}
}

// The normal-action block narrates in source order: allies' virulent poison,
// each death defeated before the next tick, the actor's own poison, then
// regeneration; the field expires before CMP recovers (_battle.cgi:792–913,1039–1050).
func TestPlayerOperationNarratesTurnEndInSourceOrder(t *testing.T) {
	s, op, _ := playerOperationFixture()
	s.Actors = append(s.Actors, LifetimeActor{Participant: Participant{ID: "c", TeamID: "p", HP: 100, MaxHP: 100, Status: StatusVirulentPoison, Gear: &BattleGearStats{}}, Tension: 1, Hit: 95})
	op.Tail.PartyIDs = []string{"a", "b", "c"}
	op.Tail.DefeatContext.PartyIDs = op.Tail.PartyIDs
	a, b := &s.Actors[0], &s.Actors[1]
	a.Status, a.Temporary, a.CMPCharge = StatusDeadlyPoison, TemporaryRegeneration, 3
	b.HP, b.Status = 5, StatusVirulentPoison
	s.Fields.Turns = 1
	if _, err := s.ApplyPlayerOperation(op, &playerOperationRNG{}); err != nil {
		t.Fatal(err)
	}
	var got []Narration
	for _, n := range s.TakeNarration() {
		if slices.Contains([]NarrationKind{NarrateStatusDamage, NarrateFell, NarrateHealed, NarrateFieldExpired}, n.Kind) {
			got = append(got, n)
		}
	}
	want := []Narration{
		{Kind: NarrateStatusDamage, Target: "b", Status: StatusVirulentPoison, Amount: 10},
		{Kind: NarrateFell, Target: "b"},
		{Kind: NarrateStatusDamage, Target: "c", Status: StatusVirulentPoison, Amount: 10},
		{Kind: NarrateStatusDamage, Target: "a", Status: StatusDeadlyPoison, Amount: 10},
		{Kind: NarrateHealed, Target: "a", Stat: StatHP, Amount: 19},
		{Kind: NarrateFieldExpired, Field: "darkness"},
		{Kind: NarrateHealed, Target: "a", Stat: StatCMP, Amount: 20},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("narration\n%+v\nwant\n%+v", got, want)
	}
}

func TestPartyPoisonDefeatsEachDeathBeforeTheNextTick(t *testing.T) {
	s := LifetimeState{Actors: []LifetimeActor{
		{Participant: Participant{ID: "a", HP: 100, MaxHP: 100}},
		{Participant: Participant{ID: "b", HP: 5, MaxHP: 100, Status: StatusVirulentPoison}},
		{Participant: Participant{ID: "c", HP: 50, MaxHP: 100, Status: StatusVirulentPoison}},
	}}
	defeat := func(id string) error {
		s.Narrate(Narration{Kind: NarrateDefeated, Target: id})
		return nil
	}
	if err := s.ApplyPartyPoison("a", []string{"a", "b", "c"}, defeat, fixedFloatRNG{.9}); err != nil {
		t.Fatal(err)
	}
	wantKinds(t, s.TakeNarration(), NarrateStatusDamage, NarrateFell, NarrateDefeated, NarrateStatusDamage)
}

func TestPoisonCureAndBlockedFieldTicks(t *testing.T) {
	a := LifetimeActor{Participant: Participant{ID: "a", HP: 50, MaxHP: 100, Status: StatusPoison}}
	d, err := a.ApplyPoison(fixedFloatRNG{0})
	if err != nil || d.NeedsDefeat {
		t.Fatal(d, err)
	}
	wantKinds(t, d.Narration, NarrateStatusDamage, NarratePoisonCured)

	f := LifetimeFields{AntiTurns: 2}
	if n := f.FinishOperation(true, false); n != nil {
		t.Fatal(n)
	}
	if n := f.FinishOperation(true, false); !reflect.DeepEqual(n, []Narration{{Kind: NarrateAntiFieldEnded}}) {
		t.Fatal(n)
	}
	f = LifetimeFields{Temporary: "burn", Turns: 1}
	if n := f.FinishOperation(true, true); n != nil || f.Temporary != "burn" {
		t.Fatal("suppression keeps the field", n)
	}
	if n := f.FinishOperation(false, false); n != nil || f.Temporary != "burn" {
		t.Fatal("no enemies keeps the field", n)
	}
}

func TestBurnFieldNarratesDamageThenEachBurntEffect(t *testing.T) {
	s := LifetimeState{Actors: []LifetimeActor{{Participant: Participant{ID: "a", HP: 50, MaxHP: 100, Status: StatusPoison},
		Temporary: TemporaryDefense, Extended: ExtendedCrown, ExtendedTurns: 2}}, Fields: LifetimeFields{Temporary: "burn", Turns: 3}}
	s.applyBurnField("a", NamedFieldTail{Before: "burn", ResponseEnabled: true})
	want := []Narration{
		{Kind: NarrateDamage, Target: "a", Amount: 10},
		{Kind: NarrateBurntOut, Target: "a", Status: string(TemporaryDefense)},
		{Kind: NarrateBurntOut, Target: "a", Status: StatusPoison},
		{Kind: NarrateBurntOut, Target: "a", Status: string(ExtendedCrown)},
	}
	if got := s.TakeNarration(); !reflect.DeepEqual(got, want) {
		t.Fatalf("narration %+v", got)
	}
}

func TestEquipmentTailsNarrate(t *testing.T) {
	for _, npc := range []bool{false, true} {
		s, c := equipmentTailFixture(npc, 3)
		a := s.actor("self")
		a.ItemDefinitionIDs, a.Temporary = []string{"item-164"}, TemporaryCovering
		if err := s.ApplyEquipmentTail(&c, "item-164-operation-tail", &targetRNG{t: t, draws: []float64{.9}}); err != nil {
			t.Fatal(err)
		}
		want := Narration{Kind: NarrateAbsorbed, Target: "self", Status: string(TemporaryCovering), Item: "item-164"}
		if npc {
			want.Item = "" // the host names the requester's accessory
		}
		if got := s.TakeNarration(); !reflect.DeepEqual(got, []Narration{want}) {
			t.Fatal(npc, got)
		}
	}
	s, c := equipmentTailFixture(false, 1)
	s.actor("self").ItemDefinitionIDs = []string{"item-246"}
	if err := s.ApplyEquipmentTail(&c, "item-246-combat-tail", &targetRNG{t: t, draws: []float64{0}}); err != nil {
		t.Fatal(err)
	}
	if got := s.TakeNarration(); !reflect.DeepEqual(got, []Narration{{Kind: NarrateBecame, Target: "self", Status: string(TemporaryReflectAttack)}}) {
		t.Fatal(got)
	}
	s, c = equipmentTailFixture(false, 3)
	s.actor("self").ItemDefinitionIDs = []string{"item-208"}
	if err := s.ApplyEquipmentTail(&c, "item-208-combat-tail", &targetRNG{t: t}); err != nil {
		t.Fatal(err)
	}
	if got := s.TakeNarration(); len(got) == 0 || got[0] != (Narration{Kind: NarrateItemActivated, Item: "item-208"}) {
		t.Fatal(got)
	}
}

func TestPlayerTailsNarrate(t *testing.T) {
	s, c := playerTailFixture()
	s.actor("self").ItemDefinitionIDs = []string{"item-183"}
	if err := s.ApplyPlayerTail(&c, "item-183-combat-tail", &targetRNG{t: t, draws: []float64{0}}); err != nil {
		t.Fatal(err)
	}
	gain := int(float64(s.actor("self").BaseStats.Agility) * .2)
	if got := s.TakeNarration(); !reflect.DeepEqual(got, []Narration{{Kind: NarrateStatUp, Target: "self", Stat: StatAgility, Amount: gain}}) {
		t.Fatal(got)
	}

	s, c = playerTailFixture()
	s.actor("self").ItemDefinitionIDs = []string{"item-194"}
	if err := s.ApplyPlayerTail(&c, "item-194-combat-tail", fixedFloatRNG{.9}); err != nil {
		t.Fatal(err)
	}
	if got := s.TakeNarration(); len(got) == 0 || got[0] != (Narration{Kind: NarrateItemRadiant, Target: "self", Item: "item-194"}) {
		t.Fatal(got)
	}

	s, c = playerTailFixture()
	a := s.actor("self")
	a.Extended, a.ExtendedTurns, a.BaseStats.Attack = ExtendedFrenzy, 2, 100
	if err := s.ApplyPlayerTail(&c, "frenzy-tail", &targetRNG{t: t, draws: []float64{.4, 0}}); err != nil {
		t.Fatal(err)
	}
	got := s.TakeNarration()
	if len(got) < 3 || got[0] != (Narration{Kind: NarrateStatUp, Target: "self", Stat: StatAttack, Amount: 60}) ||
		got[1] != (Narration{Kind: NarrateFrenzyStrike, Target: "self"}) || got[2].Kind != NarrateDamage {
		t.Fatal(got)
	}
}

// Regeneration picks its formula by max HP, then draws once (_battle.cgi:823–828).
func TestRegenerationDrawsOnce(t *testing.T) {
	for _, tc := range []struct{ maxHP, want int }{{100, 15}, {2000, 50}} {
		s := LifetimeState{Actors: []LifetimeActor{{Participant: Participant{ID: "a", HP: 1, MaxHP: tc.maxHP}, Temporary: TemporaryRegeneration}}}
		rng := &targetRNG{t: t, draws: []float64{.5}}
		s.regenerate("a", rng)
		rng.done()
		if got := s.TakeNarration(); !reflect.DeepEqual(got, []Narration{{Kind: NarrateHealed, Target: "a", Stat: StatHP, Amount: tc.want}}) || s.Actors[0].HP != 1+tc.want {
			t.Fatal(tc.maxHP, got, s.Actors[0].HP)
		}
	}
}
