package battle

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/witchcraze/party2re/internal/core/random"
)

func TestMultiHitReadsStatsAfterSelfRevival(t *testing.T) {
	type check func(random.Generator) error
	// Job skills have no validator of their own hits; gems and the normal attack do.
	type entry struct {
		name  string
		stat  BattleStat
		setup func(*LifetimeState, DamageContext) (check, check, func() int)
	}
	entries := []entry{
		{"job-10-entry-8", StatAgility, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			c := BeastCloneContext{DamageContext: d}
			return nil,
				func(r random.Generator) error { return s.ApplyBeastClone(&c, "job-10-entry-8", r) },
				func() int { return c.DamageCalls }
		}},
		{"job-12-entry-7", StatAttack, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			c := BeastCloneContext{DamageContext: d}
			return nil,
				func(r random.Generator) error { return s.ApplyBeastClone(&c, "job-12-entry-7", r) },
				func() int { return c.DamageCalls }
		}},
		{"job-14-entry-5", StatAttack, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			c := SongDanceDrainContext{DamageContext: d}
			return nil,
				func(r random.Generator) error { return s.ApplySongDanceDrain(&c, "job-14-entry-5", r) },
				func() int { return c.DamageCalls }
		}},
		{"job-4-entry-7", StatAttack, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			c := MartialContext{DamageContext: d}
			return nil,
				func(r random.Generator) error { return s.ApplyMartial(&c, "job-4-entry-7", r) },
				func() int { return c.DamageCalls }
		}},
		{"job-23-entry-3", StatAgility, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			c := MartialContext{DamageContext: d}
			return nil,
				func(r random.Generator) error { return s.ApplyMartial(&c, "job-23-entry-3", r) },
				func() int { return c.DamageCalls }
		}},
		{"job-2-entry-6", StatAgility, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			c := BaseGuardContext{DamageContext: d}
			return nil,
				func(r random.Generator) error { return s.ApplyBaseGuard(&c, "job-2-entry-6", r) },
				func() int { return c.DamageCalls }
		}},
	}
	for _, id := range []string{"job-11-entry-7", "job-54-entry-5"} {
		entries = append(entries, entry{id, StatAttack, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			c := RangedContext{DamageContext: d}
			return nil,
				func(r random.Generator) error { return s.ApplyRanged(&c, id, r) },
				func() int { return c.DamageCalls }
		}})
	}
	for _, stat := range []BattleStat{StatDefense, StatAgility} {
		entries = append(entries, entry{"job-30-entry-8/" + string(stat), stat, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			c := TimeMixedMagicContext{DamageContext: d}
			return nil,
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
			if validate != nil {
				if err := validate(rng); !errors.Is(err, denied) {
					t.Fatalf("validation = %v, want %v", err, denied)
				}
				if err := apply(rng); !errors.Is(err, denied) || calls() != 0 || !reflect.DeepEqual(s, before) {
					t.Fatalf("rejected execution = %v, calls = %d, state = %+v", err, calls(), s)
				}
			}
			rng.done()

			s.actor("enemy").Gear = &BattleGearStats{}
			admitDamage(&d)
			_, apply, calls = tc.setup(&s, d)
			if err := apply(fixedFloatRNG{0}); err != nil || s.actor("self").HP <= 0 || s.actor("enemy").HP != 0 || calls() < 2 {
				t.Fatalf("admitted execution = %v, calls = %d, HP = %d/%d", err, calls(), s.actor("self").HP, s.actor("enemy").HP)
			}

			if (tc.stat != StatAttack && tc.stat != StatAgility) || tc.name == "normal/seal" || tc.name == "normal/follow-up" || tc.name == "job-30-entry-8/agility" {
				return
			}
			for _, revive := range []bool{false, true} {
				s, d = damageFixture()
				self, enemy := s.actor("self"), s.actor("enemy")
				self.HP = 1
				self.Attack, self.BaseStats.Attack = 500, 10
				self.Agility, self.BaseStats.Agility = 500, 10
				if revive {
					self.Temporary = TemporaryRevival
				}
				enemy.Temporary = TemporaryReflectAttack
				if tc.name == "gem-9" || tc.name == "job-14-entry-5" {
					enemy.Temporary = TemporaryReflectDance
				}
				s.Actors = []LifetimeActor{*self, *enemy}
				d.PartyIDs, d.EnemyIDs = []string{"self"}, []string{"enemy"}
				d.GuaranteedHit = true
				admitDamage(&d)
				validate, apply, calls = tc.setup(&s, d)
				before = reloadLifetime(t, s)
				if validate != nil {
					if err := validate(rng); err != nil || calls() != 0 || !reflect.DeepEqual(s, before) {
						t.Fatalf("revive=%t: validation = %v, calls = %d", revive, err, calls())
					}
				}
				err := apply(fixedFloatRNG{0})
				gotStat := s.actor("self").Attack
				if tc.stat == StatAgility {
					gotStat = s.actor("self").Agility
				}
				if err != nil || gotStat != 10 ||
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

func TestMultiHitStopsWhenTheActorFalls(t *testing.T) {
	type apply func(*LifetimeState, DamageContext, random.Generator) (int, error)
	beast := func(id string) apply {
		return func(s *LifetimeState, d DamageContext, r random.Generator) (int, error) {
			c := BeastCloneContext{DamageContext: d}
			err := s.ApplyBeastClone(&c, id, r)
			return c.DamageCalls, err
		}
	}
	mixed := func(id string) apply {
		return func(s *LifetimeState, d DamageContext, r random.Generator) (int, error) {
			c := TimeMixedMagicContext{DamageContext: d}
			err := s.ApplyTimeMixedMagic(&c, id, r)
			return c.DamageCalls, err
		}
	}
	for _, tc := range []struct {
		name    string
		reflect TemporaryEffect
		apply   apply
	}{
		{"job-10-entry-8", TemporaryReflectAttack, beast("job-10-entry-8")},
		{"job-12-entry-7", TemporaryReflectAttack, beast("job-12-entry-7")},
		{"job-14-entry-5", TemporaryReflectDance, func(s *LifetimeState, d DamageContext, r random.Generator) (int, error) {
			c := SongDanceDrainContext{DamageContext: d}
			err := s.ApplySongDanceDrain(&c, "job-14-entry-5", r)
			return c.DamageCalls, err
		}},
		{"job-29-entry-2", TemporaryReflectMagic, mixed("job-29-entry-2")},
		{"job-29-entry-6", TemporaryReflectMagic, mixed("job-29-entry-6")},
		{"job-30-entry-7", TemporaryReflectMagic, mixed("job-30-entry-7")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, d := damageFixture()
			self, enemy := s.actor("self"), s.actor("enemy")
			self.HP, self.Attack, self.Agility = 1, 500, 200
			self.ItemDefinitionIDs = []string{"item-212"}
			enemy.HP, enemy.MaxHP, enemy.Defense = 500, 500, 0
			enemy.Temporary = tc.reflect
			s.Actors = []LifetimeActor{*self, *enemy}
			d.PartyIDs, d.EnemyIDs = []string{"self"}, []string{"enemy"}
			d.GuaranteedHit = true
			d.Defeat = nativeDefeatContext(d.TargetContext)
			if calls, err := tc.apply(&s, d, fixedFloatRNG{0}); err != nil || s.actor("self").HP != 0 || s.actor("enemy").HP <= 0 || calls != 1 {
				t.Fatalf("execution = %v, calls = %d, self.HP = %d, enemy.HP = %d", err, calls, s.actor("self").HP, s.actor("enemy").HP)
			}

			// An actor fallen at entry strikes nobody.
			s, d = damageFixture()
			s.actor("self").HP = 0
			d.GuaranteedHit = true
			if calls, err := tc.apply(&s, d, fixedFloatRNG{0}); err != nil || calls != 0 {
				t.Fatalf("fallen entry execution = %v, calls = %d", err, calls)
			}
		})
	}
}

func TestRosterBarrageCarriesHelperAgilityAndActorDeath(t *testing.T) {
	const id = "job-65-barrage"
	// 1. Confused hit redirected to helper revives/resets helper Agility (10 -> 500), making later hits lethal.
	s, c := rosterFixture()
	helperID := addRosterHelper(t, &s, &c, 65)
	player, helper, enemy := s.actor("player"), s.actor(helperID), s.actor("enemy")
	player.Status = StatusConfusion
	helper.HP, helper.Agility, helper.Defense, helper.BaseStats.Agility = 1, 10, 0, 500
	helper.Temporary = TemporaryRevival
	enemy.HP, enemy.MaxHP, enemy.Defense = 100, 100, 0
	c.GuaranteedHit = true
	rng := &targetRNG{t: t}
	admitRosterDamage(&s, &c)
	s.actor("player").HP, s.actor("player").MaxHP = 2000, 2000
	// Hit count draw 0 -> 3 hits; each confused non-self hit draws target twice plus damage variance, and TemporaryRevival draws once.
	applyRNG := &targetRNG{t: t, draws: []float64{0, .9, .9, 0, 0, .5, .5, 0, .5, .5, 0}}
	if _, err := s.ApplyRoster(&c, id, "", applyRNG); err != nil || s.actor(helperID).Agility != 500 || s.actor("enemy").HP != 0 || c.DamageCalls < 2 {
		t.Fatalf("post-reset execution = %v, helper AG = %d, enemy HP = %d, calls = %d", err, s.actor(helperID).Agility, s.actor("enemy").HP, c.DamageCalls)
	}
	applyRNG.done()

	// 2. A helper felled without revival strikes with its reset Agility (10 -> 500).
	s, c = rosterFixture()
	helperID = addRosterHelper(t, &s, &c, 65)
	s.actor("player").Status = StatusConfusion
	helper = s.actor(helperID)
	helper.HP, helper.Agility, helper.Defense, helper.BaseStats.Agility = 1, 10, 0, 500
	enemy = s.actor("enemy")
	enemy.HP, enemy.MaxHP, enemy.Defense = 900, 900, 0
	c.GuaranteedHit = true
	admitRosterDamage(&s, &c)
	s.actor("player").HP, s.actor("player").MaxHP = 2000, 2000
	// Hit count draw 0 -> 3 hits: hit 1 kills helper (.9, .9, 0 -> AG=500, HP=0), hits 2-3 hit enemy (.5, .5, 0 each).
	deadHelperRNG := &targetRNG{t: t, draws: []float64{0, .9, .9, 0, .5, .5, 0, .5, .5, 0}}
	if _, err := s.ApplyRoster(&c, id, "", deadHelperRNG); err != nil || s.actor(helperID).HP != 0 || s.actor(helperID).Agility != 500 || s.actor("enemy").HP != 0 || c.DamageCalls != 3 {
		t.Fatalf("dead-helper execution = %v, helper HP/AG = %d/%d, enemy HP = %d, calls = %d", err, s.actor(helperID).HP, s.actor(helperID).Agility, s.actor("enemy").HP, c.DamageCalls)
	}
	deadHelperRNG.done()

	// 3. Reflected first hit defeating the effect actor stops subsequent hits without triggering second item-212 strike.
	s, c = rosterFixture()
	helperID = addRosterHelper(t, &s, &c, 65)
	player, helper, enemy = s.actor("player"), s.actor(helperID), s.actor("enemy")
	player.HP, player.Attack = 1, 200
	player.ItemDefinitionIDs = []string{"item-212"}
	helper.Agility = 250
	enemy.HP, enemy.MaxHP, enemy.Defense = 500, 500, 0
	enemy.Temporary = TemporaryReflectAttack
	c.GuaranteedHit = true
	c.Defeat = nativeDefeatContext(c.TargetContext)
	if _, err := s.ApplyRoster(&c, id, "", fixedFloatRNG{0}); err != nil || s.actor("player").HP != 0 || s.actor("enemy").HP <= 0 || c.DamageCalls != 1 {
		t.Fatalf("actor-death execution = %v, player.HP = %d, enemy.HP = %d, calls = %d", err, s.actor("player").HP, s.actor("enemy").HP, c.DamageCalls)
	}

	// 4. Entry guards: fallen helper and already-fallen actor emit zero hits.
	s, c = rosterFixture()
	helperID = addRosterHelper(t, &s, &c, 65)
	s.actor(helperID).HP = 0
	c.GuaranteedHit = true
	c.Defeat = nativeDefeatContext(c.TargetContext)
	if r, err := s.ApplyRoster(&c, id, "", rng); err != nil || r.Applied || c.DamageCalls != 0 {
		t.Fatalf("fallen helper execution = %+v %v calls=%d", r, err, c.DamageCalls)
	}
	rng.done()

	s, c = rosterFixture()
	helperID = addRosterHelper(t, &s, &c, 65)
	s.actor("player").HP = 0
	s.actor(helperID).HP = 50
	c.GuaranteedHit = true
	c.Defeat = nativeDefeatContext(c.TargetContext)
	countRNG := &targetRNG{t: t, draws: []float64{0}}
	if r, err := s.ApplyRoster(&c, id, "", countRNG); err != nil || r.Applied || c.DamageCalls != 0 {
		t.Fatalf("fallen actor execution = %+v %v calls=%d", r, err, c.DamageCalls)
	}
	countRNG.done()
}
