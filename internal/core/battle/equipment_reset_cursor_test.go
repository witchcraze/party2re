package battle

import (
	"testing"

	"github.com/witchcraze/party2re/internal/testutil/randomtest"
)

func TestHighPowerResetCursorPreservationAndForwarding(t *testing.T) {
	newFixture := func() (LifetimeState, HighPowerContext) {
		s, reset := resetFixture()
		c := HighPowerContext{
			DamageContext:  DamageContext{EffectContext: EffectContext{TargetContext: reset.TargetContext}},
			EquipmentReset: &reset,
		}
		return s, c
	}

	t.Run("preserves existing cursor when no target holds item-159", func(t *testing.T) {
		s, c := newFixture()
		prior := TargetCursor{Source: "item159", ActorID: "prior"}
		c.Cursor = prior

		if err := s.ApplyHighPower(&c, "job-48-entry-5", randomtest.NewDeterministic(1)); err != nil {
			t.Fatalf("ApplyHighPower failed: %v", err)
		}
		if c.Cursor != prior || c.EquipmentReset.Cursor != prior {
			t.Fatalf("cursor = (%+v, reset=%+v), want %+v", c.Cursor, c.EquipmentReset.Cursor, prior)
		}
	})

	t.Run("forwards item-159 cursor update from reset target", func(t *testing.T) {
		s, c := newFixture()
		c.Cursor = TargetCursor{Source: "item159", ActorID: "prior"}
		enemy := s.actor("enemy")
		enemy.Gear.AccessoryID = "item-159"
		enemy.ItemDefinitionIDs = []string{"item-159"}

		if err := s.ApplyHighPower(&c, "job-48-entry-5", randomtest.NewDeterministic(1)); err != nil {
			t.Fatalf("ApplyHighPower failed: %v", err)
		}
		want := TargetCursor{Source: "item159", ActorID: "enemy"}
		if c.Cursor != want || c.EquipmentReset.Cursor != want {
			t.Fatalf("cursor = (%+v, reset=%+v), want %+v", c.Cursor, c.EquipmentReset.Cursor, want)
		}
	})
}

func TestEnhancedResetCursorSync(t *testing.T) {
	newFixture := func() (LifetimeState, JobAssetContext) {
		s, reset := resetFixture()
		c := JobAssetContext{
			DamageContext: DamageContext{EffectContext: EffectContext{TargetContext: reset.TargetContext}},
			DefeatContext: &DefeatContext{EquipmentResetContext: reset},
		}
		return s, c
	}

	t.Run("preserves c.Cursor into DefeatContext when no item-159 holder", func(t *testing.T) {
		s, c := newFixture()
		prior := TargetCursor{Source: "item159", ActorID: "prior"}
		c.Cursor = prior

		if err := s.enhancedReset(&c, "enemy", randomtest.NewDeterministic(1)); err != nil {
			t.Fatalf("enhancedReset failed: %v", err)
		}
		if c.Cursor != prior || c.DefeatContext.Cursor != prior {
			t.Fatalf("cursor = (%+v, defeat=%+v), want %+v", c.Cursor, c.DefeatContext.Cursor, prior)
		}
	})

	t.Run("syncs DefeatContext.Cursor into c.Cursor when c.Cursor is empty", func(t *testing.T) {
		s, c := newFixture()
		prior := TargetCursor{Source: "item159", ActorID: "prior"}
		c.DefeatContext.Cursor = prior

		if err := s.enhancedReset(&c, "enemy", randomtest.NewDeterministic(1)); err != nil {
			t.Fatalf("enhancedReset failed: %v", err)
		}
		if c.Cursor != prior || c.DefeatContext.Cursor != prior {
			t.Fatalf("cursor = (%+v, defeat=%+v), want %+v", c.Cursor, c.DefeatContext.Cursor, prior)
		}
	})

	t.Run("forwards item-159 update to both c.Cursor and DefeatContext.Cursor", func(t *testing.T) {
		s, c := newFixture()
		c.Cursor = TargetCursor{Source: "item159", ActorID: "prior"}
		enemy := s.actor("enemy")
		enemy.Gear.AccessoryID = "item-159"
		enemy.ItemDefinitionIDs = []string{"item-159"}

		if err := s.enhancedReset(&c, "enemy", randomtest.NewDeterministic(1)); err != nil {
			t.Fatalf("enhancedReset failed: %v", err)
		}
		want := TargetCursor{Source: "item159", ActorID: "enemy"}
		if c.Cursor != want || c.DefeatContext.Cursor != want {
			t.Fatalf("cursor = (%+v, defeat=%+v), want %+v", c.Cursor, c.DefeatContext.Cursor, want)
		}
	})
}
