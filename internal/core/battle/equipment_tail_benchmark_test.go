package battle

import (
	"fmt"
	"testing"
)

func BenchmarkEquipmentTail208Admission(b *testing.B) {
	for _, enemies := range []int{1, 2, 6} {
		b.Run(fmt.Sprintf("enemies%d", enemies), func(b *testing.B) {
			s, c := equipmentTailFixture(false, 6)
			s.actor("self").ItemDefinitionIDs = []string{"item-208"}
			for i := 1; i < enemies; i++ {
				a := *s.actor("enemy")
				a.ID = fmt.Sprintf("enemy-%d", i)
				s.Actors = append(s.Actors, a)
				c.EnemyIDs = append(c.EnemyIDs, a.ID)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if err := s.ValidateEquipmentTail(&c, "item-208-combat-tail", resetBoundary(0)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkProjectEquipmentReset(b *testing.B) {
	for _, tc := range []struct {
		name      string
		accessory string
		weapon    string
		awakened  bool
	}{
		{name: "deterministic"},
		{name: "item115", accessory: "item-115"},
		{name: "item159", accessory: "item-159"},
		{name: "item111", accessory: "item-111"},
		{name: "item159_awakened_weapon71", accessory: "item-159", weapon: "weapon-71", awakened: true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			s, c := statusFixture()
			enemy := s.actor("enemy")
			enemy.Gear.AccessoryID = tc.accessory
			reset := EquipmentResetContext{TargetContext: c.TargetContext}
			if tc.weapon != "" {
				power, level := 100, 99
				enemy.Gear.WeaponID = tc.weapon
				enemy.Gear.WeaponAttack = &power
				reset.RequesterLevel = &level
				if tc.awakened {
					s.actor("self").Extended = ExtendedAwakening
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if _, _, err := s.projectEquipmentReset(reset, "enemy", resetBoundary(0)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
