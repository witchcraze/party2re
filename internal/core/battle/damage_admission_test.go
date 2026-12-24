package battle

import (
	"errors"
	"reflect"
	"testing"
)

func TestAreaAllOneHitDefensesAreAccepted(t *testing.T) {
	for _, field := range []string{"", "cosmic"} {
		s, c := damageFixture()
		s.Fields.Default = field
		for _, id := range c.EnemyIDs {
			s.actor(id).HP = 100
			s.actor(id).Temporary = TemporaryOneHitDefense
			s.actor(id).ItemDefinitionIDs = []string{"item-195"}
			s.actor(id).Gear = nil
		}
		before := reloadLifetime(t, s)
		e := TargetEffect{Category: CategoryMagic, Payload: CallbackPayload{Number: 50}, Arguments: []string{"1"}}
		rng := &targetRNG{t: t}
		if err := s.validateAreaDamage(&c, e, rng); err != nil {
			t.Fatal(field, err)
		}
		if !reflect.DeepEqual(s, before) || c.DamageCalls != 0 || c.AreaDamageCalls != 0 {
			t.Fatal("admission mutated state", s, c)
		}
		r, err := s.ApplyDamageGem(16, &c, "ignored", rng)
		if err != nil || len(r) != 2 || c.DamageCalls != 2 || c.AreaDamageCalls != 1 || c.Item195Activated {
			t.Fatal(field, r, err, c)
		}
		for i, id := range c.EnemyIDs {
			if !r[i].Returned || r[i].Applied || r[i].Amount != 0 || s.actor(id).HP != 100 || s.actor(id).Temporary != "" {
				t.Fatal(r, s)
			}
		}
		rng.done()
	}
}

func TestAreaShieldAdmissionDoesNotDrawInitialModifier(t *testing.T) {
	s, c := damageFixture()
	s.actor("self").ItemDefinitionIDs = []string{"item-144", "weapon-37"}
	for _, id := range c.EnemyIDs {
		s.actor(id).HP = 100
		s.actor(id).Temporary = TemporaryOneHitDefense
	}
	rng := &targetRNG{t: t, draws: []float64{0}}
	e := TargetEffect{Category: CategoryMagic, Payload: CallbackPayload{Number: 50}, Arguments: []string{"1"}}
	if err := s.validateAreaDamage(&c, e, rng); err != nil || rng.used != 0 {
		t.Fatal(err, rng.used)
	}
	r, err := s.ApplyAreaDamage(&c, 50, CategoryMagic, true, rng)
	if err != nil || len(r) != 2 || c.DamageCalls != 2 || c.AreaDamageCalls != 1 {
		t.Fatal(r, err, c)
	}
	rng.done()
}

func TestAreaRevisitedDefenseRequiresTailAdmission(t *testing.T) {
	for _, confused := range []bool{false, true} {
		s, c := damageFixture()
		s.actor("dead_enemy").HP = 100
		s.actor("self").Temporary = TemporaryOneHitDefense
		for _, id := range c.EnemyIDs {
			s.actor(id).Temporary = TemporaryReflectMagic
		}
		if confused {
			s.actor("self").Status = StatusConfusion
			for i := range s.Actors {
				s.Actors[i].Temporary = TemporaryOneHitDefense
			}
		}
		admitDamage(&c)
		rng := &targetRNG{t: t, draws: []float64{0}}
		if confused {
			rng.draws = []float64{0, 0, 0}
		}
		r, err := s.ApplyAreaDamage(&c, 100, CategoryMagic, true, rng)
		if err != nil || len(r) != 2 || !r[0].Returned || r[0].Applied || !r[1].Applied || r[1].TargetID != "self" || c.DamageCalls != 2 || s.actor("self").HP != 24 {
			t.Fatal(confused, r, err, s, c)
		}
		rng.done()
	}
}

func TestAreaDefenseConsumptionUsesPerHitPower(t *testing.T) {
	s, c := damageFixture()
	s.actor("self").Abilities = []string{"seal_kotowari"}
	s.actor("self").Temporary = TemporaryOneHitDefense
	s.actor("dead_enemy").HP = 100
	for _, id := range c.EnemyIDs {
		s.actor(id).Temporary = TemporaryReflectMagic
	}
	rng := &targetRNG{t: t}
	r, err := s.ApplyAreaDamage(&c, 1.4, CategoryPhysical, true, rng)
	if err != nil || len(r) != 2 || !r[0].Returned || r[1].Returned || r[1].Payload.Number != 0 || c.DamageCalls != 1 || c.AreaDamageCalls != 1 || s.actor("self").HP != 100 {
		t.Fatal(r, err, s, c)
	}
	rng.done()
}

func TestRandomMultiHitConsumesOneHitDefense(t *testing.T) {
	s, c := damageFixture()
	admitDamage(&c)
	c.GuaranteedHit = true
	for _, id := range c.EnemyIDs {
		s.actor(id).HP = 100
		s.actor(id).Temporary = TemporaryOneHitDefense
	}
	rng := &targetRNG{t: t, draws: []float64{0, 0, 0, 0, 0, 0}}
	r, err := s.ApplyDamageGem(8, &c, "ignored", rng)
	if err != nil || len(r) != 2 || r[0].Applied || !r[1].Applied || r[1].Amount != 81 || c.DamageCalls != 2 || s.actor("enemy").HP != 19 || s.actor("dead_enemy").Temporary != TemporaryOneHitDefense {
		t.Fatal(r, err, s, c)
	}
	rng.done()
}

func TestRepeatedHitsRetargetAfterItem195Activation(t *testing.T) {
	s, c := damageFixture()
	admitDamage(&c)
	c.GuaranteedHit = true
	s.actor("enemy").HP = 1000
	s.actor("enemy").Temporary = TemporaryOneHitDefense
	s.actor("enemy").ItemDefinitionIDs = []string{"item-195"}
	s.actor("self").Temporary = TemporaryOneHitDefense
	s.actor("ally").Temporary = TemporaryOneHitDefense
	rng := &targetRNG{t: t, draws: []float64{.99, 0, 0, 0, 0, 0, 0, .1, .4, .4}}
	r, err := s.ApplyDamageGem(8, &c, "ignored", rng)
	if err != nil || len(r) != 3 || r[0].Applied || !r[1].Applied || r[2].Applied || c.DamageCalls != 3 || s.actor("ally").HP != 100 || s.actor("ally").Temporary != "" || s.actor("self").Status != StatusConfusion {
		t.Fatal(r, err, s, c)
	}
	rng.done()
}

func TestConfusedSelfRetainsItsTarget(t *testing.T) {
	s, c := damageFixture()
	s.actor("self").Status = StatusConfusion
	s.actor("self").Temporary = TemporaryOneHitDefense
	rng := &targetRNG{t: t}
	r, err := s.ApplyDamage(&c, TargetEffect{TargetID: "self", Category: CategoryMagic, Payload: CallbackPayload{Number: 100}}, rng)
	if err != nil || !r.Returned || r.Applied || c.DamageCalls != 1 || s.actor("self").HP != 100 {
		t.Fatal(r, err, c)
	}
	rng.done()
}

func TestActivatedConfusionSelfChoiceCanStillBeFullyBlocked(t *testing.T) {
	for _, activate := range []bool{false, true} {
		s, c := damageFixture()
		c.Item195Activated = true
		s.actor("self").Temporary = TemporaryOneHitDefense
		s.actor("enemy").Temporary = TemporaryOneHitDefense
		s.actor("ally").Gear = nil
		e := TargetEffect{TargetID: "self", Category: CategoryMagic, Payload: CallbackPayload{Number: 100}}
		rng := &targetRNG{t: t, draws: []float64{.2, 0}}
		if activate {
			rng.draws = []float64{.1}
		}
		before := reloadLifetime(t, s)
		if err := s.ValidateDamage(&c, e, rng); err != nil || rng.used != 0 || !reflect.DeepEqual(s, before) {
			t.Fatal(activate, err, rng.used, s)
		}
		r, err := s.ApplyDamage(&c, e, rng)
		if err != nil || !r.Returned || r.Applied || c.DamageCalls != 1 || s.actor("self").HP != 100 || s.actor("enemy").HP != 100 {
			t.Fatal(activate, r, err, s, c)
		}
		rng.done()
	}
}

func TestNormalAttackDefenseRespectsRoleAndRepeatGates(t *testing.T) {
	for _, kind := range []string{"single", "npc147"} {
		s, c := damageFixture()
		s.actor("enemy").Temporary = TemporaryOneHitDefense
		if kind == "npc147" {
			s.actor("self").ItemDefinitionIDs = []string{"item-147"}
		}
		c.ActorNPC = kind == "npc147"
		rng := &targetRNG{t: t, draws: []float64{.5}}
		if kind == "npc147" {
			rng.draws = append(rng.draws, 0)
		}
		r, err := s.ApplyNormalAttack(&c, "enemy", rng)
		if err != nil || len(r) != 1 || r[0].Applied || c.DamageCalls != 1 {
			t.Fatal(kind, r, err, c)
		}
		rng.done()
	}
}

func TestNormal147FallenTargetCannotAddAnotherHit(t *testing.T) {
	for _, double := range []bool{false, true} {
		s, c := damageFixture()
		c.Item195Activated = true
		s.actor("self").ItemDefinitionIDs = []string{"item-147"}
		s.actor("self").Status = StatusPhysicalSeal
		rng := &targetRNG{t: t, draws: []float64{.5, 0, 0}}
		if double {
			s.actor("self").Abilities = []string{"seal_shinsoku"}
			for i := range s.Actors {
				s.Actors[i].Temporary = TemporaryOneHitDefense
			}
			rng.draws = append(rng.draws, .9, .5, .1, 0, 0)
		}
		r, err := s.ApplyNormalAttack(&c, "dead_enemy", rng)
		wantHits, wantCalls := 1, 0
		if double {
			wantHits, wantCalls = 2, 1
		}
		if err != nil || len(r) != wantHits || c.DamageCalls != wantCalls || s.actor("self").HP != 100 {
			t.Fatal(double, r, err, s, c)
		}
		rng.done()
	}
}

// Wound-based power can be negative (`_skill.cgi:3445`); the roll still deals
// its 1–2 floor (`_skill.cgi:8891`), so an HP-1 target can fall.
func TestNegativePowerHitStillReachesDefeat(t *testing.T) {
	e := TargetEffect{TargetID: "enemy", Category: CategoryPhysical, Payload: CallbackPayload{Number: -50}, Arguments: []string{"1"}}
	s, c := damageFixture()
	c.GuaranteedHit = true
	s.actor("enemy").HP = 1
	c.Defeat = nil
	if _, err := s.ApplyDamage(&c, e, &targetRNG{t: t, draws: []float64{0, 0}}); !errors.Is(err, ErrUnsupportedEffect) {
		t.Fatal(err, s)
	}
}
