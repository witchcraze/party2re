package battle

import (
	"errors"
	"testing"

	"github.com/witchcraze/party2re/internal/core/random"
)

func TestNormalAttackRejectsMissingDefeatWhenFollowupLethal(t *testing.T) {
	s, c := damageFixture()
	c.GuaranteedHit = true
	s.actor("enemy").HP = 100
	s.actor("enemy").Defense = 0
	s.actor("self").Attack = 150
	s.actor("self").ItemDefinitionIDs = []string{"item-147"}
	failure := errors.New("defeat owner failed")
	c.Defeat = rejectingDefeat(c.TargetContext, failure)
	// First hit deals 67 (leaving 33 HP); follow-up triggers (draw 0) and is lethal.
	rng := &targetRNG{t: t, draws: []float64{.9, 0, 0, 0}}
	hits, err := s.ApplyNormalAttack(&c, "enemy", rng)
	if !errors.Is(err, failure) || len(hits) != 1 || c.DamageCalls != 2 {
		t.Fatal(hits, err, s, c)
	}
	rng.done()
}

func TestNormalAttackCriticalStillTestsPhysicalHit(t *testing.T) {
	for _, miss := range []bool{false, true} {
		s, c := damageFixture()
		admitDamage(&c)
		s.actor("enemy").HP = 1000
		// Critical gate and two agility draws, then an independent hit check.
		draws := []float64{0, .9, 0, .95, .5, 0}
		if miss {
			draws = []float64{0, .9, 0, .99}
		}
		rng := &targetRNG{t: t, draws: draws}
		r, err := s.ApplyNormalAttack(&c, "enemy", rng)
		want := 101
		if miss {
			want = 0
		}
		if err != nil || len(r) != 1 || !r[0].Critical || r[0].Amount != want || c.DamageCalls != 1 {
			t.Fatal(r, err, c)
		}
		rng.done()
	}
}

func TestNormalAttackFallenTargetDoesNotRequireDamageTail(t *testing.T) {
	s, c := damageFixture()
	rng := &targetRNG{t: t, draws: []float64{.5}}
	r, err := s.ApplyNormalAttack(&c, "dead_enemy", rng)
	if err != nil || len(r) != 1 || r[0].Returned || c.DamageCalls != 0 {
		t.Fatal(r, err, c)
	}
	rng.done()
}

func TestNormalAttackSealAndItemAdditionalFacts(t *testing.T) {
	s, c := damageFixture()
	admitDamage(&c)
	c.GuaranteedHit = true
	s.actor("enemy").HP = 1000
	s.actor("self").Abilities = []string{"seal_shinsoku"}
	s.actor("self").ItemDefinitionIDs = []string{"item-147"}
	rng := &targetRNG{t: t, draws: []float64{.5, 0, 0, 0, 0, .5, 0, .9}}
	r, err := s.ApplyNormalAttack(&c, "enemy", rng)
	if err != nil || len(r) != 3 || c.DamageCalls != 3 || r[0].Critical || r[1].Critical || r[2].Critical {
		t.Fatal(r, err, c)
	}
	rng.done()
}

func TestNormalAttackSealSelectsSecondTargetAfterExplicitFirst(t *testing.T) {
	s, c := damageFixture()
	c.GuaranteedHit = true
	s.actor("self").Abilities = []string{"seal_shinsoku"}
	s.actor("enemy").HP, s.actor("dead_enemy").HP = 1, 1
	failure := errors.New("second target's defeat reward was refused")
	admitDamage(&c)
	c.Defeat.Rewards.Validate = func(_ *LifetimeState, _ TargetContext, id string) error {
		if id == "dead_enemy" {
			return failure
		}
		return nil
	}
	rng := &targetRNG{t: t, draws: []float64{.5, 0, .9, .5, 0}}
	hits, err := s.ApplyNormalAttack(&c, "enemy", rng)
	if !errors.Is(err, failure) || len(hits) != 1 || c.DamageCalls != 2 {
		t.Fatal(hits, err, c)
	}
	rng.done()

	s, c = damageFixture()
	c.GuaranteedHit = true
	s.actor("self").Abilities = []string{"seal_shinsoku"}
	s.actor("enemy").HP, s.actor("dead_enemy").HP = 1, 1
	admitDamage(&c)
	rng = &targetRNG{t: t, draws: []float64{.5, 0, .9, .5, 0}}
	hits, err = s.ApplyNormalAttack(&c, "enemy", rng)
	if err != nil || len(hits) != 2 || hits[0].TargetID != "enemy" || hits[1].TargetID != "dead_enemy" {
		t.Fatal(hits, err, c)
	}
	rng.done()
}

func TestNormalFollowupSkipsFallenOriginalTarget(t *testing.T) {
	s, c := damageFixture()
	admitDamage(&c)
	c.GuaranteedHit = true
	s.actor("self").ItemDefinitionIDs = []string{"item-147"}
	s.actor("enemy").HP = 1
	s.actor("enemy").ItemDefinitionIDs = []string{"item-195"}
	s.actor("ally").Agility = -1
	rng := &targetRNG{t: t, draws: []float64{.5, 0, 0}}
	hits, err := s.ApplyNormalAttack(&c, "enemy", rng)
	if err != nil || len(hits) != 1 || c.DamageCalls != 1 || s.actor("enemy").HP != 0 {
		t.Fatal(hits, err, c)
	}
	rng.done()
}

func TestNormalAttackRepeatsAfterAttackerFalls(t *testing.T) {
	for _, repeat := range []string{"seal", "follow-up"} {
		t.Run(repeat, func(t *testing.T) {
			s, c := damageFixture()
			admitDamage(&c)
			c.GuaranteedHit = true
			s.actor("self").HP = 1
			s.actor("enemy").Temporary = TemporaryReflectAttack
			if repeat == "seal" {
				s.actor("self").Abilities = []string{"seal_shinsoku"}
			} else {
				s.actor("self").ItemDefinitionIDs = []string{"item-147"}
			}
			hits, err := s.ApplyNormalAttack(&c, "enemy", fixedFloatRNG{0})
			if err != nil || len(hits) != 2 || c.DamageCalls != 2 || s.actor("self").HP != 0 {
				t.Fatal(hits, err, c, s.actor("self"))
			}
		})
	}
}

func TestStatDamageSharesOperationCounter(t *testing.T) {
	s, c := damageFixture()
	admitDamage(&c)
	s.actor("enemy").HP = 1000
	s.actor("ally").ItemDefinitionIDs = []string{"item-201"}
	c.Damage = func(target TargetContext, e TargetEffect, rng random.Generator) error {
		_, err := s.ApplyDamage(&c, e, rng)
		return err
	}
	rng := &targetRNG{t: t, draws: []float64{0, 0}}
	r, err := s.ApplyStatUp(&c.EffectContext, TargetEffect{TargetID: "ally", Payload: CallbackPayload{Number: .25}}, StatAgility, rng)
	if err != nil || !r.Applied || c.DamageCalls != 1 || s.actor("enemy").HP != 922 {
		t.Fatal(r, err, c, s)
	}
	rng.done()
}

func TestNormalAttackDetachedTargetAdmission(t *testing.T) {
	setup := func(t *testing.T) (LifetimeState, RosterContext, string, string) {
		t.Helper()
		s, c := rosterFixture()
		admitRosterDamage(&s, &c)
		helper59 := addRosterHelper(t, &s, &c, 59)
		detached := addRosterHelper(t, &s, &c, 60)
		addRosterHelper(t, &s, &c, 61)
		if _, err := s.ApplyRoster(&c, "job-60-dismiss", "", &targetRNG{t: t}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ApplyRoster(&c, "job-61-revive-party", "", &targetRNG{t: t}); err != nil {
			t.Fatal(err)
		}
		s.actor("enemy").Temporary = TemporaryOneHitDefense
		s.TakeNarration() // Setup facts are not under test.
		return s, c, helper59, detached
	}

	t.Run("unsupported tool provenance rejects when damage is reached", func(t *testing.T) {
		s, c, _, detached := setup(t)
		s.Fields.Default = "cosmic"
		c.ToolCategory.Source = "unknown"
		rng := &targetRNG{t: t, draws: []float64{.5}}
		_, err := s.ApplyRoster(&c, "job-59-attack", detached, rng)
		if !errors.Is(err, ErrUnsupportedEffect) || c.ActorID != "player" {
			t.Fatal(err, s, c)
		}
		rng.done()
	})

	t.Run("seal selects a roster target while item147 follows the detached target", func(t *testing.T) {
		for _, kind := range []string{"single", "seal10", "item147"} {
			s, c, helper59, detached := setup(t)
			s.Fields.Default = "cosmic"
			c.ToolCategory.Source = "unknown"
			s.actor(detached).Temporary = TemporaryOneHitDefense
			switch kind {
			case "seal10":
				s.actor(helper59).Abilities = []string{"seal_shinsoku"}
			case "item147":
				s.actor(helper59).ItemDefinitionIDs = []string{"item-147"}
			}
			rng := &targetRNG{t: t}
			wantHits := 0
			switch kind {
			case "single":
				wantHits = 1
				rng.draws = []float64{.5}
			case "seal10":
				wantHits = 2
				rng.draws = []float64{.5, 0, .5}
			case "item147":
				rng.draws = []float64{.5, 0}
			}
			r, err := s.ApplyRoster(&c, "job-59-attack", detached, rng)
			if wantHits > 0 {
				if err != nil || !r.Applied || len(r.Hits) != wantHits || c.DamageCalls != wantHits || c.ActorID != "player" || s.actor(detached).Temporary != "" {
					t.Fatal(kind, r, err, c, s.actor(detached))
				}
				for _, hit := range r.Hits {
					if hit.Applied {
						t.Fatal(kind, hit)
					}
				}
				if kind == "seal10" && s.actor("enemy").Temporary != "" {
					t.Fatal("the second strike did not consume the roster target's defense")
				}
			} else if !errors.Is(err, ErrUnsupportedEffect) || c.ActorID != "player" {
				t.Fatal(kind, r, err, c, s)
			}
			rng.done()
		}
	})
}

func TestNormalAttackRejectsNegativeAgilityBeforeExceedAg(t *testing.T) {
	for _, who := range []string{"self", "enemy"} {
		t.Run(who, func(t *testing.T) {
			s, c := damageFixture()
			s.actor(who).Agility = -1
			s.actor("enemy").Temporary = TemporaryOneHitDefense
			rng := &targetRNG{t: t}
			hits, err := s.ApplyNormalAttack(&c, "enemy", rng)
			if !errors.Is(err, ErrUnsupportedEffect) || len(hits) != 0 || c.DamageCalls != 0 {
				t.Fatal(who, hits, err, c)
			}
			rng.done()
		})
	}
}
