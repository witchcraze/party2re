package skill

import (
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

func summonAppearanceFixture() (corebattle.LifetimeState, corebattle.RosterContext, BattleDefinitions) {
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
	var d BattleDefinitions
	return s, c, d
}

func TestSummonAppearanceGemBindingsAndGates(t *testing.T) {
	s, c, d := summonAppearanceFixture()
	d.RegisterSummonAppearanceGems(&c)
	if len(d.Invocations.Entries) != 1 {
		t.Fatal(d.Invocations)
	}
	f := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{"enemy", "tail"}}
	id := "gem_summon_sky"
	def := d.Invocations.Entries[id]
	if def.Validate == nil || def.Execute == nil {
		t.Fatal(id, "missing binding")
	}
	if _, err := d.InvocationAction(&s, &f, []string{id}, noArithmeticDraws{t}); err != nil {
		t.Fatal(id, err)
	}
	var empty BattleDefinitions
	empty.RegisterSummonAppearanceGems(nil)
	if _, err := empty.InvocationAction(&s, &f, []string{id}, noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrInternal) {
		t.Fatal(id, err)
	}
	for _, id := range []string{"gem-100-appearance", "gem-101", "gem-102", "gem-104"} {
		if _, err := d.InvocationAction(&s, &f, []string{id}, noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrInternal) {
			t.Fatal(id, err)
		}
	}
	if c.DamageCalls != 0 {
		t.Fatal("discovery changed counters")
	}
}

func TestSummonGemBeforeRegisteredTargetHelper(t *testing.T) {
	s, c, d := summonAppearanceFixture()
	c.EnemyPool[0].Tension = 5
	d.RegisterSummonAppearanceGems(&c)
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
	s, c, d := summonAppearanceFixture()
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
	d.RegisterSummonAppearanceGems(&c)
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
		if !errors.Is(err, corebattle.ErrInternal) || string(before) != string(after) || len(c.EnemyIDs) != 1 || c.DamageCalls != 0 || len(f.EnemyIDs) != 1 {
			t.Fatal(discovery, err, s, c, f)
		}
	}
}
