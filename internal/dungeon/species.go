package dungeon

import "github.com/witchcraze/party2re/internal/stagedata"

// NativeBossSpecies identifies map-owned species that also need boss-sized art.
func NativeBossSpecies() map[string]bool {
	ids := make(map[string]bool)
	for _, pool := range nativeMonsters.encounters {
		for _, m := range pool.Bosses {
			ids[m.SpeciesID] = true
		}
	}
	return ids
}

// SpeciesEntries returns the icon-derived species definitions for every map-owned
// monster. Shared stage monsters are already in the base species catalog.
func SpeciesEntries() []stagedata.SpeciesEntry {
	var entries []stagedata.SpeciesEntry
	add := func(monsters ...DungeonMonster) {
		for _, m := range monsters {
			entries = append(entries, stagedata.SpeciesEntry{SpeciesID: m.SpeciesID, Name: m.Name, Aliases: []string{m.ID}})
		}
	}
	add(nativeMonsters.list...)
	// Map 15 letters its members when it builds these rosters.
	for _, roster := range [][]DungeonMonster{
		nm15Main2[0], nm15Main2[1], nm15Bombs, nm15ShieldedBombs, nm15Hazard, nm15Core,
		nm15SouthGroups[0], nm15SouthGroups[1], nm15Panzer,
	} {
		add(roster...)
	}
	return entries
}
