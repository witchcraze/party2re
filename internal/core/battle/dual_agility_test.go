package battle

import (
	"slices"
	"testing"
)

func TestDualAgilityReadsStatsAfterSelfRevival(t *testing.T) {
	for _, entry := range []string{"job-77-entry-2", "job-77-entry-3", "job-77-entry-4", "job-77-entry-4-temporary", "job-83-entry-3"} {
		t.Run(entry, func(t *testing.T) {
			s, d := damageFixture()
			self, enemy := s.actor("self"), s.actor("enemy")
			self.HP, self.Attack, self.Defense, self.Agility = 1, 10, 0, 10
			self.BaseStats = BattleBaseStats{Attack: 500, Agility: 500}
			self.Temporary, self.Status = TemporaryRevival, StatusConfusion
			if entry == "job-77-entry-4-temporary" {
				// This entry clears TemporaryRevival before hitting. The held revival still works.
				self.ItemDefinitionIDs = []string{"item-193"}
				self.Gear.AccessoryID = "item-193"
			}
			enemy.HP, enemy.MaxHP, enemy.Defense = 100, 100, 0
			s.Actors = []LifetimeActor{*self, *enemy}
			d.PartyIDs, d.EnemyIDs = []string{"self"}, []string{"enemy"}
			d.GuaranteedHit = true
			c := DualAgilityContext{DamageContext: d, Arguments: Arguments{"self", "enemy", "enemy"}}
			admitDamage(&c.DamageContext)
			if err := s.ApplyDualAgility(&c, entry, fixedFloatRNG{0}); err != nil || s.actor("self").HP <= 0 || s.actor("enemy").HP != 0 {
				t.Fatalf("admitted execution = %v, HP = %d/%d", err, s.actor("self").HP, s.actor("enemy").HP)
			}
		})
	}
}

func TestDualAgilityAreaRechecksPowerDecayEachWave(t *testing.T) {
	s, d := damageFixture()
	self, first, second := s.actor("self"), s.actor("enemy"), s.actor("dead_enemy")
	self.Agility, self.Status = 178, StatusPhysicalSeal
	self.ItemDefinitionIDs = []string{"item-144"}
	self.Gear.AccessoryID = "item-144"
	first.HP, first.MaxHP, first.Defense, first.Temporary = 1000, 1000, 0, TemporaryOneHitDefense
	second.HP, second.MaxHP, second.Defense, second.Temporary = 375, 375, 0, TemporaryOneHitDefense
	d.GuaranteedHit = true
	c := DualAgilityContext{DamageContext: d}

	// Both defenses absorb wave one. Later prepasses boost 267 above 300,
	// so the second target takes decayed power and cannot be defeated.
	rng := &targetRNG{t: t, draws: []float64{.5, 0, .5, .5, .5, .5}}
	if err := s.ApplyDualAgility(&c, "job-77-entry-2", rng); err != nil {
		t.Fatalf("execution = %v", err)
	}
	if c.AreaDamageCalls != 3 || c.DamageCalls != 6 || self.Status != "" || second.HP != 67 {
		t.Fatalf("wave/hit counts = %d/%d, seal = %q, second target HP = %d", c.AreaDamageCalls, c.DamageCalls, self.Status, second.HP)
	}
	rng.done()
}

func TestDualAgilityStopsAfterReflectionKillsCaster(t *testing.T) {
	for _, entry := range []string{"job-77-entry-2", "job-77-entry-4", "job-77-entry-4-temporary", "job-83-entry-3"} {
		t.Run(entry, func(t *testing.T) {
			s, d := damageFixture()
			self, enemy := s.actor("self"), s.actor("enemy")
			self.HP, self.Attack, self.Agility = 1, 500, 200
			enemy.HP, enemy.MaxHP, enemy.Temporary = 500, 500, TemporaryReflectAttack
			s.Actors = []LifetimeActor{*self, *enemy}
			d.PartyIDs, d.EnemyIDs = []string{"self"}, []string{"enemy"}
			d.GuaranteedHit = true
			d.Defeat = nativeDefeatContext(d.TargetContext)
			args := Arguments{"enemy", "enemy", "enemy"}
			if entry == "job-77-entry-2" || entry == "job-83-entry-3" {
				bystander := *enemy
				bystander.ID, bystander.HP, bystander.Defense, bystander.Temporary = "bystander", 1, 0, ""
				s.Actors = append(s.Actors, bystander)
				d.EnemyIDs = append(d.EnemyIDs, bystander.ID)
				args[1] = bystander.ID
			}
			c := DualAgilityContext{DamageContext: d, Arguments: args}
			if err := s.ApplyDualAgility(&c, entry, fixedFloatRNG{0}); err != nil || s.actor("self").HP != 0 || c.DamageCalls != 1 {
				t.Fatalf("execution = %v, HP = %d, hits = %d", err, s.actor("self").HP, c.DamageCalls)
			}
			if entry == "job-77-entry-2" && c.AreaDamageCalls != 1 {
				t.Fatalf("waves = %d, want 1", c.AreaDamageCalls)
			}
			if entry == "job-83-entry-3" && !slices.Equal(c.Arguments, []string{"bystander", "enemy"}) {
				t.Fatalf("remaining arguments = %v", c.Arguments)
			}
		})
	}
}
