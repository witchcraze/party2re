package battle

import (
	"errors"
	"testing"
)

func fortressHealingSequence(t *testing.T, unsupportedLast bool) (LifetimeState, NamedFieldContext, *targetRNG) {
	t.Helper()
	s := LifetimeState{}
	for _, id := range []string{"self", "ally", "first", "second", "last"} {
		a := LifetimeActor{Participant: Participant{ID: id, TeamID: "enemy", HP: 1, MaxHP: 1000, BaseStats: BattleBaseStats{Attack: 100}, Gear: &BattleGearStats{}}, Hit: 95, Tension: 1, NPC: true}
		if id == "self" || id == "ally" {
			a.TeamID, a.NPC = "party", false
		}
		if id == "first" || id == "second" {
			a.Gear.AccessoryID, a.ItemDefinitionIDs = "item-212", []string{"item-212"}
		}
		if id == "second" {
			a.MaxHP = 1
		}
		s.Actors = append(s.Actors, a)
	}
	target := TargetContext{ActorID: "self", PartyIDs: []string{"self", "ally"}, EnemyIDs: []string{"first", "second", "last"}}
	level := 70
	c := NamedFieldContext{DamageContext: DamageContext{EffectContext: EffectContext{TargetContext: target, RequesterLevel: &level}}, Death: nativeDefeatContext(target)}
	c.Death.RequesterLevel, c.Death.FieldAtLoad = &level, "fortress"
	if unsupportedLast {
		c.Death.Rewards.Validate = func(_ *LifetimeState, _ TargetContext, id string) error {
			if id == "last" {
				return ErrUnsupportedEffect
			}
			return nil
		}
	}
	// First212 kills ally, whose fortress hook heals self from1 to181.
	// Second212 then deals67: self survives and reaches the last breath hit.
	rng := &targetRNG{t: t, draws: []float64{0, .75, 0, 0, 0, 0, 0, 0, 0, 0, 0}}
	c.Death.Fortress = FortressDefeat(rng)
	return s, c, rng
}

func TestFortressHealingSurvivalReachesUnsupportedLaterDefeat(t *testing.T) {
	s, c, rng := fortressHealingSequence(t, true)
	if err := s.ApplyNamedField(&c, "job-84-entry-4", rng); !errors.Is(err, ErrUnsupportedEffect) {
		t.Fatal(err, s)
	}
}

func TestFortressHealingSurvivalReachesSupportedLaterAttack(t *testing.T) {
	s, c, rng := fortressHealingSequence(t, false)
	if err := s.ValidateNamedField(&c, "job-84-entry-4", rng); err != nil || rng.used != 0 {
		t.Fatal(err, rng.used)
	}
	if err := s.ApplyNamedField(&c, "job-84-entry-4", rng); err != nil || s.actor("self").HP != 114 || s.actor("last").HP != 0 || c.DamageCalls != 3 {
		t.Fatal(err, s, c.DamageCalls)
	}
	rng.done()
}
