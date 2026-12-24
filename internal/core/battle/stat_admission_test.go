package battle

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/core/random"
)

func TestValidatePartyStat(t *testing.T) {
	for _, tc := range []struct {
		name       string
		stat       BattleStat
		down       bool
		status     string
		prepare    func(*LifetimeState, *EffectContext)
		wantErr    error
		wantTarget string
		wantAttack int
	}{
		{name: "raise party", stat: StatAttack, wantTarget: "ally", wantAttack: 175},
		{name: "lower enemies", stat: StatAttack, down: true, wantTarget: "enemy", wantAttack: 113},
		{name: "unsupported raise", stat: StatMP, wantErr: ErrUnsupportedEffect},
		{name: "unsupported reduction", stat: "unknown", down: true, wantErr: ErrUnsupportedEffect},
		{name: "sealed raise", stat: StatAttack, status: StatusMagicSeal},
		{name: "sealed reduction", stat: StatAttack, down: true, status: StatusMagicSeal},
		{name: "empty enemies", stat: StatAttack, down: true, prepare: func(_ *LifetimeState, c *EffectContext) {
			c.MemberOnlyIDs, c.EnemyIDs = c.EnemyIDs, nil
		}},
		{name: "empty swapped party", stat: StatAttack, prepare: func(_ *LifetimeState, c *EffectContext) {
			c.sideSwapOriginID = c.ActorID
			c.MemberOnlyIDs, c.EnemyIDs, c.PartyIDs = c.EnemyIDs, c.PartyIDs, nil
		}},
		{name: "missing caster side", stat: StatAttack, wantErr: ErrInvalidParticipant, prepare: func(_ *LifetimeState, c *EffectContext) {
			c.PartyIDs = nil
		}},
		{name: "reachable item201 hook", stat: StatAgility, prepare: func(s *LifetimeState, c *EffectContext) {
			s.actor("ally").ItemDefinitionIDs = []string{"item-201"}
			c.Damage = func(TargetContext, TargetEffect, random.Generator) error {
				t.Fatal("admission called damage hook")
				return nil
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, c := recoveryFixture()
			s.actor(c.ActorID).Status = StatusEffect(tc.status)
			s.actor("fallen").ItemDefinitionIDs = []string{"item-166"}
			c.DamageCalls, c.HealCalls, c.TensionCalls = 2, 3, 4
			if tc.prepare != nil {
				tc.prepare(&s, &c)
			}
			beforeState := reloadLifetime(t, s)
			beforeContext := c
			beforeContext.PartyIDs, beforeContext.EnemyIDs = slices.Clone(c.PartyIDs), slices.Clone(c.EnemyIDs)
			beforeContext.MemberOnlyIDs = slices.Clone(c.MemberOnlyIDs)
			beforeContext.Damage = nil
			c.targetResources = func(TargetResolution) { t.Fatal("admission wrote resources") }
			rng := &targetRNG{t: t}

			err := s.ValidatePartyStat(&c, .25, CategoryMagic, tc.stat, tc.down, rng)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("admission error = %v, want %v", err, tc.wantErr)
			}
			rng.done()
			afterContext := c
			afterContext.Damage, afterContext.targetResources = nil, nil
			if !reflect.DeepEqual(s, beforeState) || !reflect.DeepEqual(afterContext, beforeContext) {
				t.Fatal("admission changed state or context")
			}
			if c.Damage != nil {
				return
			}

			c.targetResources = nil
			if tc.status != "" {
				rng.draws = []float64{.25}
			}
			results, err := s.ApplyPartyStat(&c, .25, CategoryMagic, tc.stat, tc.down, rng)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("apply error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantTarget == "" {
				if len(results) != 0 {
					t.Fatalf("expected no effects, got %v", results)
				}
			} else if got := s.actor(tc.wantTarget).Attack; got != tc.wantAttack {
				t.Fatalf("%s attack = %d, want %d", tc.wantTarget, got, tc.wantAttack)
			}
			rng.done()
		})
	}
}

func TestItem201DamageCounterControlsFollowingEffects(t *testing.T) {
	for _, item := range []string{"item-239", "item-256"} {
		for _, counted := range []bool{false, true} {
			t.Run(item+map[bool]string{false: "/early return", true: "/counted"}[counted], func(t *testing.T) {
				s, c := recoveryFixture()
				s.actor("ally").ItemDefinitionIDs = []string{"item-201"}
				s.actor("self").ItemDefinitionIDs = []string{item}
				called := 0
				c.Damage = func(ctx TargetContext, hit TargetEffect, rng random.Generator) error {
					called++
					if c.DamageCalls != 0 || s.actor("ally").Agility != 175 || hit.Payload.Number != 87.5 {
						t.Fatal(c, hit, s)
					}
					// The damage owner counts after target/zero gates, even for a miss.
					if counted {
						c.DamageCalls++
					}
					return nil
				}
				rng := &targetRNG{t: t}
				r, err := s.ApplyStatUp(&c, TargetEffect{TargetID: "ally", Payload: CallbackPayload{Number: .25}}, StatAgility, rng)
				wantCount := 0
				if counted {
					wantCount = 1
				}
				if err != nil || !r.Applied || called != 1 || c.DamageCalls != wantCount {
					t.Fatal(r, err, called, c)
				}
				if item != "item-239" || !counted {
					rng.draws = []float64{0}
				}
				heal, err := s.ApplyHealing(&c, TargetEffect{TargetID: "ally", Payload: CallbackPayload{Number: 100}}, rng)
				if err != nil || heal.Applied != (item != "item-239" || !counted) {
					t.Fatal(heal, err)
				}
				wantSplash := item == "item-256" && !counted
				if (len(heal.IncidentalHealing) > 0) != wantSplash || (c.PartyHealCalls > 0) != wantSplash || c.DamageCalls != wantCount {
					t.Fatal(heal, c)
				}
				rng.done()
			})
		}
	}
}

func TestStatUpAdmissionNoEffectGuards(t *testing.T) {
	for _, item := range []string{"item-201", "item-205"} {
		stat := StatAgility
		if item == "item-205" {
			stat = StatDefense
		}
		for _, tc := range []struct {
			name, target, capItem string
			value                 int
			bound, zero, reject   bool
			additional            bool
		}{
			{name: "at 2.5 cap", target: "ally", value: 250},
			{name: "above 2.5 cap", target: "ally", value: 251},
			{name: "below 2.5 cap", target: "ally", value: 249, reject: true},
			{name: "at 3 cap", target: "self", capItem: "item-164", value: 300},
			{name: "below 3 cap", target: "self", capItem: "item-164", value: 299, reject: true},
			{name: "2.5 is below self 3 cap", target: "self", capItem: "item-164", value: 250, reject: true},
			{name: "cap item on actor does not raise ally cap", target: "ally", capItem: "item-164", value: 250},
			{name: "183 at 3 cap", target: "self", capItem: "item-183", value: 300},
			{name: "183 raises only AG cap", target: "self", capItem: "item-183", value: 299, reject: stat == StatAgility},
			{name: "bound", target: "ally", value: 150, bound: true},
			{name: "zero power", target: "ally", value: 150, zero: true},
			{name: "additional effect at cap", target: "ally", value: 250, additional: true},
		} {
			t.Run(item+"/"+tc.name, func(t *testing.T) {
				s, c := recoveryFixture()
				a := s.actor(tc.target)
				a.ItemDefinitionIDs = []string{item}
				*s.actor(tc.target).currentStat(stat) = tc.value
				if tc.capItem != "" {
					s.actor("self").ItemDefinitionIDs = append(s.actor("self").ItemDefinitionIDs, tc.capItem)
				}
				if tc.bound {
					a.Status = StatusSabaku
				}
				c.AdditionalEffect = tc.additional
				power := .25
				if tc.zero {
					power = 0
				}
				before := reloadLifetime(t, s)
				rng := &targetRNG{t: t}
				r, err := s.ApplyStatUp(&c, TargetEffect{TargetID: tc.target, Payload: CallbackPayload{Number: power}}, stat, rng)
				if tc.reject {
					if !errors.Is(err, ErrUnsupportedEffect) {
						t.Fatal(r, err, c)
					}
				} else if err != nil || r.Applied || r.Returned != (!tc.zero && !tc.additional) || !samePersisted(s, before) {
					t.Fatal(r, err, c)
				}
				rng.done()
			})
		}
	}
}

func TestStatUpAdmissionZeroPathsPreserveModifierOrder(t *testing.T) {
	for _, item := range []string{"item-201", "item-205"} {
		for _, guard := range []string{"null magic", "darkness", "239 after 186", "fallen cover"} {
			t.Run(item+"/"+guard, func(t *testing.T) {
				s, c := recoveryFixture()
				stat := StatAgility
				if item == "item-205" {
					stat = StatDefense
				}
				s.actor("ally").ItemDefinitionIDs = []string{item}
				e := TargetEffect{TargetID: "ally", Category: CategoryMagic, Payload: CallbackPayload{Number: .25}}
				rng := &targetRNG{t: t}
				switch guard {
				case "null magic":
					s.actor("ally").Temporary = TemporaryNullMagic
				case "darkness":
					s.Fields.Default = "darkness"
				case "239 after 186":
					s.actor("self").ItemDefinitionIDs = []string{"item-186", "item-239"}
					c.DamageCalls = 1
					// Tool healing still runs before239 zeros the stat-up power.
					rng.draws = []float64{0}
				case "fallen cover":
					s.actor("ally").Temporary = TemporaryCover
					s.actor("fallen").Temporary = TemporaryCovering
					s.actor("fallen").ItemDefinitionIDs = []string{item}
				}
				before := reloadLifetime(t, s)
				r, err := s.ApplyStatUp(&c, e, stat, rng)
				if err != nil || r.Applied || r.Returned {
					t.Fatal(r, err, c)
				}
				if guard == "239 after 186" {
					if len(r.IncidentalHealing) != 1 || r.IncidentalHealing[0].Delta != 22 || s.actor("ally").HP != 122 || *s.actor("ally").currentStat(stat) != 150 {
						t.Fatal(r, s)
					}
				} else if s.narration = nil; !reflect.DeepEqual(s, before) { // reactions narrate without changing state
					t.Fatal(r, s)
				}
				rng.done()
			})
		}
	}
}
