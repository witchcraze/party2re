package battle

import (
	"reflect"
	"slices"
	"testing"
)

func finalStrikeFixture() (LifetimeState, *DefeatContext) {
	s, c := statusFixture()
	s.Actors = []LifetimeActor{*s.actor("self"), *s.actor("enemy")}
	c.PartyIDs, c.EnemyIDs = []string{"self"}, []string{"enemy"}
	s.actor("enemy").Gear.AccessoryID = "item-212"
	s.actor("enemy").ItemDefinitionIDs = []string{"item-212"}
	dc := nativeDefeatContext(c.TargetContext)
	level := 50
	dc.RequesterLevel = &level
	dc.Seals = &WeaponSealTable{DragonAttack: 50, PhoenixWeight: -20}
	return s, dc
}

func TestFinalStrikeNonlethalDoesNotRequireDefeat(t *testing.T) {
	for _, accessory := range []string{"item-212", "item-110"} {
		t.Run(accessory, func(t *testing.T) {
			s, c := finalStrikeFixture()
			s.actor("enemy").Attack = 900
			s.actor("self").Gear.AccessoryID = accessory
			s.actor("self").ItemDefinitionIDs = []string{accessory}
			levelBefore, sealsBefore := *c.RequesterLevel, *c.Seals
			partyBefore, enemyBefore := slices.Clone(c.PartyIDs), slices.Clone(c.EnemyIDs)
			applies := 0
			c.Rewards.Apply = func(*LifetimeState, TargetContext, string) error { applies++; return nil }
			before, context := reloadLifetime(t, s), *c
			if err := s.ValidateDefeat(c, "enemy", &targetRNG{t: t}); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, s) || !reflect.DeepEqual(context, *c) ||
				*c.RequesterLevel != levelBefore || *c.Seals != sealsBefore ||
				!slices.Equal(c.PartyIDs, partyBefore) || !slices.Equal(c.EnemyIDs, enemyBefore) || applies != 0 {
				t.Fatal("validation changed state or context")
			}
			for _, reload := range []bool{false, true} {
				s = reloadLifetime(t, before)
				if reload {
					s = reloadLifetime(t, s)
				}
				rng := &targetRNG{t: t, draws: []float64{0, 0}}
				r, err := s.ApplyDefeat(c, "enemy", rng)
				if err != nil || r.FinalStrike == nil || r.FinalStrike.Amount != 67 || s.actor("self").HP != 33 || s.actor("enemy").Attack != 100 {
					t.Fatal(s, r, err)
				}
				rng.done()
			}
		})
	}
}

func TestAreaDeathFinalStrikeAccumulatesDamage(t *testing.T) {
	s, c := finalStrikeFixture()
	a := *s.actor("enemy")
	a.ID = "enemy2"
	s.Actors = append(s.Actors, a)
	c.EnemyIDs = []string{"enemy", "enemy2"}
	s.actor("self").HP = 181
	s.actor("self").Gear.AccessoryID = "item-110"
	s.actor("self").ItemDefinitionIDs = []string{"item-110"}
	sc := StatusContext{EffectContext: EffectContext{TargetContext: c.TargetContext}, Defeat: c}
	rng := &targetRNG{t: t, draws: []float64{0, 0, 0, 0, 0, 0}}
	_, err := s.ApplyAreaStatus(&sc, TargetEffect{Payload: CallbackPayload{Symbol: "death"}}, 100, true, true, rng)
	if err != nil || s.actor("self").HP != 47 {
		t.Fatal(s, sc, err)
	}
	rng.done()
}
