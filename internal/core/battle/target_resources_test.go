package battle

import "testing"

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
