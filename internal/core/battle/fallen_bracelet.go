package battle

import "github.com/witchcraze/party2re/internal/core/random"

const fallenBracelet = "item-110"

// HasFallenBracelet reports whether this member can cast on an equipment reset.
func (a LifetimeActor) HasFallenBracelet() bool {
	return a.HP <= 0 && a.Gear != nil && a.Gear.AccessoryID == fallenBracelet
}

// The spell belongs to the current operation, not the wearer. Its target
// helper handles fallen rows, cover, resistance, revival and nested defeat.
func (s *LifetimeState) breakBracelet(c *EquipmentResetContext, wearer string, rng random.Generator) error {
	s.Narrate(Narration{Kind: NarrateItemShattered, Target: wearer, Item: fallenBracelet})
	if len(c.EnemyIDs) != 0 {
		sc := *c.Deaths
		child := *sc.Defeat
		child.EquipmentResetContext = *c
		sc.Defeat, sc.TargetContext = &child, c.TargetContext
		child.Deaths = &sc
		defer s.ownTargetResources(&sc.EffectContext)()
		e := TargetEffect{Category: CategoryUntyped, Payload: CallbackPayload{Symbol: "death"}}
		for _, id := range c.EnemyIDs {
			e.TargetID = id
			if _, err := s.applyReachedStatus(&sc, e, 60, false, true, rng); err != nil {
				return err
			}
		}
		c.Cursor = child.Cursor
	}
	// The battle row keeps the accessory until replaced. The empty durable
	// hand is separate and prevents charging the same instance on later resets.
	a := s.actor(wearer)
	if !a.NPC && (a.HeldToolID == nil || *a.HeldToolID == fallenBracelet) {
		a.ConsumedItems = append(a.ConsumedItems, ConsumedItem{ID: fallenBracelet, Quantity: 1})
		a.HeldToolID = new("")
	}
	return nil
}

// The bracelet reads flags and damage counters at the moment of defeat, even
// inside a second attack. Do not mutate the parent status port on return.
func (c *DefeatContext) bindDeathEffects(e *EffectContext) func() {
	previous := c.Deaths
	if previous == nil {
		return func() {}
	}
	c.Deaths = &StatusContext{EffectContext: *e, Defeat: c}
	return func() { c.Deaths = previous }
}
