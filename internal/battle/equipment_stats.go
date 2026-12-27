package battle

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/random"
)

// EquipmentStats aggregates battle entry-row stat deltas and evaluated gear
// terms from plain table weapon and armor values.
type EquipmentStats struct {
	AttackBonus  int
	DefenseBonus int
	AgilityBonus int
	Gear         corebattle.BattleGearStats
}

// CalculateEquipmentStats computes the battle entry row's attack, defense, and
// agility deltas from plain table weapon and armor values (quest.cgi:1182-1188).
// Kind-3 accessories, weapon seals, and weapon 69-71 revisions apply only in
// reset_status (_battle.cgi:1390-1410, 1726-1745).
func CalculateEquipmentStats(
	char corecharacter.Character,
	inv coreinventory.Inventory,
	equip coreequipment.Equipment,
	rng random.Generator,
) EquipmentStats {
	var stats EquipmentStats

	// The combat hand is $ms{ite}, whatever kind-3 item it is (_battle.cgi:1401,1747–1760).
	if held, ok := inv.HeldTool(); ok && held.ID != "" {
		stats.Gear.AccessoryID = held.DefinitionID
	}

	// 1. Weapon (SlotMainHand -> @weas in _data.cgi:394-500, quest.cgi:1185,1187)
	if instID, ok := equip.Equipped(coreitem.SlotMainHand); ok {
		if inst, found := inv.Find(instID); found {
			_, wt, tableAttack := coreitem.CalculateWeaponStatsAndTable(inst.DefinitionID, char, rng, false)
			stats.Gear.WeaponAttack = &tableAttack
			stats.Gear.WeaponWeight = wt
			stats.Gear.WeaponID = inst.DefinitionID
			stats.AttackBonus += tableAttack
			stats.AgilityBonus -= wt
		}
	}

	// 2. Armor (SlotBody -> @arms in _data.cgi:506-613, quest.cgi:1186-1187)
	if instID, ok := equip.Equipped(coreitem.SlotBody); ok {
		if inst, found := inv.Find(instID); found {
			def, wt := coreitem.CalculateArmorStats(inst.DefinitionID, char, rng)
			stats.Gear.ArmorDefense, stats.Gear.ArmorWeight = def, wt
			stats.Gear.ArmorID = inst.DefinitionID
			stats.DefenseBonus += def
			stats.AgilityBonus -= wt
		}
	}

	return stats
}
