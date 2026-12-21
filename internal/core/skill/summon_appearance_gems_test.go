package skill

import (
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

func summonAppearanceFixture() (corebattle.LifetimeState, corebattle.RosterContext, corebattle.TransformationContext, BattleDefinitions) {
	s, c, _ := rosterRegistryFixture()
	weapon, sp := 12, 17
	c.EnemyPool = []corebattle.LifetimeActor{{Participant: corebattle.Participant{
		ID: "species", Name: "creature", HP: 101, MP: 51, Attack: 41, Defense: 31, Agility: 21, CMP: 11,
		MaxHP: 777, MaxMP: 888, MaxCMP: 999, BaseStats: corebattle.BattleBaseStats{Attack: 222},
		Gear:      &corebattle.BattleGearStats{WeaponAttack: &weapon},
		Abilities: []string{"source"}, ItemDefinitionIDs: []string{"item-1"},
		Status: corebattle.StatusPoison, ExperienceReward: 11, GoldReward: 7,
	}, EncounterIdentity: "species", Jobs: corebattle.BattleJobs{JobID: "job-2", SP: 13, OldJobID: "job-3", OldSP: 9}, JobHistory: map[string]*int{"job-7": &sp},
		NPCLoadout: &corebattle.NPCLoadout{CustomName: "custom", CustomCost: 47, Gems: [3]string{"unresolved"}},
		Extended:   corebattle.ExtendedFlame, ExtendedTurns: 4, CrystalReward: 3}}
	c.AppearancePositions = []int{0}
	c.Hard = true
	tc := corebattle.TransformationContext{EffectContext: c.EffectContext}
	tc.MonsterForms[107] = "monster-108"
	var d BattleDefinitions
	return s, c, tc, d
}

func TestSummonAppearanceGemBindingsAndGates(t *testing.T) {
	s, c, tc, d := summonAppearanceFixture()
	d.RegisterSummonAppearanceGems(&c, &tc)
	if len(d.Invocations.Entries) != 2 || !d.RosterSkills["gem_summon_sky"] {
		t.Fatal(d.Invocations, d.RosterSkills)
	}
	f := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{"enemy", "tail"}}
	for _, id := range []string{"gem_summon_sky", "gem-100-appearance"} {
		def := d.Invocations.Entries[id]
		if def.Validate == nil || def.Execute == nil {
			t.Fatal(id, "missing binding")
		}
		if _, err := d.InvocationAction(&s, &f, []string{id}, noArithmeticDraws{t}); err != nil {
			t.Fatal(id, err)
		}
		var empty BattleDefinitions
		empty.RegisterSummonAppearanceGems(nil, nil)
		if _, err := empty.InvocationAction(&s, &f, []string{id}, noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
			t.Fatal(id, err)
		}
	}
	for _, id := range []string{"gem-101", "gem-102", "gem-104"} {
		if _, err := d.InvocationAction(&s, &f, []string{id}, noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
			t.Fatal(id, err)
		}
	}
	if c.DamageCalls != 0 {
		t.Fatal("discovery changed counters")
	}
}

func TestSummonGemBeforeRegisteredTargetHelper(t *testing.T) {
	s, c, tc, d := summonAppearanceFixture()
	c.EnemyPool[0].Tension = 5
	d.RegisterSummonAppearanceGems(&c, &tc)
	d.RegisterRecoveryStatGems(&c.EffectContext)
	f := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{"self", "tail"}}
	ops, err := d.InvocationAction(&s, &f, []string{"gem_summon_sky", "gem_calm_orb"}, noArithmeticDraws{t})
	if err != nil || len(s.Actors) != 2 || c.DamageCalls != 0 {
		t.Fatal("discovery", err, s, c)
	}
	// Suffix I, pool0, enemy fallback chooses the newly added record.
	rng := &damageGemDraws{t: t, draws: []float64{0, 0, .99}}
	if err := s.ApplyInvocations(&f, d.Invocations, ops, rng); err != nil || rng.used != 3 {
		t.Fatal(err, rng)
	}
	a := s.Actors[2]
	if a.RosterIdentity != "species-I" || a.Tension != 1 || a.ID != "summoned-1" || s.RosterSequence != 1 || !reflect.DeepEqual(f.EnemyIDs, []string{"enemy", a.ID}) || !reflect.DeepEqual(f.Arguments, []string{"self", "tail"}) {
		t.Fatal(a, f)
	}
	// ff97fc5:_skill.cgi:9885–9906; hard truncation precedes party-size truncation.
	if [6]int{a.HP, a.MP, a.Attack, a.Defense, a.Agility, a.CMP} != [6]int{143, 72, 57, 43, 29, 15} || [3]int{a.MaxHP, a.MaxMP, a.MaxCMP} != [3]int{777, 888, 999} || a.BaseStats.Attack != 222 || a.BaseStats.Defense != 43 || a.Jobs.SP != 19 || a.Jobs.OldSP != 13 || a.OriginalJobs != a.Jobs || a.NPCLoadout.CustomCost != 47 || a.Status != corebattle.StatusPoison || a.ExtendedTurns != 4 || [3]int{a.ExperienceReward, a.GoldReward, a.CrystalReward} != [3]int{16, 10, 4} || a.Hit != 95 {
		t.Fatal(a)
	}
}

func TestSummonGemRejectsNewUnsupportedTargetAtomically(t *testing.T) {
	s, c, tc, d := summonAppearanceFixture()
	// An NPC adds to its own party. The new appearance opens a calling helper
	// whose requester-level prerequisite was unreachable in the original roster.
	c.ActorID = "enemy"
	c.PartyIDs, c.EnemyIDs = c.EnemyIDs, c.PartyIDs
	for i := 1; i < 4; i++ {
		a := c.EnemyPool[0]
		a.ID, a.EncounterIdentity = "species-"+strconv.Itoa(i), "species-"+strconv.Itoa(i)
		c.EnemyPool = append(c.EnemyPool, a)
	}
	c.EnemyPool[3].Icon = "assets/images/placeholders/battle/forms.svg#job-69-m"
	c.AppearancePositions = []int{0, 0, 3, 2, 1}
	c.RequesterLevel = nil
	d.RegisterSummonAppearanceGems(&c, &tc)
	d.RegisterCallingJobs(&c)
	f := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{"self"}}
	if _, err := d.InvocationAction(&s, &f, []string{"job-69-small"}, noArithmeticDraws{t}); err != nil {
		t.Fatal("negative fixture rejects before roster mutation", err)
	}
	before, _ := json.Marshal(s)
	for _, discovery := range []bool{true, false} {
		ops := []corebattle.CallbackInvocation{{Kind: "entry", EntryID: "gem_summon_sky"}, {Kind: "entry", EntryID: "job-69-small"}}
		var err error
		if discovery {
			// The summoned target exists only after execution, so discovery accepts.
			if _, err = d.InvocationAction(&s, &f, []string{"gem_summon_sky", "job-69-small"}, noArithmeticDraws{t}); err != nil {
				t.Fatal(err)
			}
			continue
		}
		// Suffix draw 0, then position draw .5 selects pool entry 3, whose calling
		// helper lacks requester level.
		err = s.ApplyInvocations(&f, d.Invocations, ops, &damageGemDraws{t: t, draws: []float64{0, .5}})
		after, _ := json.Marshal(s)
		if !errors.Is(err, corebattle.ErrUnsupportedEffect) || string(before) != string(after) || len(c.EnemyIDs) != 1 || c.DamageCalls != 0 || len(f.EnemyIDs) != 1 {
			t.Fatal(discovery, err, s, c, f)
		}
	}
}

func TestAppearanceGemAllPositionsChangeOnlyForm(t *testing.T) {
	s, c, tc, d := summonAppearanceFixture()
	f := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{"enemy", "tail"}}
	for i := range tc.MonsterForms {
		tc.MonsterForms[i] = "monster-" + strconv.Itoa(i)
	}
	tc.MonsterForms[53] = ""
	d.RegisterSummonAppearanceGems(&c, &tc)
	for position := range 108 {
		want := "mon_" + strconv.Itoa(position)
		if position == 53 {
			want = "assets/images/placeholders/battle/monster-default.svg"
		}
		// An independent form-only oracle protects every other state/context fact.
		expected := s
		expected.Actors = append([]corebattle.LifetimeActor(nil), s.Actors...)
		expected.Actors[0].Icon, expected.Actors[0].SpeciesID = want, tc.MonsterForms[position]
		frame := f
		rng := &damageGemDraws{t: t, draws: []float64{(float64(position) + .5) / 108}}
		if err := s.ApplyInvocations(&f, d.Invocations, []corebattle.CallbackInvocation{{Kind: "entry", EntryID: "gem-100-appearance"}}, rng); err != nil || rng.used != 1 || !samePersisted(s, expected) || !reflect.DeepEqual(f, frame) {
			t.Fatal(position, err, rng, s)
		}
	}
}

// The appearance gem turns a job appearance into a monster's, so a later
// calling-helper lookup no longer finds the transformed member.
func TestAppearanceGemBeforeRegisteredCallingHelper(t *testing.T) {
	for _, unsupported := range []bool{false, true} {
		s, c, tc, d := summonAppearanceFixture()
		s.Actors[0].Icon = "job_39_m"
		commander := s.Actors[0]
		commander.ID = "commander"
		s.Actors = append(s.Actors, commander)
		c.PartyIDs = []string{"commander", "self"}
		tc.TargetContext = c.TargetContext
		id := "job-59-defend"
		if unsupported {
			id, c.RequesterLevel = "job-69-small", nil
			s.Actors[0].Icon = "job_69_m"
		}
		d.RegisterSummonAppearanceGems(&c, &tc)
		d.RegisterCallingJobs(&c)
		helper := d.Invocations.Entries[id]
		// Synthetic operation-owner frame switch, with the real registered helper
		// supplying all lookup, validation and execution behavior under test.
		bridge := func(f *corebattle.CallbackContext) corebattle.CallbackContext {
			child := *f
			child.ActorID = "commander"
			return child
		}
		d.Invocations.Entries["helper-bridge"] = corebattle.CallbackDefinition{
			Validate: func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) error {
				child := bridge(f)
				return helper.Validate(s, &child)
			},
			Execute: func(s *corebattle.LifetimeState, f *corebattle.CallbackContext, rng random.Generator) error {
				child := bridge(f)
				return helper.Execute(s, &child, rng)
			},
		}
		f := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{"enemy", "tail"}}
		probe, pf := s, f
		probe.Actors = append([]corebattle.LifetimeActor(nil), s.Actors...)
		if ops, err := d.InvocationAction(&probe, &pf, []string{"helper-bridge"}, noArithmeticDraws{t}); unsupported != errors.Is(err, corebattle.ErrUnsupportedEffect) {
			t.Fatal("untransformed member must answer the helper lookup", unsupported, err)
		} else if !unsupported {
			if err := probe.ApplyInvocations(&pf, d.Invocations, ops, &damageGemDraws{t: t}); err != nil || probe.Actors[0].Temporary != corebattle.TemporaryDefense {
				t.Fatal("untransformed helper did not defend", err, probe)
			}
		}
		ops, err := d.InvocationAction(&s, &f, []string{"gem-100-appearance", "helper-bridge"}, noArithmeticDraws{t})
		if err != nil {
			t.Fatal(unsupported, err)
		}
		rng := &damageGemDraws{t: t, draws: []float64{.999}}
		if err := s.ApplyInvocations(&f, d.Invocations, ops, rng); err != nil || rng.used != 1 || s.Actors[0].Icon != "mon_108" || s.Actors[0].Temporary != "" || s.Actors[2].Temporary != "" || c.DamageCalls != 0 {
			t.Fatal("transformed member still answered the helper lookup", unsupported, err, s)
		}
	}
}
