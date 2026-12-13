package battle

import (
	"reflect"
	"testing"
)

func kinds(facts []Narration) []NarrationKind {
	var out []NarrationKind
	for _, f := range facts {
		out = append(out, f.Kind)
	}
	return out
}

func wantKinds(t *testing.T, facts []Narration, want ...NarrationKind) {
	t.Helper()
	if got := kinds(facts); !reflect.DeepEqual(got, want) {
		t.Fatalf("narration %v, want %v (%+v)", got, want, facts)
	}
}

func narrationDamageFixture() (LifetimeState, DamageContext) {
	s, c := damageFixture()
	c.GuaranteedHit = true
	admitDamage(&c)
	return s, c
}

func TestDamageNarratesHitThenDefeat(t *testing.T) {
	s, c := narrationDamageFixture()
	s.actor("enemy").HP = 1
	r, err := s.ApplyDamage(&c, TargetEffect{TargetID: "enemy", Category: CategoryPhysical, Payload: CallbackPayload{Number: 200}}, fixedFloatRNG{.5})
	if err != nil {
		t.Fatal(err)
	}
	facts := s.TakeNarration()
	wantKinds(t, facts, NarrateDamage, NarrateDefeated)
	if facts[0].Target != "enemy" || facts[0].Amount != r.Amount || facts[1].Target != "enemy" {
		t.Fatal(facts, r)
	}
	if s.TakeNarration() != nil {
		t.Fatal("take must clear the facts")
	}
}

func TestAreaDamageNarratesEachHitInRosterOrder(t *testing.T) {
	s, c := narrationDamageFixture()
	s.actor("enemy").HP = 1000
	second := s.actor("enemy").Clone()
	second.ID = "enemy2"
	s.Actors = append(s.Actors, second)
	c.EnemyIDs = []string{"enemy", "enemy2", "dead_enemy"}
	admitDamage(&c)
	if _, err := s.ApplyAreaDamage(&c, 200, CategoryMagic, false, fixedFloatRNG{.5}); err != nil {
		t.Fatal(err)
	}
	facts := s.TakeNarration()
	wantKinds(t, facts, NarrateDamage, NarrateDamage)
	if facts[0].Target != "enemy" || facts[1].Target != "enemy2" || facts[1].Amount >= facts[0].Amount {
		t.Fatal(facts)
	}
}

func TestDamageNarratesMissAndGuardWithoutDamage(t *testing.T) {
	s, c := narrationDamageFixture()
	c.GuaranteedHit = false
	s.actor("self").Hit = 0
	if _, err := s.ApplyDamage(&c, TargetEffect{TargetID: "enemy", Category: CategoryPhysical, Payload: CallbackPayload{Number: 200}}, fixedFloatRNG{.5}); err != nil {
		t.Fatal(err)
	}
	wantKinds(t, s.TakeNarration(), NarrateMiss)

	s, c = narrationDamageFixture()
	s.actor("enemy").Temporary = TemporaryOneHitDefense
	if _, err := s.ApplyDamage(&c, TargetEffect{TargetID: "enemy", Category: CategoryPhysical, Payload: CallbackPayload{Number: 200}}, fixedFloatRNG{.5}); err != nil {
		t.Fatal(err)
	}
	wantKinds(t, s.TakeNarration(), NarrateGuard)
}

func TestReflectionNarratesBeforeTheRedirectedHit(t *testing.T) {
	s, c := narrationDamageFixture()
	s.actor("enemy").Temporary = TemporaryReflectMagic
	if _, err := s.ApplyDamage(&c, TargetEffect{TargetID: "enemy", Category: CategoryMagic, Payload: CallbackPayload{Number: 100}}, fixedFloatRNG{.5}); err != nil {
		t.Fatal(err)
	}
	facts := s.TakeNarration()
	wantKinds(t, facts, NarrateReflect, NarrateDamage)
	if facts[0].Target != "enemy" || facts[0].Category != CategoryMagic || facts[1].Target != "self" {
		t.Fatal(facts)
	}
}

func TestDefeatThenDeathTimeRevivalNarratesInOrder(t *testing.T) {
	s, c := narrationDamageFixture()
	e := s.actor("enemy")
	e.HP, e.Temporary = 1, TemporaryRevival
	if _, err := s.ApplyDamage(&c, TargetEffect{TargetID: "enemy", Category: CategoryPhysical, Payload: CallbackPayload{Number: 200}}, fixedFloatRNG{.5}); err != nil {
		t.Fatal(err)
	}
	wantKinds(t, s.TakeNarration(), NarrateDamage, NarrateDefeated, NarrateRevived)
	if s.actor("enemy").HP <= 0 {
		t.Fatal("the revival state must revive the target")
	}
}

func TestInstantDeathNarration(t *testing.T) {
	death := TargetEffect{TargetID: "enemy", Payload: CallbackPayload{Symbol: "death"}}
	for _, tc := range []struct {
		name       string
		chance     float64
		hp         int
		tension    float64
		item       string
		additional bool
		want       []NarrationKind
	}{
		{"died", 100, 100, 1, "", false, []NarrationKind{NarrateDied}},
		{"dodged", 0, 100, 1, "", false, []NarrationKind{NarrateDodged}},
		{"dodged silently as an additional effect", 0, 100, 1, "", true, nil},
		{"immune", 100, 1000, 1, "", false, []NarrationKind{NarrateDeathImmune}},
		{"immune silently as an additional effect", 100, 1000, 1, "", true, nil},
		{"shield", 100, 100, 5, "item-161", true, []NarrationKind{NarrateShieldRaise, NarrateDeathImmune}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, c := statusFixture()
			c.Defeat = nativeDefeatContext(c.TargetContext)
			c.AdditionalEffect = tc.additional
			e := s.actor("enemy")
			e.HP, e.Tension, e.Gear = tc.hp, tc.tension, &BattleGearStats{}
			if tc.item != "" {
				e.ItemDefinitionIDs = []string{tc.item}
			}
			if _, err := s.ApplyStatus(&c, death, tc.chance, false, true, fixedFloatRNG{.5}); err != nil {
				t.Fatal(err)
			}
			wantKinds(t, s.TakeNarration(), tc.want...)
		})
	}
}

func TestTensionNarration(t *testing.T) {
	s, c := recoveryFixture()
	level := 99
	c.RequesterLevel = &level
	a := s.actor("self")
	for _, want := range []int{5, 20, 50, 100} {
		if err := s.statTension(&c, a, false, fixedFloatRNG{.99}); err != nil {
			t.Fatal(err)
		}
		facts := s.TakeNarration()
		wantKinds(t, facts, NarrateTension)
		if facts[0].Amount != want {
			t.Fatal(facts, want)
		}
	}
	if err := s.statTension(&c, a, false, fixedFloatRNG{.99}); err != nil {
		t.Fatal(err)
	}
	wantKinds(t, s.TakeNarration(), NarrateTensionMax)
	a.Status = StatusSabaku
	if err := s.statTension(&c, a, false, fixedFloatRNG{.99}); err != nil {
		t.Fatal(err)
	}
	wantKinds(t, s.TakeNarration(), NarrateTensionBound)
}

func TestNarrationSurvivesOnlyPublishedEffects(t *testing.T) {
	s, c := narrationDamageFixture()
	hit := TargetEffect{TargetID: "enemy", Category: CategoryPhysical, Payload: CallbackPayload{Number: 200}}
	if err := s.ValidateDamage(&c, hit, fixedFloatRNG{.5}); err != nil {
		t.Fatal(err)
	}
	if s.TakeNarration() != nil {
		t.Fatal("admission must record nothing")
	}
	// Spare capacity makes the discarded hit write in place, past the
	// snapshot's length.
	s.narration = append(make([]Narration, 0, 8), Narration{Kind: NarrateCritical})
	snap := snapshotState(&s)
	if _, err := s.ApplyDamage(&c, hit, fixedFloatRNG{.5}); err != nil {
		t.Fatal(err)
	}
	snap.restore(&s)
	s.Narrate(Narration{Kind: NarrateMiss, Target: "enemy"})
	wantKinds(t, s.TakeNarration(), NarrateCritical, NarrateMiss)
}

func TestTemporaryReactionsReturnTheirNarration(t *testing.T) {
	for _, tc := range []struct {
		name     string
		tmp      TemporaryEffect
		category CallbackCategory
		draw     float64
		want     []NarrationKind
	}{
		{"cover", TemporaryCover, CategoryPhysical, .5, []NarrationKind{NarrateCover}},
		{"parry", TemporaryDeflect, CategoryPhysical, .99, []NarrationKind{NarrateParry}},
		{"phantom caught", TemporaryPhantom, CategoryMagic, .1, []NarrationKind{NarratePhantom, NarratePhantomCatch}},
		{"null magic", TemporaryNullMagic, CategoryMagic, .5, []NarrationKind{NarrateNullify}},
		{"reduction is silent", TemporaryReduceMagic, CategoryMagic, .5, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, c := targetFixture()
			s.actor("ally").Temporary = tc.tmp
			s.actor("self").Temporary = TemporaryCovering
			r, err := s.ResolveTemporary(c, TargetEffect{TargetID: "ally", Category: tc.category, Payload: CallbackPayload{Number: 10}}, fixedFloatRNG{tc.draw})
			if err != nil {
				t.Fatal(err)
			}
			wantKinds(t, r.Narration, tc.want...)
			if tc.tmp == TemporaryCover && (r.Narration[0].Actor != "self" || r.Narration[0].Target != "ally") {
				t.Fatal(r.Narration)
			}
			if s.TakeNarration() != nil {
				t.Fatal("resolution alone must record nothing")
			}
		})
	}
}

// Recovery, stat and status routines narrate each branch in source order
// (_skill.cgi:9011–9420); an additional effect stays silent on a refusal.
func TestSharedRoutinesNarrateEachBranch(t *testing.T) {
	heal := func(s *LifetimeState, c *EffectContext) error {
		_, err := s.ApplyHealing(c, TargetEffect{TargetID: "ally", Category: CategoryMagic, Payload: CallbackPayload{Number: 100}}, fixedFloatRNG{0})
		return err
	}
	up := func(s *LifetimeState, c *EffectContext) error {
		_, err := s.ApplyStatUp(c, TargetEffect{TargetID: "ally", Payload: CallbackPayload{Number: .5}}, StatAttack, fixedFloatRNG{0})
		return err
	}
	status := func(s *LifetimeState, c *EffectContext) error {
		_, err := s.ApplyStatus(&StatusContext{EffectContext: *c}, TargetEffect{TargetID: "enemy", Payload: CallbackPayload{Symbol: string(StatusSleep)}}, 100, false, false, fixedFloatRNG{0})
		return err
	}
	cure := func(s *LifetimeState, c *EffectContext) error {
		_, err := s.ApplyCure(&StatusContext{EffectContext: *c}, TargetEffect{TargetID: "ally", Payload: CallbackPayload{Symbol: string(StatusSleep)}}, fixedFloatRNG{0})
		return err
	}
	for _, tc := range []struct {
		name  string
		setup func(*LifetimeState, *EffectContext)
		run   func(*LifetimeState, *EffectContext) error
		want  []NarrationKind
	}{
		{"heal", func(*LifetimeState, *EffectContext) {}, heal, []NarrationKind{NarrateHealed}},
		{"heal calms rage first", func(s *LifetimeState, _ *EffectContext) { s.actor("ally").Temporary = TemporaryRage }, heal, []NarrationKind{NarrateRageCleared, NarrateHealed}},
		{"heal splashes", func(s *LifetimeState, _ *EffectContext) { s.actor("self").ItemDefinitionIDs = []string{"item-256"} }, heal, []NarrationKind{NarrateHealed, NarrateHealed}},
		{"sanctuary overflow", func(s *LifetimeState, _ *EffectContext) { s.Fields.Default, s.actor("ally").HP = "sanctuary", 999 }, heal, []NarrationKind{NarrateHealed, NarrateStatDown}},
		{"seal cured", func(s *LifetimeState, _ *EffectContext) { s.actor("self").Status = StatusMagicSeal }, heal, []NarrationKind{NarrateSealCured, NarrateHealed}},
		{"stat up", func(*LifetimeState, *EffectContext) {}, up, []NarrationKind{NarrateStatUp}},
		{"stat capped", func(s *LifetimeState, _ *EffectContext) { s.actor("ally").Attack = 999 }, up, []NarrationKind{NarrateStatCapped}},
		{"stat capped as an additional effect", func(s *LifetimeState, c *EffectContext) {
			s.actor("ally").Attack, c.AdditionalEffect = 999, true
		}, up, nil},
		{"stat bound", func(s *LifetimeState, _ *EffectContext) { s.actor("ally").Status = StatusSabaku }, up, []NarrationKind{NarrateStatBound}},
		{"status", func(*LifetimeState, *EffectContext) {}, status, []NarrationKind{NarrateStatus}},
		{"status immune", func(s *LifetimeState, _ *EffectContext) { s.actor("enemy").MaxHP = 5000 }, status, []NarrationKind{NarrateDeathImmune}},
		{"status immune as an additional effect", func(s *LifetimeState, c *EffectContext) {
			s.actor("enemy").MaxHP, c.AdditionalEffect = 5000, true
		}, status, nil},
		{"cure", func(s *LifetimeState, _ *EffectContext) { s.actor("ally").Status = string(StatusSleep) }, cure, []NarrationKind{NarrateStatusCured}},
		{"cure of nothing", func(*LifetimeState, *EffectContext) {}, cure, []NarrationKind{NarrateNoEffect}},
		{"cure of nothing as an additional effect", func(_ *LifetimeState, c *EffectContext) { c.AdditionalEffect = true }, cure, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, c := recoveryFixture()
			for i := range s.Actors {
				s.Actors[i].Gear, s.Actors[i].MaxHP = &BattleGearStats{}, 999
			}
			s.actor("enemy").NPC = true
			tc.setup(&s, &c)
			if err := tc.run(&s, &c); err != nil {
				t.Fatal(err)
			}
			wantKinds(t, s.TakeNarration(), tc.want...)
		})
	}
	// A seal that holds reports itself and stops the party-wide effect.
	s, c := recoveryFixture()
	s.actor("self").Status = StatusMagicSeal
	if _, err := s.ApplyPartyHealing(&c, 100, CategoryMagic, fixedFloatRNG{.25}); err != nil {
		t.Fatal(err)
	}
	wantKinds(t, s.TakeNarration(), NarrateSealed)
}

// A helper extension reports a helper who is already in the room.
func TestHelperExtensionNarration(t *testing.T) {
	s, c := rosterFixture()
	for _, want := range []NarrationKind{NarrateHelperJoined, NarrateHelperFailed} {
		if _, err := s.ApplyRoster(&c, "extension-244", "", fixedFloatRNG{0}); err != nil {
			t.Fatal(err)
		}
		wantKinds(t, s.TakeNarration(), want)
	}
}

func TestCurseWeakensPerLandedHit(t *testing.T) {
	s, c := narrationDamageFixture()
	s.actor("self").Tension = 1
	a := s.actor("enemy")
	a.HP, a.Curse = 5000, 3
	for _, tc := range []struct{ damage, remaining int }{{299, 3}, {300, 2}, {900, 0}, {600, 0}} {
		previous := a.Curse
		got, err := s.ApplyDamage(&c, dualAgilityEffect(a.ID, float64(tc.damage), CategoryUntyped, true), fixedFloatRNG{1.0 / 3})
		if err != nil || got.Amount != tc.damage || a.Curse != tc.remaining {
			t.Fatal(tc, got, a.Curse, err)
		}
		want := []NarrationKind{NarrateDamage}
		if tc.remaining < previous {
			want = append(want, NarrateCurseWeakened)
		}
		wantKinds(t, s.TakeNarration(), want...)
	}
}
