package dungeon

import (
	"slices"

	"github.com/witchcraze/party2re/internal/stagedata"
)

func collectDungeonSpeciesEntries(d Dungeon, add func(...DungeonMonster)) {
	addPool := func(p EncounterPool) {
		add(p.Monsters...)
		add(p.Bosses...)
	}
	addPool(d.SummonPool)
	for _, f := range d.Variants {
		for _, p := range f.Pools {
			addPool(p)
		}
		addPool(f.SummonPool)
		keys := make([]byte, 0, len(f.Bosses))
		for k := range f.Bosses {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			add(f.Bosses[k]...)
		}
	}
	if d.ID == NativeMap17ID {
		// Map 17 selects its outer/inner pools and event bosses dynamically.
		addPool(nm17Outer)
		addPool(nm17Inner)
		add(nm17Robber, nm17RobberChief, nm17Mask, nm17GreatMask, nm17Necro)
		add(nm17Pharaohs...)
		add(nm17Guardians...)
	}
}

// SpeciesEntries returns the icon-derived species definitions for every supported
// (non-suspended) dungeon encounter in the default catalog.
func SpeciesEntries() []stagedata.SpeciesEntry {
	var entries []stagedata.SpeciesEntry
	add := func(monsters ...DungeonMonster) {
		for _, m := range monsters {
			if m.SpeciesID == "" {
				continue
			}
			entries = append(entries, stagedata.SpeciesEntry{
				SpeciesID: m.SpeciesID,
				Name:      m.Name,
				Aliases:   []string{m.ID},
			})
		}
	}
	addPool := func(p EncounterPool) {
		add(p.Monsters...)
		add(p.Bosses...)
	}
	for _, d := range DefaultDungeonCatalog() {
		if d.suspended {
			continue
		}
		collectDungeonSpeciesEntries(d, add)
	}
	// Event-owned map rosters not stored directly on Floor.Pools or Floor.Bosses.
	add(nm6SilverDrop, nm6Slime, nm6SilverKing, nm6KingSlime)
	add(nm6Chests...)
	add(nm6Hounds...)
	add(nm6Panthers...)
	add(nm13Bosses...)
	add(nm13EXBosses...)
	add(nm13Angel, nm13Chick)
	add(nm14Mimic)
	add(nm14ChestGroup...)
	for _, roster := range nm15Main2 {
		add(roster...)
	}
	add(nm15Bombs...)
	add(nm15ShieldedBombs...)
	add(nm15Hazard...)
	add(nm15Core...)
	for _, roster := range nm15SouthGroups {
		add(roster...)
	}
	add(nm15Panzer...)
	add(nm16MainCrystal, nm16SpringCrystal, nm16Morion)
	add(nm16Knights...)
	for _, kind := range nm16Kinds {
		add(nm16GemBosses[kind])
	}
	add(nm16Ghosts...)
	add(nm16Hydras...)
	addPool(nm16SealedPool)
	return entries
}

// SuspendedSpeciesEntries returns encounter species entries from suspended dungeons
// so historical ranch rows whose species are already supported elsewhere can still
// resolve to their canonical species ID without exposing suspended-only species.
func SuspendedSpeciesEntries() []stagedata.SpeciesEntry {
	var entries []stagedata.SpeciesEntry
	add := func(monsters ...DungeonMonster) {
		for _, m := range monsters {
			if m.SpeciesID == "" {
				continue
			}
			entries = append(entries, stagedata.SpeciesEntry{
				SpeciesID: m.SpeciesID,
				Name:      m.Name,
				Aliases:   []string{m.ID},
			})
		}
	}
	for _, d := range DefaultDungeonCatalog() {
		if !d.suspended {
			continue
		}
		collectDungeonSpeciesEntries(d, add)
	}
	return entries
}
