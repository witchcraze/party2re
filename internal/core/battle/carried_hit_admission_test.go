package battle

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/witchcraze/party2re/internal/core/random"
)

func TestMultiHitAdmissionReadsStatsAfterSelfRevival(t *testing.T) {
	type check func(random.Generator) error
	type entry struct {
		name  string
		stat  BattleStat
		setup func(*LifetimeState, DamageContext) (check, check, func() int)
	}
	entries := []entry{
		{"job-4-entry-7", StatAttack, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			c := MartialContext{DamageContext: d}
			return func(r random.Generator) error { return s.ValidateMartial(&c, "job-4-entry-7", r) },
				func(r random.Generator) error { return s.ApplyMartial(&c, "job-4-entry-7", r) },
				func() int { return c.DamageCalls }
		}},
		{"job-23-entry-3", StatAgility, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			c := MartialContext{DamageContext: d}
			return func(r random.Generator) error { return s.ValidateMartial(&c, "job-23-entry-3", r) },
				func(r random.Generator) error { return s.ApplyMartial(&c, "job-23-entry-3", r) },
				func() int { return c.DamageCalls }
		}},
		{"job-2-entry-6", StatAgility, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			c := BaseGuardContext{DamageContext: d}
			return func(r random.Generator) error { return s.ValidateBaseGuard(&c, "job-2-entry-6", r) },
				func(r random.Generator) error { return s.ApplyBaseGuard(&c, "job-2-entry-6", r) },
				func() int { return c.DamageCalls }
		}},
	}
	for _, id := range []string{"job-11-entry-7", "job-54-entry-5"} {
		entries = append(entries, entry{id, StatAttack, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			c := RangedContext{DamageContext: d}
			return func(r random.Generator) error { return s.ValidateRanged(&c, id, r) },
				func(r random.Generator) error { return s.ApplyRanged(&c, id, r) },
				func() int { return c.DamageCalls }
		}})
	}
	for _, stat := range []BattleStat{StatDefense, StatAgility} {
		entries = append(entries, entry{"job-30-entry-8/" + string(stat), stat, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			c := TimeMixedMagicContext{DamageContext: d}
			return func(r random.Generator) error { return s.ValidateTimeMixedMagic(&c, "job-30-entry-8", r) },
				func(r random.Generator) error { return s.ApplyTimeMixedMagic(&c, "job-30-entry-8", r) },
				func() int { return c.DamageCalls }
		}})
	}
	for _, id := range []int{6, 7, 8, 9} {
		entries = append(entries, entry{fmt.Sprintf("gem-%d", id), StatAttack, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			return func(r random.Generator) error { return s.ValidateDamageGem(id, &d, "", r) },
				func(r random.Generator) error { _, err := s.ApplyDamageGem(id, &d, "", r); return err },
				func() int { return d.DamageCalls }
		}})
	}
	for _, repeat := range []string{"seal", "follow-up"} {
		entries = append(entries, entry{"normal/" + repeat, StatAttack, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			if repeat == "seal" {
				s.actor(d.ActorID).Abilities = []string{"seal_shinsoku"}
			} else {
				s.actor(d.ActorID).ItemDefinitionIDs = []string{"item-147"}
				s.actor(d.ActorID).Gear.AccessoryID = "item-147"
			}
			return func(r random.Generator) error { return s.ValidateNormalAttack(&d, "enemy", r) },
				func(r random.Generator) error { _, err := s.ApplyNormalAttack(&d, "enemy", r); return err },
				func() int { return d.DamageCalls }
		}})
	}
	for _, tc := range entries {
		t.Run(tc.name, func(t *testing.T) {
			s, d := damageFixture()
			self, enemy := s.actor("self"), s.actor("enemy")
			self.HP, self.Attack, self.Defense, self.Agility = 1, 10, 0, 10
			self.BaseStats = BattleBaseStats{Attack: 10, Defense: 0, Agility: 10}
			switch tc.stat {
			case StatAttack:
				self.BaseStats.Attack = 500
			case StatDefense:
				self.BaseStats.Defense = 500
			case StatAgility:
				self.BaseStats.Agility = 500
			}
			self.Temporary, self.Status = TemporaryRevival, StatusConfusion
			enemy.HP, enemy.MaxHP, enemy.Defense = 100, 100, 0
			s.Actors = []LifetimeActor{*self, *enemy}
			d.PartyIDs, d.EnemyIDs = []string{"self"}, []string{"enemy"}
			d.GuaranteedHit = true
			denied := errors.New("defeat reward refused")
			d.Defeat = rejectingDefeat(d.TargetContext, denied)
			validate, apply, calls := tc.setup(&s, d)
			before := reloadLifetime(t, s)
			rng := &targetRNG{t: t}
			if err := validate(rng); !errors.Is(err, denied) {
				t.Fatalf("validation = %v, want %v", err, denied)
			}
			if err := apply(rng); !errors.Is(err, denied) || calls() != 0 || !reflect.DeepEqual(s, before) {
				t.Fatalf("rejected execution = %v, calls = %d, state = %+v", err, calls(), s)
			}
			rng.done()

			admitDamage(&d)
			_, apply, calls = tc.setup(&s, d)
			if err := apply(fixedFloatRNG{0}); err != nil || s.actor("self").HP <= 0 || s.actor("enemy").HP != 0 || calls() < 2 {
				t.Fatalf("admitted execution = %v, calls = %d, HP = %d/%d", err, calls(), s.actor("self").HP, s.actor("enemy").HP)
			}

			if tc.stat != StatAttack || tc.name == "normal/seal" || tc.name == "normal/follow-up" {
				return
			}
			for _, revive := range []bool{false, true} {
				s, d = damageFixture()
				self, enemy := s.actor("self"), s.actor("enemy")
				self.HP, self.Attack, self.BaseStats.Attack = 1, 500, 10
				if revive {
					self.Temporary = TemporaryRevival
				}
				enemy.Temporary = TemporaryReflectAttack
				if tc.name == "gem-9" {
					enemy.Temporary = TemporaryReflectDance
				}
				s.Actors = []LifetimeActor{*self, *enemy}
				d.PartyIDs, d.EnemyIDs = []string{"self"}, []string{"enemy"}
				d.GuaranteedHit = true
				admitDamage(&d)
				validate, apply, calls = tc.setup(&s, d)
				before = reloadLifetime(t, s)
				if err := validate(rng); err != nil || calls() != 0 || !reflect.DeepEqual(s, before) {
					t.Fatalf("revive=%t: validation = %v, calls = %d", revive, err, calls())
				}
				if err := apply(fixedFloatRNG{0}); err != nil || s.actor("self").Attack != 10 ||
					(revive && (s.actor("self").HP <= 0 || calls() < 2)) ||
					(!revive && (s.actor("self").HP != 0 || calls() != 1)) {
					t.Fatalf("revive=%t: execution = %v, calls = %d, actor = %+v", revive, err, calls(), s.actor("self"))
				}
				rng.done()
			}
		})
	}
}

func TestDamageCarryPreservesAgilityAlternatives(t *testing.T) {
	s, c := damageFixture()
	lower := s.callbackCopy()
	lower.actor("self").Agility = 1
	s.carryDamage(&c, []damageContinuation{{State: s.callbackCopy(), Context: c}, {State: lower, Context: c}})
	paths := c.carriedRevivalPaths(s.actor("self"))
	if len(paths) != 2 || paths[0].actor.Agility != 150 || paths[1].actor.Agility != 1 {
		t.Fatalf("carried agility alternatives = %+v", paths)
	}
}
