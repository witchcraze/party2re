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
	want := []damageSurvival{{10, ""}, {1, TemporaryRevival}}
	if got := admission.carriedRevivalPaths(projected.actor("enemy")); !reflect.DeepEqual(got, want) {
		t.Fatalf("after first hit: paths = %+v, want %+v", got, want)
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
