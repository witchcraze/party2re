package battle

import (
	"reflect"
	"slices"
	"testing"
)

func TestFallenBraceletNestedDefeatAndRepeat(t *testing.T) {
	for _, npc := range []bool{false, true} {
		s, status := statusFixture()
		c := status.TargetContext
		killed, next := "enemy", "dead_enemy"
		if npc {
			c.ActorID = "enemy"
			c.PartyIDs, c.EnemyIDs = c.EnemyIDs, c.PartyIDs
			killed, next = "self", "ally"
		}
		for _, id := range []string{"enemy", "dead_enemy"} {
			s.actor(id).NPC = true
		}
		for _, id := range []string{killed, next} {
			s.actor(id).HP = 1
			s.actor(id).SetHeldTool(fallenBracelet)
		}
		s.actor(c.ActorID).Attack, s.actor(c.ActorID).Hit = 500, 100
		var rewards []string
		d := rewardedDefeat(c, func(id string) error { rewards = append(rewards, id); return nil })
		status.TargetContext, status.ActorNPC, status.Defeat = c, npc, d
		d.Deaths = &status
		damage := DamageContext{EffectContext: status.EffectContext, Defeat: d, GuaranteedHit: true}
		before := reloadLifetime(t, s)
		if err := s.ValidateNormalAttack(&damage, killed, &targetRNG{t: t}); err != nil || len(rewards) != 0 || !reflect.DeepEqual(before, s) {
			t.Fatalf("admission mutated state or rejected an actual battle (npc=%v): %v", npc, err)
		}
		if _, err := s.ApplyNormalAttack(&damage, killed, &fixedFloatRNG{val: .5}); err != nil {
			t.Fatal(npc, err)
		}
		if s.actor(killed).HP != 0 || s.actor(next).HP != 0 || s.actor(c.ActorID).HP <= 0 || len(s.Actors) != len(before.Actors) {
			t.Fatalf("npc=%v wrong side or membership after chain: %+v", npc, s.Actors)
		}
		for i := range s.Actors {
			if s.Actors[i].ID != before.Actors[i].ID || s.Actors[i].TeamID != before.Actors[i].TeamID {
				t.Fatalf("roster changed: %+v", s.Actors)
			}
		}
		if npc && len(rewards) != 0 || !npc && !slices.Equal(rewards, []string{next, killed}) {
			t.Fatalf("credit order (npc=%v): %v", npc, rewards)
		}
		var wearers []string
		for _, n := range s.TakeNarration() {
			if n.Kind == NarrateItemShattered {
				wearers = append(wearers, n.Target)
			}
		}
		if !slices.Equal(wearers, []string{killed, next}) {
			t.Fatal(wearers)
		}
		s = reloadLifetime(t, s)
		s.actor(next).HP = 10
		rng := &targetRNG{t: t, draws: []float64{.61}}
		if err := s.ApplyEquipmentReset(&d.EquipmentResetContext, killed, rng); err != nil {
			t.Fatal(err)
		}
		rng.done()
		if s.actor(next).HP != 10 || !s.HasNarration(NarrateItemShattered) {
			t.Fatal("later reset did not make a fresh, resistible attempt")
		}
		for _, id := range []string{killed, next} {
			a := s.actor(id)
			if a.Gear.AccessoryID != fallenBracelet || (!a.NPC && (len(a.ConsumedItems) != 1 || *a.HeldToolID != "" || a.ConsumedItems[0].ID != fallenBracelet)) || a.NPC && len(a.ConsumedItems) != 0 {
				t.Fatalf("hand/snapshot/consumption: %+v", a)
			}
		}
	}
}

// The encounter's damage count, not a fresh spell with zero counters, controls
// item239's suppression once the normal hit that caused the defeat has landed.
func TestFallenBraceletUsesDefeatingHitModifiers(t *testing.T) {
	s, sc := statusFixture()
	d := nativeDefeatContext(sc.TargetContext)
	sc.Defeat, d.Deaths = d, &sc
	c := DamageContext{EffectContext: sc.EffectContext, Defeat: d, GuaranteedHit: true}
	s.actor("self").Attack = 500
	s.actor("self").ItemDefinitionIDs = []string{"item-239"}
	s.actor("enemy").HP = 1
	s.actor("enemy").SetHeldTool(fallenBracelet)
	s.actor("dead_enemy").HP = 10
	_, err := s.ApplyNormalAttack(&c, "enemy", fixedFloatRNG{val: .5})
	if err != nil || s.actor("enemy").HP != 0 || s.actor("dead_enemy").HP != 10 || !s.HasNarration(NarrateItemShattered) || !s.HasNarration(NarrateDodged) {
		t.Fatalf("HP %d/%d, err %v", s.actor("enemy").HP, s.actor("dead_enemy").HP, err)
	}
}
