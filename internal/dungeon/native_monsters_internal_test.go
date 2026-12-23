package dungeon

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/gemstore"
)

func TestNativeMonsterReferencesResolve(t *testing.T) {
	items, err := coreitem.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	gems, err := gemstore.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range nativeMonsters.list {
		a := m.payload()
		if a.SpeciesID != m.SpeciesID {
			t.Errorf("%s fights as species %q, want %q", m.ID, a.SpeciesID, m.SpeciesID)
		}
		for _, id := range a.ItemDefinitionIDs {
			if _, err := items.FindByID(id); err != nil {
				t.Errorf("%s holds %q: %v", m.ID, id, err)
			}
		}
		if a.NPCLoadout == nil {
			continue
		}
		for i, id := range a.NPCLoadout.Gems {
			if id == "" {
				continue
			}
			if gem, ok := gems.FindGemByID(id); !ok || gem.MPCost != a.NPCLoadout.GemCosts[i] {
				t.Errorf("%s gem %q costs %d, catalog has %+v", m.ID, id, a.NPCLoadout.GemCosts[i], gem)
			}
		}
	}
}

// Expected rows come from each map file's @monsters, @appears and @bosses.
func TestNativeEncountersKeepLegacyOrder(t *testing.T) {
	for id, want := range map[string]string{
		"nm9-cave":       "600 700 500 300 444 480 555 400 380 [] 5000 8000 5000",
		"nm10-tower":     "470 400 380 396 400 499 410 420 400 430 500 444 22 25 [0 1 2 3 4 5 6 7 8 9 10 11 0 1 2 3 4 5 6 7 8 9 10 11 12 13]",
		"nm10-boss-3":    "[] 5000 8000 5000",
		"nm11-corridor":  "300 600 250 100 300 []",
		"nm12-boss-a":    "[] 12000 15000 9000",
		"nm12-boss-b":    "[] 6000 14000 6000",
		"nm13-normal":    "260 300 230 400 280 550 240 450 [0 0 0 0 1 1 2 2 2 3 3 3 4 4 5 6 6 6 6 7 7]",
		"nm14-main":      "106 142 85 138 250 118 [0 0 0 1 1 2 2 2 3 3 3 4 5 5 5]",
		"nm14-pirate":    "154 138 250 118 [0 0 0 0 0 1 1 2 3] 330 1500 330",
		"nm14-canyon":    "142 15 138 147 250 320 [0 0 0 1 2 2 2 3 3 4 5] 1500 5800 1500",
		"nm15-fortress":  "200 480 400 500 370 [0 0 0 0 1 1 1 2 2 3 3 3 4]",
		"nm15-summon":    "150 300 260 330 200 360 480 380 380 [0 0 0 0 0 0 1 1 1 1 2 2 2 2 3 3 3 3 4 4 4 5 5 6 7 8]",
		"nm16-main":      "15 54 180 100 110 20 26 25 140 [0 0 0 0 1 1 2 3 3 4 4 5 5 5 6 6 7 7 8]",
		"nm16-spring":    "500 200 380 650 300 700 140 [0 0 0 0 1 1 1 2 3 4 4 5 5 5 6]",
		"nm17-outer":     "160 170 180 199 300 444 [0 0 1 1 1 2 2 3 3 4 5]",
		"nm17-inner":     "500 500 350 900 450 [0 0 1 1 2 2 3 4]",
		"nm17-guardians": "[] 1300 3200 3200 1300",
	} {
		pool := nativePool(id)
		if got := hpList(pool.Monsters) + fmt.Sprint(pool.Appears) + strings.TrimRight(" "+hpList(pool.Bosses), " "); got != want {
			t.Errorf("%s: got %q, want %q", id, got, want)
		}
	}
	if main, spring := nm16MainCrystal, nm16SpringCrystal; main.ID != spring.ID || main.combat.CrystalReward != 1 || spring.combat.CrystalReward != 3 {
		t.Errorf("crystal rocks %+v and %+v", main.combat, spring.combat)
	}
}

func hpList(monsters []DungeonMonster) string {
	var b strings.Builder
	for _, m := range monsters {
		fmt.Fprint(&b, m.HP, " ")
	}
	return b.String()
}

// Leaders and flanks share an ID stem but not their stats (map/15/1.cgi, _1.cgi, __1.cgi and _2.cgi).
func TestMap15FormationsKeepLegacyMembers(t *testing.T) {
	for _, tc := range []struct {
		roster []DungeonMonster
		want   string
	}{
		{nm15Main2[0], "nm15-blaze-a BZ-13A 800, nm15-inferno IF-31 1500, nm15-blaze-b BZ-13B 800"},
		{nm15Main2[1], "nm15-inferno-a IF-31A 800, nm15-blaze BZ-13 1500, nm15-inferno-b IF-31B 800"},
		{nm15Bombs, "nm15-bomb-a チビボムA 100, nm15-bomb-b チビボムB 100, nm15-bomb-c チビボムC 100"},
		{nm15ShieldedBombs, "nm15-shielded-bomb-a チビボムA 100, nm15-shielded-bomb-b チビボムB 100, nm15-shielded-bomb-c チビボムC 100"},
		{nm15Hazard, "nm15-cyber-armor-a CB-40A 2000, nm15-grand-hazard GN-2000 8000, nm15-cyber-armor-b CB-40B 2000"},
		{nm15Core, "nm15-triangle-shield-a TR-7A 4000, nm15-core XS-0 33000, nm15-triangle-shield-b TR-7B 4000"},
		{nm15SouthGroups[0], "nm15-gia-hollow-a GA-10A 20, nm15-grand-hazard-2 GN-2000 10000, nm15-gia-hollow-b GA-10B 20"},
		{nm15SouthGroups[1], "nm15-inferno-2-a IF-31A 1200, nm15-blaze-2 BZ-13 4000, nm15-inferno-2-b IF-31B 1200"},
		{nm15SouthGroups[2], "nm15-private-a PR-4A 200, nm15-private-b PR-4B 200, nm15-cyber-armor-2-b CB-40B 4000, nm15-private-c PR-4C 200, nm15-private-d PR-4D 200"},
		{nm15SouthGroups[3], "nm15-sky-slaughter-2 SK-51 2000"},
		{nm15Panzer, "nm15-triangle-shield-2-a TR-7A 4000, nm15-devil-panzer EV-9 15000, nm15-triangle-shield-2-b TR-7B 4000"},
	} {
		var got []string
		for _, m := range tc.roster {
			got = append(got, fmt.Sprint(m.ID, " ", m.Name, " ", m.HP))
		}
		if s := strings.Join(got, ", "); s != tc.want {
			t.Errorf("got %q, want %q", s, tc.want)
		}
	}
	if a, b := nm15Bombs[0].combat.Temporary, nm15ShieldedBombs[0].combat.Temporary; a != "" || b != "null_magic" {
		t.Errorf("bomb effects %q and %q", a, b)
	}
}

func TestLoadNativeMonstersRejectsInvalidCatalogs(t *testing.T) {
	const valid = `[{"map": 1, "monsters": [
		{"id": "nm1-a", "name": "甲", "species_id": "monster-001", "hp": 5, "max_hp": 9, "mp": 2, "max_mp": 3, "attack": 1, "defense": 1, "agility": 1, "exp_reward": 1, "gold_reward": 1,
			"status": "sleep", "temporary": "double", "abilities": ["sleep1"], "npc_loadout": {"source": "x:1", "custom_name": "技", "gems": ["gem_a", "", ""], "gem_costs": [4, 0, 0]}},
		{"id": "nm1-a", "key": "nm1-a-late", "name": "乙", "species_id": "monster-001", "hp": 6, "attack": 1, "defense": 1, "agility": 1, "exp_reward": 1, "gold_reward": 1}
	], "encounters": [{"id": "nm1-main", "monsters": ["nm1-a", "nm1-a-late"], "appears": [0, 1, 1]}]},
	{"map": 2, "monsters": [], "encounters": []}]`
	if _, err := loadNativeMonsters([]byte(valid)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, old, new string }{
		{"unknown field", `"hp": 5,`, `"hp": 5, "luck": 1,`},
		{"ID outside its map", `{"id": "nm1-a", "name"`, `{"id": "nm2-a", "name"`},
		{"repeated key", `"key": "nm1-a-late", `, ``},
		{"key unrelated to its ID", `"key": "nm1-a-late"`, `"key": "nm1-b"`},
		{"blank name", `"甲"`, `""`},
		{"padded name", `"甲"`, `"甲 "`},
		{"no species", `"name": "甲", "species_id": "monster-001"`, `"name": "甲", "species_id": ""`},
		{"no HP", `"hp": 5`, `"hp": 0`},
		{"negative stat", `"mp": 2`, `"mp": -2`},
		{"HP above its maximum", `"max_hp": 9`, `"max_hp": 4`},
		{"MP above its maximum", `"max_mp": 3`, `"max_mp": 1`},
		{"unknown status", `"sleep"`, `"asleep"`},
		{"unknown temporary effect", `"double"`, `"triple"`},
		{"unknown ability", `"sleep1"`, `"sleep2"`},
		{"unnamed command", `"技"`, `""`},
		{"four gem slots", `["gem_a", "", ""]`, `["gem_a", "", "", ""]`},
		{"gem without a cost", `[4, 0, 0]`, `[0, 0, 0]`},
		{"cost without a gem", `[4, 0, 0]`, `[4, 1, 0]`},
		{"preset total cost", `"gem_costs"`, `"custom_cost": 9, "gem_costs"`},
		{"encounter outside its map", `"nm1-main"`, `"nm2-main"`},
		{"unknown member", `["nm1-a", "nm1-a-late"]`, `["nm1-a", "nm1-z"]`},
		{"weight without a monster", `[0, 1, 1]`, `[0, 1, 2]`},
		{"empty encounter", `"monsters": ["nm1-a", "nm1-a-late"], "appears": [0, 1, 1]`, `"monsters": []`},
		{"member from another map", `"monsters": [], "encounters": []`, `"monsters": [], "encounters": [{"id": "nm2-main", "bosses": ["nm1-a"]}]`},
		{"repeated encounter", `"appears": [0, 1, 1]}`, `"appears": [0, 1, 1]}, {"id": "nm1-main", "bosses": ["nm1-a"]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if strings.Count(valid, tc.old) != 1 {
				t.Fatalf("%q must occur once in the fixture", tc.old)
			}
			if _, err := loadNativeMonsters([]byte(strings.Replace(valid, tc.old, tc.new, 1))); err == nil {
				t.Fatal("invalid catalog accepted")
			}
		})
	}
	if _, err := loadNativeMonsters(append(slices.Clone(nativeMonsterData), "{}"...)); err == nil {
		t.Error("trailing content accepted")
	}
}
