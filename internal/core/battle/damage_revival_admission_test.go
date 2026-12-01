package battle

import (
	"errors"
	"reflect"
	"testing"
)

func TestFourStrikesAdmitsDefeatAfterTemporaryRevival(t *testing.T) {
	for _, guaranteed := range []bool{true, false} {
		s, damage := damageFixture()
		s.actor("self").Attack = 500
		enemy := s.actor("enemy")
		enemy.HP, enemy.MaxHP, enemy.Temporary = 1, 100, TemporaryRevival
		damage.GuaranteedHit = guaranteed
		denied := errors.New("defeat reward refused")
		damage.Defeat = rejectingDefeat(damage.TargetContext, denied)
		damage.Defeat.Rewards.Apply = func(*LifetimeState, TargetContext, string) error {
			t.Fatal("rejected action applied a reward")
			return nil
		}
		c := HighPowerContext{DamageContext: damage, Arguments: []string{"enemy"}}
		before := reloadLifetime(t, s)
		const skill = "job-47-entry-4"
		if err := s.ValidateHighPower(&c, skill, &targetRNG{t: t}); !errors.Is(err, denied) {
			t.Fatalf("guaranteed=%t: validation = %v, want %v", guaranteed, err, denied)
		}
		if err := s.ApplyHighPower(&c, skill, &targetRNG{t: t}); !errors.Is(err, denied) {
			t.Fatalf("guaranteed=%t: execution = %v, want %v", guaranteed, err, denied)
		}
		if !reflect.DeepEqual(s, before) || c.DamageCalls != 0 || !reflect.DeepEqual(c.Arguments, Arguments{"enemy"}) {
			t.Fatalf("guaranteed=%t: state unchanged = %t, calls = %d, arguments = %v", guaranteed, reflect.DeepEqual(s, before), c.DamageCalls, c.Arguments)
		}

		rewards := 0
		c.Defeat = rewardedDefeat(c.TargetContext, func(id string) error {
			if id != "enemy" {
				t.Fatalf("reward target = %q", id)
			}
			rewards++
			return nil
		})
		if err := s.ValidateHighPower(&c, skill, &targetRNG{t: t}); err != nil || rewards != 0 || !reflect.DeepEqual(s, before) || c.DamageCalls != 0 {
			t.Fatalf("guaranteed=%t: validation = %v, rewards = %d, calls = %d", guaranteed, err, rewards, c.DamageCalls)
		}
		if err := s.ApplyHighPower(&c, skill, fixedFloatRNG{.4}); err != nil || enemy.HP != 0 || enemy.Temporary != "" || c.DamageCalls != 2 || rewards != 1 {
			t.Fatalf("guaranteed=%t: execution = %v, HP = %d, temporary = %q, rewards = %d, calls = %d", guaranteed, err, enemy.HP, enemy.Temporary, rewards, c.DamageCalls)
		}
	}
}

func TestDamageAdmissionRetainsUnspentRevivalOnMiss(t *testing.T) {
	s, c := damageFixture()
	enemy := s.actor("enemy")
	enemy.HP, enemy.MaxHP, enemy.Temporary = 1, 100, TemporaryRevival
	c.Defeat = rejectingDefeat(c.TargetContext, errors.New("unexpected defeat reward"))
	strong := dualAgilityEffect("enemy", 500, CategoryPhysical, false)
	weak := dualAgilityEffect("enemy", 5, CategoryMagic, true)
	if err := s.ValidateDamage(&c, strong, &targetRNG{t: t}); err != nil {
		t.Fatal(err)
	}
	projected, admission := s.callbackCopy(), c
	if err := projected.admitDamageSequence(&admission, []TargetEffect{strong}, &targetRNG{t: t}); err != nil {
		t.Fatal(err)
	}
	got := admission.carriedRevivalPaths(projected.actor("enemy"))
	if len(got) != 2 || got[0].actor.HP != 10 || got[0].actor.Temporary != "" || got[1].actor.HP != 1 || got[1].actor.Temporary != TemporaryRevival {
		t.Fatalf("after first hit: paths = %+v", got)
	}
	if err := projected.admitDamageSequence(&admission, []TargetEffect{weak}, &targetRNG{t: t}); err != nil {
		t.Fatal(err)
	}
	// The strong hit can revive the target to 10 HP. If it misses, the weak
	// hit revives the target instead. Neither sequence reaches rewards.
	for _, draws := range [][]float64{{0, .5, 0, 0}, {.99}} {
		p, child := s.callbackCopy(), c
		rng := &targetRNG{t: t, draws: draws}
		if _, err := p.ApplyDamage(&child, strong, rng); err != nil {
			t.Fatal(err)
		}
		rng.done()
		if _, err := p.ApplyDamage(&child, weak, fixedFloatRNG{}); err != nil {
			t.Fatal(err)
		}
		wantHP := 6
		if draws[0] == .99 {
			wantHP = 10
		}
		if target := p.actor("enemy"); target.HP != wantHP || target.Temporary != "" || child.DamageCalls != 2 {
			t.Fatalf("draws=%v: HP = %d, temporary = %q, calls = %d", draws, target.HP, target.Temporary, child.DamageCalls)
		}
	}
}

func TestFourStrikesUsesPostResetDefenseAfterTemporaryRevival(t *testing.T) {
	const skill = "job-47-entry-4"
	for _, guaranteed := range []bool{true, false} {
		s, damage := damageFixture()
		s.actor("self").Attack = 500
		enemy := s.actor("enemy")
		enemy.HP, enemy.MaxHP, enemy.Temporary = 1, 100, TemporaryRevival
		enemy.Defense, enemy.BaseStats.Defense = 999, 100
		damage.GuaranteedHit = guaranteed
		denied := errors.New("defeat reward refused")
		damage.Defeat = rejectingDefeat(damage.TargetContext, denied)
		damage.Defeat.Rewards.Apply = func(*LifetimeState, TargetContext, string) error {
			t.Fatal("rejected action applied a reward")
			return nil
		}
		c := HighPowerContext{DamageContext: damage, Arguments: []string{"enemy"}}
		before := reloadLifetime(t, s)
		if err := s.ValidateHighPower(&c, skill, &targetRNG{t: t}); !errors.Is(err, denied) {
			t.Fatalf("guaranteed=%t: validation = %v, want %v", guaranteed, err, denied)
		}
		if err := s.ApplyHighPower(&c, skill, &targetRNG{t: t}); !errors.Is(err, denied) {
			t.Fatalf("guaranteed=%t: execution = %v, want %v", guaranteed, err, denied)
		}
		if !reflect.DeepEqual(s, before) || c.DamageCalls != 0 || !reflect.DeepEqual(c.Arguments, Arguments{"enemy"}) {
			t.Fatalf("guaranteed=%t: state unchanged = %t, calls = %d, arguments = %v", guaranteed, reflect.DeepEqual(s, before), c.DamageCalls, c.Arguments)
		}

		rewards := 0
		c.Defeat = rewardedDefeat(c.TargetContext, func(id string) error {
			if id != "enemy" {
				t.Fatalf("reward target = %q", id)
			}
			rewards++
			return nil
		})
		if err := s.ValidateHighPower(&c, skill, &targetRNG{t: t}); err != nil || rewards != 0 || !reflect.DeepEqual(s, before) || c.DamageCalls != 0 {
			t.Fatalf("guaranteed=%t: validation = %v, rewards = %d, calls = %d", guaranteed, err, rewards, c.DamageCalls)
		}
		if err := s.ApplyHighPower(&c, skill, fixedFloatRNG{.4}); err != nil || enemy.HP != 0 || enemy.Temporary != "" || enemy.Defense != 100 || c.DamageCalls != 2 || rewards != 1 {
			t.Fatalf("guaranteed=%t: execution = %v, HP = %d, temporary = %q, defense = %d, rewards = %d, calls = %d", guaranteed, err, enemy.HP, enemy.Temporary, enemy.Defense, rewards, c.DamageCalls)
		}

		// Reset raising defense makes subsequent hits nonlethal.
		s, damage = damageFixture()
		s.actor("self").Attack = 500
		enemy = s.actor("enemy")
		enemy.HP, enemy.MaxHP, enemy.Temporary = 1, 100, TemporaryRevival
		enemy.Defense, enemy.BaseStats.Defense = 10, 999
		damage.GuaranteedHit = guaranteed
		damage.Defeat = rejectingDefeat(damage.TargetContext, denied)
		c = HighPowerContext{DamageContext: damage, Arguments: []string{"enemy"}}
		if err := s.ValidateHighPower(&c, skill, &targetRNG{t: t}); err != nil {
			t.Fatalf("guaranteed=%t raised defense validation = %v", guaranteed, err)
		}
		if err := s.ApplyHighPower(&c, skill, fixedFloatRNG{.4}); err != nil || enemy.HP <= 0 || enemy.Defense != 999 || enemy.Temporary != "" {
			t.Fatalf("guaranteed=%t raised defense execution = %v, HP = %d, defense = %d, temporary = %q", guaranteed, err, enemy.HP, enemy.Defense, enemy.Temporary)
		}

		// Unreachable reset keeps the action accepted even when rewards reject.
		s, damage = damageFixture()
		s.actor("self").Attack = 500
		enemy = s.actor("enemy")
		enemy.HP, enemy.MaxHP, enemy.Temporary = 200, 200, TemporaryRevival
		enemy.Defense, enemy.BaseStats.Defense = 999, 100
		damage.GuaranteedHit = guaranteed
		damage.Defeat = rejectingDefeat(damage.TargetContext, denied)
		c = HighPowerContext{DamageContext: damage, Arguments: []string{"enemy"}}
		if err := s.ValidateHighPower(&c, skill, &targetRNG{t: t}); err != nil {
			t.Fatalf("guaranteed=%t unreachable reset validation = %v", guaranteed, err)
		}
		if err := s.ApplyHighPower(&c, skill, fixedFloatRNG{.4}); err != nil || enemy.HP <= 0 || enemy.Defense != 999 || enemy.Temporary != TemporaryRevival {
			t.Fatalf("guaranteed=%t unreachable reset execution = %v, HP = %d, defense = %d, temporary = %q", guaranteed, err, enemy.HP, enemy.Defense, enemy.Temporary)
		}
	}
}

func TestFourStrikesAdmitsDefeatAfterDepletedAutomaticRevival(t *testing.T) {
	const skill = "job-47-entry-4"
	cases := []struct {
		name  string
		setup func(*LifetimeActor)
		check func(*testing.T, *LifetimeActor)
	}{
		{
			name: "item193",
			setup: func(enemy *LifetimeActor) {
				enemy.ItemDefinitionIDs = []string{"item-193"}
				enemy.Gear = &BattleGearStats{AccessoryID: "item-193"}
			},
			check: func(t *testing.T, enemy *LifetimeActor) {
				t.Helper()
				if hasItem(enemy.ItemDefinitionIDs, "item-193") || enemy.Gear.AccessoryID != "" {
					t.Fatalf("item-193 remained: items=%v accessory=%q", enemy.ItemDefinitionIDs, enemy.Gear.AccessoryID)
				}
			},
		},
		{
			name: "item260",
			setup: func(enemy *LifetimeActor) {
				enemy.ItemDefinitionIDs = []string{"item-260"}
				enemy.Gear = &BattleGearStats{AccessoryID: "item-260"}
			},
			check: func(t *testing.T, enemy *LifetimeActor) {
				t.Helper()
				if !hasAbility(enemy.Abilities, "cursed") {
					t.Fatalf("expected cursed ability, got %v", enemy.Abilities)
				}
			},
		},
		{
			name: "pharaoh",
			setup: func(enemy *LifetimeActor) {
				enemy.Abilities = []string{"pharaoh"}
				enemy.MP, enemy.MaxMP = 40, 100
			},
			check: func(t *testing.T, enemy *LifetimeActor) {
				t.Helper()
				if enemy.MP != 20 {
					t.Fatalf("pharaoh MP = %d, want 20", enemy.MP)
				}
			},
		},
		{
			name: "item161-tension",
			setup: func(enemy *LifetimeActor) {
				enemy.ItemDefinitionIDs = []string{"item-161"}
				enemy.Gear = &BattleGearStats{AccessoryID: "item-161"}
				enemy.Tension = 8
			},
			check: func(t *testing.T, enemy *LifetimeActor) {
				t.Helper()
				if enemy.Tension != 1 {
					t.Fatalf("tension = %v, want 1", enemy.Tension)
				}
			},
		},
	}
	for _, tc := range cases {
		for _, guaranteed := range []bool{true, false} {
			t.Run(tc.name, func(t *testing.T) {
				s, damage := damageFixture()
				s.actor("self").Attack = 500
				enemy := s.actor("enemy")
				enemy.HP, enemy.MaxHP = 1, 100
				tc.setup(enemy)
				damage.GuaranteedHit = guaranteed
				denied := errors.New("defeat reward refused")
				damage.Defeat = rejectingDefeat(damage.TargetContext, denied)
				damage.Defeat.Rewards.Apply = func(*LifetimeState, TargetContext, string) error {
					t.Fatal("rejected action applied a reward")
					return nil
				}
				c := HighPowerContext{DamageContext: damage, Arguments: []string{"enemy"}}
				before := reloadLifetime(t, s)
				if err := s.ValidateHighPower(&c, skill, &targetRNG{t: t}); !errors.Is(err, denied) {
					t.Fatalf("guaranteed=%t: validation = %v, want %v", guaranteed, err, denied)
				}
				if err := s.ApplyHighPower(&c, skill, &targetRNG{t: t}); !errors.Is(err, denied) {
					t.Fatalf("guaranteed=%t: execution = %v, want %v", guaranteed, err, denied)
				}
				if !reflect.DeepEqual(s, before) || c.DamageCalls != 0 || !reflect.DeepEqual(c.Arguments, Arguments{"enemy"}) {
					t.Fatalf("guaranteed=%t: state mutated or calls=%d", guaranteed, c.DamageCalls)
				}

				rewards := 0
				c.Defeat = rewardedDefeat(c.TargetContext, func(id string) error {
					if id != "enemy" {
						t.Fatalf("reward target = %q", id)
					}
					rewards++
					return nil
				})
				if err := s.ValidateHighPower(&c, skill, &targetRNG{t: t}); err != nil || rewards != 0 || !reflect.DeepEqual(s, before) || c.DamageCalls != 0 {
					t.Fatalf("guaranteed=%t: validation = %v, rewards = %d, calls = %d", guaranteed, err, rewards, c.DamageCalls)
				}
				if err := s.ApplyHighPower(&c, skill, fixedFloatRNG{.4}); err != nil || enemy.HP != 0 || c.DamageCalls != 2 || rewards != 1 {
					t.Fatalf("guaranteed=%t: execution = %v, HP = %d, rewards = %d, calls = %d", guaranteed, err, enemy.HP, rewards, c.DamageCalls)
				}
				tc.check(t, enemy)
			})
		}
	}
}

func TestDamageAdmissionAutomaticRevivalSurvivingAndOrderedPaths(t *testing.T) {
	denied := errors.New("unexpected defeat reward")

	// Pharaoh with enough MP to revive twice survives a two-hit sequence.
	s, c := damageFixture()
	s.actor("self").Attack = 500
	enemy := s.actor("enemy")
	enemy.HP, enemy.MaxHP = 1, 100
	enemy.Abilities = []string{"pharaoh"}
	enemy.MP, enemy.MaxMP = 80, 100
	c.GuaranteedHit = true
	c.Defeat = rejectingDefeat(c.TargetContext, denied)
	hit := dualAgilityEffect("enemy", 500, CategoryPhysical, false)
	if err := s.validateRepeatedDamage(&c, hit, 2, &targetRNG{t: t}); err != nil {
		t.Fatalf("pharaoh 2-hit validation = %v", err)
	}
	for range 2 {
		if _, err := s.ApplyDamage(&c, hit, fixedFloatRNG{}); err != nil {
			t.Fatal(err)
		}
	}
	if enemy.HP != 100 || enemy.MP != 20 {
		t.Fatalf("pharaoh 2-hit result: HP = %d, MP = %d", enemy.HP, enemy.MP)
	}

	// Curse revival's +300 defense makes subsequent 100-AT strikes nonlethal.
	s, c = damageFixture()
	s.actor("self").Attack = 100
	enemy = s.actor("enemy")
	enemy.HP, enemy.MaxHP = 1, 100
	enemy.ItemDefinitionIDs = []string{"item-260"}
	enemy.Gear = &BattleGearStats{AccessoryID: "item-260"}
	c.GuaranteedHit = true
	c.Defeat = rejectingDefeat(c.TargetContext, denied)
	hpCtx := HighPowerContext{DamageContext: c, Arguments: []string{"enemy"}}
	if err := s.ValidateHighPower(&hpCtx, "job-47-entry-4", &targetRNG{t: t}); err != nil {
		t.Fatalf("curse defense boost validation = %v", err)
	}
	if err := s.ApplyHighPower(&hpCtx, "job-47-entry-4", fixedFloatRNG{}); err != nil || enemy.HP <= 0 || enemy.Defense != 400 || !hasAbility(enemy.Abilities, "cursed") {
		t.Fatalf("curse defense boost execution = %v, HP = %d, defense = %d, abilities = %v", err, enemy.HP, enemy.Defense, enemy.Abilities)
	}

	// Temporary revival runs before item-193: 2 hits stay revivable, 4 hits reach defeat.
	s, c = damageFixture()
	s.actor("self").Attack = 500
	enemy = s.actor("enemy")
	enemy.HP, enemy.MaxHP, enemy.Temporary = 1, 100, TemporaryRevival
	enemy.ItemDefinitionIDs = []string{"item-193"}
	enemy.Gear = &BattleGearStats{AccessoryID: "item-193"}
	c.GuaranteedHit = true
	c.Defeat = rejectingDefeat(c.TargetContext, denied)
	if err := s.validateRepeatedDamage(&c, hit, 2, &targetRNG{t: t}); err != nil {
		t.Fatalf("temporary + item193 2-hit validation = %v", err)
	}
	hpCtx = HighPowerContext{DamageContext: c, Arguments: []string{"enemy"}}
	if err := s.ValidateHighPower(&hpCtx, "job-47-entry-4", &targetRNG{t: t}); !errors.Is(err, denied) {
		t.Fatalf("temporary + item193 4-hit validation = %v, want %v", err, denied)
	}
}
