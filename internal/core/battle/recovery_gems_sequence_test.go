package battle

import (
	"errors"
	"testing"

	"github.com/witchcraze/party2re/internal/core/random"
)

// applyRecoveryGems runs gem slots in order, as a custom skill does.
func applyRecoveryGems(s *LifetimeState, ids []int, c *EffectContext, targetID string, rng random.Generator) ([][]EffectApplication, error) {
	var results [][]EffectApplication
	for _, id := range ids {
		r, err := s.ApplyRecoveryStatGem(id, c, targetID, rng)
		if err != nil {
			return results, err
		}
		results = append(results, r)
	}
	return results, nil
}

func conditionalReductionFixture(stat BattleStat) (LifetimeState, EffectContext) {
	s, c := recoveryFixture()
	s.Actors = []LifetimeActor{*s.actor("self"), *s.actor("enemy")}
	c.PartyIDs, c.EnemyIDs = []string{"self"}, []string{"enemy"}
	s.actor("self").Status, s.actor("self").Tension = StatusConfusion, 3
	*s.actor("self").currentStat(stat) = 250
	s.actor("enemy").ItemDefinitionIDs = []string{"item-159"}
	return s, c
}

func TestRecoveryGemConditionalReductionRetainsCappedBranch(t *testing.T) {
	for _, tc := range []struct {
		down, up int
		stat     BattleStat
	}{{93, 29, StatAttack}, {94, 31, StatDefense}, {95, 33, StatAgility}} {
		s, c := conditionalReductionFixture(tc.stat)
		ids := []int{tc.down, tc.up, 67}
		// Both enemy-helper draws choose the immune enemy, then ally resolution
		// chooses the unchanged capped actor.
		level := 99
		c.RequesterLevel = &level
		rng := &targetRNG{t: t, draws: []float64{.9, .9, 0, 0}}
		r, err := applyRecoveryGems(&s, ids, &c, "self", rng)
		if err != nil || r[0][0].Applied || r[1][0].Applied || !r[1][0].Returned || s.actor("self").Tension != 8 || *s.actor("self").currentStat(tc.stat) != 250 || *s.actor("enemy").currentStat(tc.stat) != 150 {
			t.Fatal(tc, r, err, s)
		}
		rng.done()
	}
}

func TestRecoveryGemGuaranteedReductionThenRaiseNeedsNoRequester(t *testing.T) {
	for _, tc := range []struct {
		down, up int
		stat     BattleStat
	}{{93, 29, StatAttack}, {94, 31, StatDefense}, {95, 33, StatAgility}} {
		s, c := conditionalReductionFixture(tc.stat)
		s.actor("self").Status = ""
		s.actor("enemy").ItemDefinitionIDs = nil
		s.actor("enemy").Temporary = TemporaryReflectMagic
		rng := &targetRNG{t: t}
		r, err := applyRecoveryGems(&s, []int{tc.down, tc.up, 67}, &c, "self", rng)
		if err != nil || len(r) != 3 || !r[0][0].Applied || !r[1][0].Applied || *s.actor("self").currentStat(tc.stat) != 163 || s.actor("self").Tension != 3 {
			t.Fatal(tc, r, err, s)
		}
		rng.done()
	}
}

func TestRecoveryGemImpossibleReductionPreservesAcceptedCapNoEffect(t *testing.T) {
	s, c := conditionalReductionFixture(StatAgility)
	s.actor("self").Tension = 8
	s.actor("self").ItemDefinitionIDs = []string{"item-201"}
	s.actor("self").Temporary = TemporaryNullMagic
	s.actor("enemy").Agility = 250
	rng := &targetRNG{t: t, draws: []float64{.9, .9, 0}}
	r, err := applyRecoveryGems(&s, []int{95, 33, 67}, &c, "self", rng)
	if err != nil || len(r) != 3 || r[0][0].Applied || r[1][0].Applied || s.actor("self").Agility != 250 || s.actor("self").Tension != 8 {
		t.Fatal(r, err, s, c)
	}
	rng.done()
}

func TestRecoveryGemSequenceDrawsDecideLaterSlots(t *testing.T) {
	// Slot 28 may cure the physical seal and activate confusion; slot 74 then
	// raises exactly one member, whichever the draws reach.
	for _, tc := range []struct {
		confused   bool
		enemyStart float64
		draws      []float64
		want       string
	}{
		{true, 8, []float64{.9, .9}, "ally"},
		{true, 8, []float64{0, 0, 0, .9}, "enemy"},
		{true, 8, []float64{0, 0, 0, 0}, "ally"},
		{false, 5, []float64{.9, .9}, "ally"},
		{false, 5, []float64{0, .9}, "ally"},
	} {
		s, c := recoveryFixture()
		s.Actors = []LifetimeActor{*s.actor("self"), *s.actor("fallen"), *s.actor("ally"), *s.actor("enemy")}
		c.PartyIDs, c.EnemyIDs = []string{"self", "fallen", "ally"}, []string{"enemy"}
		c.Custom, c.Item195Activated = true, tc.confused
		s.actor("self").Status, s.actor("self").Temporary, s.actor("self").Tension = StatusPhysicalSeal, TemporaryCover, 8
		s.actor("ally").Temporary, s.actor("ally").Tension = TemporaryCovering, 1.7
		s.actor("enemy").Tension = tc.enemyStart
		rng := &targetRNG{t: t, draws: tc.draws}
		r, err := applyRecoveryGems(&s, []int{94, 28, 74}, &c, "enemy", rng)
		if err != nil || r[2][0].TargetID != tc.want || s.actor("enemy").Defense != 20 || s.actor("self").Tension != 1 || c.TensionCalls != 1 {
			t.Fatal(tc, r, err, s, c)
		}
		rng.done()
	}
}

func TestRecoveryGemEnemyTensionResetAndFallenTargets(t *testing.T) {
	for _, tc := range []struct {
		name, target string
		enemies      []string
		confused     bool
		draws        []float64
		want         float64
	}{
		{"reflected", "ally", []string{"enemy"}, false, []float64{0}, 3},
		{"confused self", "self", []string{"enemy", "dead_enemy"}, true, nil, 3},
		{"fallback draws the fallen", "ally", []string{"enemy", "dead_enemy"}, false, []float64{.9, 0}, 8},
		{"fallback draws the living", "ally", []string{"enemy", "dead_enemy"}, false, []float64{0}, 3},
		{"submitted fallen", "dead_enemy", []string{"enemy", "dead_enemy"}, false, []float64{0}, 8},
	} {
		s, c := recoveryFixture()
		c.Custom, c.PartyIDs, c.EnemyIDs = true, []string{"self", "fallen", "ally"}, tc.enemies
		if len(tc.enemies) == 1 {
			s.Actors = []LifetimeActor{*s.actor("self"), *s.actor("fallen"), *s.actor("ally"), *s.actor("enemy")}
		}
		if tc.confused {
			s.actor("self").Status = StatusConfusion
		}
		level := 99
		c.RequesterLevel = &level
		s.actor("self").Tension = 3
		s.actor("enemy").Temporary = TemporaryReflectAttack
		rng := &targetRNG{t: t, draws: tc.draws}
		if _, err := applyRecoveryGems(&s, []int{68, 67}, &c, tc.target, rng); err != nil || s.actor("self").Tension != tc.want {
			t.Fatal(tc.name, err, s)
		}
		rng.done()
	}
}

func TestRecoveryGemCappedStatRetainsTension(t *testing.T) {
	for _, id := range []int{28, 30, 32} {
		s, c := recoveryFixture()
		s.actor("self").NPC, c.ActorNPC, c.Custom = true, true, true
		rng := &targetRNG{t: t}
		r, err := applyRecoveryGems(&s, []int{id, 67, id}, &c, "self", rng)
		if err != nil || !r[0][0].Applied || !r[2][0].Returned || r[2][0].Applied || s.actor("self").Tension != 3 || c.TensionCalls != 2 {
			t.Fatal(id, r, err, s, c)
		}
		rng.done()
	}
}

func TestRecoveryGemRaiseAboveThreeNeedsRequesterLevelWhenReached(t *testing.T) {
	s, c := recoveryFixture()
	if _, err := applyRecoveryGems(&s, []int{67, 67}, &c, "self", &targetRNG{t: t}); !errors.Is(err, ErrUnsupportedEffect) || s.actor("self").Tension != 5 {
		t.Fatal(err, s)
	}
}
