package dungeon

import (
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/stagedata"
)

func TestDungeonMonstersHaveSpeciesID(t *testing.T) {
	check := func(context string, monsters ...DungeonMonster) {
		t.Helper()
		for _, m := range monsters {
			if !strings.HasPrefix(m.SpeciesID, "monster-") {
				t.Errorf("%s: %s (%s) missing monster-* SpeciesID: %q", context, m.ID, m.Name, m.SpeciesID)
			}
			if got := m.payload().SpeciesID; got != m.SpeciesID {
				t.Errorf("%s: %s payload().SpeciesID = %q, want %q", context, m.ID, got, m.SpeciesID)
			}
		}
	}
	checkPool := func(context string, p EncounterPool) {
		t.Helper()
		check(context+"/monsters", p.Monsters...)
		check(context+"/bosses", p.Bosses...)
	}

	for _, d := range DefaultDungeonCatalog() {
		checkPool(d.ID+"/summon", d.SummonPool)
		for i, f := range d.Variants {
			for _, p := range f.Pools {
				checkPool(d.ID, p)
			}
			checkPool(d.ID, f.SummonPool)
			for cell, roster := range f.Bosses {
				check(d.ID+"/"+string(cell), roster...)
			}
			_ = i
		}
	}
	// Verify event-owned rosters across all maps, including suspended Map 17.
	check("map6", nm6SilverDrop, nm6Slime, nm6SilverKing, nm6KingSlime)
	check("map6/chests", nm6Chests...)
	check("map6/hounds", nm6Hounds...)
	check("map6/panthers", nm6Panthers...)
	check("map7/boss", nm7FixedBoss...)
	check("map13/bosses", nm13Bosses...)
	check("map13/ex", nm13EXBosses...)
	check("map13/alt", nm13Angel, nm13Chick)
	check("map14/mimic", nm14Mimic)
	check("map14/chests", nm14ChestGroup...)
	for _, roster := range nm15Main2 {
		check("map15/main2", roster...)
	}
	check("map15/bombs", nm15Bombs...)
	check("map15/shielded-bombs", nm15ShieldedBombs...)
	check("map15/hazard", nm15Hazard...)
	check("map15/core", nm15Core...)
	for _, roster := range nm15SouthGroups {
		check("map15/south", roster...)
	}
	check("map15/panzer", nm15Panzer...)
	check("map16/crystals", nm16MainCrystal, nm16SpringCrystal, nm16Morion)
	check("map16/knights", nm16Knights...)
	for _, kind := range nm16Kinds {
		check("map16/gem", nm16GemBosses[kind])
	}
	check("map16/ghosts", nm16Ghosts...)
	check("map16/hydras", nm16Hydras...)
	checkPool("map16/sealed", nm16SealedPool)
	checkPool("map17/outer", nm17Outer)
	checkPool("map17/inner", nm17Inner)
	check("map17/robbers", nm17Robber, nm17RobberChief, nm17Mask, nm17GreatMask, nm17Necro)
	check("map17/pharaohs", nm17Pharaohs...)
	check("map17/guardians", nm17Guardians...)
}

func TestDungeonSpeciesEntries(t *testing.T) {
	base, err := stagedata.LoadSpeciesCatalog()
	if err != nil {
		t.Fatal(err)
	}
	catalog := base.With(SpeciesEntries()...).WithAliases(SuspendedSpeciesEntries()...)
	for id, want := range map[string]string{
		"monster-002": "スライム",
		"monster-208": "チビボム",
		"monster-238": "流銀スライムキング",
		"monster-501": "白騎士",
		"monster-565": "サイクロプス",
		"monster-579": "爆弾王",
	} {
		if name, ok := catalog.Name(id); !ok || name != want {
			t.Errorf("catalog.Name(%q) = %q, %t, want %q", id, name, ok, want)
		}
	}
	for alias, want := range map[string]string{
		"nm6-slime":             "monster-002",
		"nm9-white-knight":      "monster-501",
		"nm9-cyclops-a":         "monster-565",
		"nm10-quicksilver-king": "monster-238",
		"nm11-bomb-king":        "monster-579",
		"nm16-white-knight-A":   "monster-501",
		// Historical Map 17 captures whose species are supported elsewhere.
		"nm17-blood-hand":   "monster-064",
		"nm17-mummy":        "monster-041",
		"nm17-wraith":       "monster-072",
		"nm17-mimic":        "monster-091",
		"nm17-ooze-pharaoh": "monster-234",
		"nm17-calamity-box": "monster-092",
	} {
		if got := catalog.CanonicalID(alias); got != want {
			t.Errorf("catalog.CanonicalID(%q) = %q, want %q", alias, got, want)
		}
	}
	// Suspended Map 17 unique species remain excluded from supported entries and aliases.
	for _, uniqueID := range []string{"monster-1801", "monster-1802", "monster-1806", "monster-1807", "monster-1808", "monster-1809", "monster-1810", "monster-1811", "monster-1812", "monster-1821"} {
		if _, ok := catalog.Name(uniqueID); ok {
			t.Errorf("suspended Map 17 unique species %s should not be listed as supported", uniqueID)
		}
	}
	if got := catalog.CanonicalID("nm17-pharaoh"); got != "nm17-pharaoh" {
		t.Errorf("catalog.CanonicalID(nm17-pharaoh) = %q, want unchanged nm17-pharaoh", got)
	}
}
