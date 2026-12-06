package battle

import (
	"errors"
	"testing"
)

// One family-installed hook must reach both damage and status primitives:
// seal_kotowari converts each physical helper to magic with a 3 MP debit.
func TestOwnTargetResourcesReachesDamageAndStatusPrimitives(t *testing.T) {
	s, tc := targetFixture()
	s.Actors, tc.EnemyIDs = s.Actors[:3], nil
	s.Actors[0].MP, s.Actors[0].Abilities = 10, []string{"seal_kotowari"}
	rng := &targetRNG{t: t}
	d := DamageContext{EffectContext: EffectContext{TargetContext: tc}}
	restore := s.ownTargetResources(&d.EffectContext)
	if _, err := s.ApplyDamage(&d, TargetEffect{Category: CategoryPhysical, Payload: CallbackPayload{Number: 100}}, rng); err != nil || s.Actors[0].MP != 7 {
		t.Fatal(s.Actors[0].MP, err)
	}
	st := StatusContext{EffectContext: d.EffectContext}
	st.symbolicConversion = true // as status entries do
	if _, err := s.ApplyStatus(&st, TargetEffect{Category: CategoryPhysical, Payload: CallbackPayload{Symbol: StatusDofuu}}, 100, false, false, rng); err != nil || s.Actors[0].MP != 4 {
		t.Fatal(s.Actors[0].MP, err)
	}
	restore()
	if d.targetResources != nil {
		t.Fatal("hook not restored")
	}
	rng.done()
}

func TestOwnNPCDamageBindsAndRestoresResponsePorts(t *testing.T) {
	setup := func() (LifetimeState, CallbackContext, *DefeatContext, *DefeatContext, *bool) {
		s, tc := targetFixture()
		s.Actors, tc.EnemyIDs = s.Actors[:4], []string{"enemy"}
		for i := range s.Actors {
			s.Actors[i].Gear = &BattleGearStats{}
		}
		s.Actors[0].NPC = true
		outerCalled := false
		outerDefeat := nativeDefeatContext(TargetContext{ActorID: "outer"})
		frameDefeat := nativeDefeatContext(TargetContext{})
		d := &DamageContext{
			EffectContext: EffectContext{
				TargetContext:   TargetContext{ActorID: "self"},
				ActorNPC:        true,
				targetResources: func(TargetResolution) { outerCalled = true },
			},
			Defeat: outerDefeat,
		}
		return s, CallbackContext{TargetContext: tc, Damage: d, Defeat: frameDefeat}, outerDefeat, frameDefeat, &outerCalled
	}
	assertRestored := func(t *testing.T, f CallbackContext, outerDefeat *DefeatContext, outerCalled *bool) {
		t.Helper()
		if f.Damage.Defeat != outerDefeat || f.Damage.AdditionalEffect || *outerCalled {
			t.Fatalf("damage context not restored: defeat=%v additional=%v outerCalled=%v", f.Damage.Defeat == outerDefeat, f.Damage.AdditionalEffect, *outerCalled)
		}
		if f.Damage.TargetContext.ActorID != f.TargetContext.ActorID || len(f.Damage.TargetContext.EnemyIDs) != len(f.TargetContext.EnemyIDs) {
			t.Fatalf("damage TargetContext not updated: %+v", f.Damage.TargetContext)
		}
		f.Damage.targetResources(TargetResolution{})
		if !*outerCalled {
			t.Fatal("targetResources hook not restored")
		}
	}

	t.Run("job406 barrage restores defeat, add-effect and resource hook", func(t *testing.T) {
		s, f, outerDefeat, frameDefeat, outerCalled := setup()
		s.Actors[0].HP, s.Actors[0].MaxHP, s.Actors[0].Hit, s.Actors[0].MP = 1, 1000, 100, 20
		s.Actors[3].Temporary = TemporaryReflectAttack
		rng := &targetRNG{t: t, draws: []float64{0, 0, 0, 0, .5, 0}}

		if err := NPCJob406Definition("npc-job-406-position-2").Execute(&s, &f, rng); err != nil {
			t.Fatal(err)
		}
		if s.Actors[0].HP != 0 {
			t.Fatalf("unexpected actor HP after reflected barrage: %d", s.Actors[0].HP)
		}
		if frameDefeat.TargetContext.ActorID != "self" || outerDefeat.TargetContext.ActorID != "outer" {
			t.Fatalf("defeat ports mixed: frame=%+v outer=%+v", frameDefeat.TargetContext, outerDefeat.TargetContext)
		}
		assertRestored(t, f, outerDefeat, outerCalled)
		rng.done()
	})

	t.Run("job406 roll installs ownTargetResources", func(t *testing.T) {
		s, f, outerDefeat, _, outerCalled := setup()
		s.Actors[0].HP, s.Actors[0].MaxHP, s.Actors[0].MP, s.Actors[0].Defense = 500, 1000, 10, 100
		s.Actors[0].Abilities = []string{"seal_kotowari"}
		s.Actors[3].HP, s.Actors[3].MaxHP = 1, 1000
		rng := &targetRNG{t: t, draws: []float64{0}}

		if err := NPCJob406Definition("npc-job-406-position-1").Execute(&s, &f, rng); err != nil {
			t.Fatal(err)
		}
		if s.Actors[0].MP != 7 || s.Actors[3].HP != 0 {
			t.Fatalf("expected 3 MP debit and defeat: MP=%d enemyHP=%d", s.Actors[0].MP, s.Actors[3].HP)
		}
		assertRestored(t, f, outerDefeat, outerCalled)
		rng.done()
	})

	t.Run("job408", func(t *testing.T) {
		s, f, outerDefeat, frameDefeat, outerCalled := setup()
		s.Actors[0].HP, s.Actors[0].MaxHP, s.Actors[0].MP = 500, 1000, 20
		s.Actors[3].HP, s.Actors[3].MaxHP = 1, 1000
		f.Arguments = []string{"enemy"}
		rng := &targetRNG{t: t, draws: []float64{0}}

		if err := NPCJob408Definition("npc-job-408-position-0").Execute(&s, &f, rng); err != nil {
			t.Fatal(err)
		}
		if s.Actors[3].HP != 0 {
			t.Fatalf("expected enemy defeat, HP=%d", s.Actors[3].HP)
		}
		if frameDefeat.TargetContext.ActorID != "self" || outerDefeat.TargetContext.ActorID != "outer" {
			t.Fatalf("defeat ports mixed: frame=%+v outer=%+v", frameDefeat.TargetContext, outerDefeat.TargetContext)
		}
		assertRestored(t, f, outerDefeat, outerCalled)
		rng.done()
	})
}

func TestWithStatusContextSyncsFactsAndPreservesHooks(t *testing.T) {
	for _, wantErr := range []error{nil, errors.New("boom")} {
		name := "ok"
		if wantErr != nil {
			name = "error"
		}
		t.Run(name, func(t *testing.T) {
			var familyCalls, callerCalls int
			familyHook := func(TargetResolution) { familyCalls++ }
			callerHook := func(TargetResolution) { callerCalls++ }
			defeat := nativeDefeatContext(TargetContext{ActorID: "caller"})

			family := EffectContext{
				TargetContext:   TargetContext{ActorID: "self"},
				DamageCalls:     1,
				targetResources: familyHook,
			}
			status := StatusContext{
				EffectContext: EffectContext{targetResources: callerHook},
				Defeat:        defeat,
			}

			err := withStatusContext(&family, &status, func(sc *StatusContext) error {
				if sc.Defeat != defeat {
					t.Fatalf("Defeat not inherited: got %v, want %v", sc.Defeat, defeat)
				}
				if sc.DamageCalls != 1 {
					t.Fatalf("DamageCalls not inherited: got %d, want 1", sc.DamageCalls)
				}
				sc.targetResources(TargetResolution{})
				if familyCalls != 1 || callerCalls != 0 {
					t.Fatalf("hook mismatch inside fn: family=%d caller=%d", familyCalls, callerCalls)
				}
				sc.DamageCalls++
				sc.HealCalls += 2
				sc.AdditionalEffect = true
				return wantErr
			})
			if !errors.Is(err, wantErr) {
				t.Fatalf("err = %v, want %v", err, wantErr)
			}
			if family.DamageCalls != 2 || family.HealCalls != 2 || !family.AdditionalEffect {
				t.Fatalf("family facts not updated: %+v", family)
			}
			if status.DamageCalls != 2 || status.HealCalls != 2 || !status.AdditionalEffect || status.Defeat != defeat {
				t.Fatalf("status facts/defeat not updated: %+v", status)
			}
			family.targetResources(TargetResolution{})
			if familyCalls != 2 || callerCalls != 0 {
				t.Fatalf("family hook corrupted: family=%d caller=%d", familyCalls, callerCalls)
			}
			status.targetResources(TargetResolution{})
			if callerCalls != 1 || familyCalls != 2 {
				t.Fatalf("status hook not preserved: family=%d caller=%d", familyCalls, callerCalls)
			}
		})
	}
}

func TestFamilyStatusSyncPreservesCallerHook(t *testing.T) {
	setup := func() (LifetimeState, TargetContext, *int, *int, *StatusContext) {
		s, tc := targetFixture()
		s.Actors, tc.EnemyIDs = s.Actors[:4], []string{"enemy"}
		for i := range s.Actors {
			s.Actors[i].Gear = &BattleGearStats{}
		}
		var outerCalls, callerCalls int
		status := &StatusContext{
			EffectContext: EffectContext{targetResources: func(TargetResolution) { callerCalls++ }},
			Defeat:        nativeDefeatContext(tc),
		}
		return s, tc, &outerCalls, &callerCalls, status
	}

	t.Run("late_breath_song job-85-entry-1 preserves Death targetResources", func(t *testing.T) {
		s, tc, outerCalls, callerCalls, death := setup()
		c := LateBreathSongContext{
			DamageContext: DamageContext{
				EffectContext: EffectContext{
					TargetContext:   tc,
					targetResources: func(TargetResolution) { *outerCalls++ },
				},
			},
			Death: death,
		}
		rng := &targetRNG{t: t, draws: []float64{.99}}
		if err := s.ApplyLateBreathSong(&c, "job-85-entry-1", rng); err != nil {
			t.Fatal(err)
		}
		rng.done()
		if *outerCalls != 0 || *callerCalls != 0 {
			t.Fatalf("outer/caller hook leaked during execution: outer=%d caller=%d", *outerCalls, *callerCalls)
		}
		c.targetResources(TargetResolution{})
		c.Death.targetResources(TargetResolution{})
		if *outerCalls != 1 || *callerCalls != 1 {
			t.Fatalf("hooks not restored: outer=%d caller=%d", *outerCalls, *callerCalls)
		}
	})

	t.Run("treatment_mischief job-51-entry-6 keeps family hook for subsequent damage and preserves Status hook", func(t *testing.T) {
		s, tc, outerCalls, callerCalls, status := setup()
		s.Actors[0].Hit = 100
		c := TreatmentMischiefContext{
			DamageContext: DamageContext{
				EffectContext: EffectContext{
					TargetContext:   tc,
					targetResources: func(TargetResolution) { *outerCalls++ },
				},
				Defeat: nativeDefeatContext(tc),
			},
			Status: *status,
		}
		// .99 misses death (10%), then ApplyAreaDamage runs and increments AreaDamageCalls.
		rng := &targetRNG{t: t, draws: []float64{.99, 0}}
		if err := s.ApplyTreatmentMischief(&c, "job-51-entry-6", rng); err != nil {
			t.Fatal(err)
		}
		rng.done()
		if *outerCalls != 0 || *callerCalls != 0 {
			t.Fatalf("outer/caller hook leaked during execution: outer=%d caller=%d", *outerCalls, *callerCalls)
		}
		if c.AreaDamageCalls != 1 || c.Status.AreaDamageCalls != 0 || !c.AdditionalEffect || !c.Status.AdditionalEffect {
			t.Fatalf("unexpected context sync state: c=%+v status=%+v", c.EffectContext, c.Status.EffectContext)
		}
		c.targetResources(TargetResolution{})
		c.Status.targetResources(TargetResolution{})
		if *outerCalls != 1 || *callerCalls != 1 {
			t.Fatalf("hooks not restored: outer=%d caller=%d", *outerCalls, *callerCalls)
		}
	})
}
