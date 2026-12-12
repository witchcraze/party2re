package dungeon

import corebattle "github.com/witchcraze/party2re/internal/core/battle"

// nm16Crystal is the crystal rock that X and mining spawn through get_monster_data,
// worth one crystal on the main floor (1.cgi:85–104) and three on _1 (_1.cgi:126–145).
func nm16Crystal(crystals int) DungeonMonster {
	return nativeEnemy("nm16-crystal-rock", "クリスタルロック", 140, 50, 80, 70, 50, 200, corebattle.LifetimeActor{SpeciesID: "monster-1501",
		Participant:   corebattle.Participant{MP: 288},
		Jobs:          npcJobs("job-27", 40, "", 0),
		CrystalReward: crystals,
	})
}

var (
	nm16MainCrystal   = nm16Crystal(1)
	nm16SpringCrystal = nm16Crystal(3)
)

// nm16MainPool is _data.cgi's @monsters with @appears. Distinctive names are
// replaced with the shared catalog's replacements (rule 00 §3); its boss is
// never used.
var nm16MainPool = EncounterPool{
	Monsters: []DungeonMonster{
		nativeEnemy("nm16-night-bat", "ナイトバット", 15, 20, 0, 35, 5, 3, corebattle.LifetimeActor{SpeciesID: "monster-025"}),
		nativeEnemy("nm16-mage-bat", "メイジバット", 54, 40, 20, 75, 14, 6, corebattle.LifetimeActor{SpeciesID: "monster-026",
			Participant: corebattle.Participant{MP: 59}, Jobs: npcJobs("job-39", 4, "", 0)}),
		nativeEnemy("nm16-giant-bat", "ジャイアントバット", 180, 98, 10, 180, 40, 8, corebattle.LifetimeActor{SpeciesID: "monster-258",
			Participant: corebattle.Participant{MP: 24}, Jobs: npcJobs("job-37", 30, "", 0)}),
		nativeEnemy("nm16-bomb-rock", "爆弾岩", 100, 86, 40, 10, 40, 5, corebattle.LifetimeActor{SpeciesID: "monster-080",
			Participant: corebattle.Participant{MP: 42}, Jobs: npcJobs("job-94", 20, "", 0)}),
		nativeEnemy("nm16-guardian-rock", "守護の岩石", 110, 75, 50, 44, 36, 10, corebattle.LifetimeActor{SpeciesID: "monster-081",
			Participant: corebattle.Participant{MP: 62}, Jobs: npcJobs("job-03", 80, "", 30)}),
		nativeEnemy("nm16-ghost", "ゴースト", 20, 36, 20, 30, 7, 4, corebattle.LifetimeActor{SpeciesID: "monster-035"}),
		nativeEnemy("nm16-mage-ghost", "メイジゴースト", 26, 32, 26, 36, 12, 6, corebattle.LifetimeActor{SpeciesID: "monster-036",
			Participant: corebattle.Participant{MP: 35}, Jobs: npcJobs("job-06", 8, "", 0)}),
		nativeEnemy("nm16-night-wisp", "ナイトウィスプ", 25, 30, 25, 35, 9, 5, corebattle.LifetimeActor{SpeciesID: "monster-070",
			Participant: corebattle.Participant{MP: 45}, Jobs: npcJobs("job-19", 4, "", 0)}),
		nm16MainCrystal,
	},
	Appears: []int{0, 0, 0, 0, 1, 1, 2, 3, 3, 4, 4, 5, 5, 5, 6, 6, 7, 7, 8},
}

// nm16Loadout is an NPC custom command named and composed as its source block.
func nm16Loadout(source, name string, gems [3]string, costs [3]int) *corebattle.NPCLoadout {
	return &corebattle.NPCLoadout{Source: "ff97fc5:map/16/" + source, CustomName: name, Gems: gems, GemCosts: costs}
}

// nm16SpringPool is __data.cgi's @monsters with @appears, used on _1.
var nm16SpringPool = EncounterPool{
	Monsters: []DungeonMonster{
		nativeEnemy("nm16-black-dragon", "黒竜", 500, 360, 240, 300, 175, 125, corebattle.LifetimeActor{SpeciesID: "monster-534",
			Participant: corebattle.Participant{MP: 149, CMP: 100},
			Jobs:        npcJobs("job-41", 999, "", 20),
			NPCLoadout: nm16Loadout("__data.cgi:87", "まりゅうのいぶき", [3]string{"gem_all_breath_1", "gem_all_breath_1", "gem_inflict_paralysis"},
				[3]int{28, 28, 6}),
		}),
		nativeEnemy("nm16-demon-shadow", "魔王の影", 200, 220, 300, 150, 80, 75, corebattle.LifetimeActor{SpeciesID: "monster-527",
			Participant: corebattle.Participant{MP: 120, CMP: 50},
			Jobs:        npcJobs("job-35", 50, "", 0),
			NPCLoadout:  nm16Loadout("__data.cgi:108", "ダークサイドオーソリティ", [3]string{"gem_summon_sky", "gem_nullify_magic_2"}, [3]int{18, 19}),
		}),
		nativeEnemy("nm16-death-envoy", "死のつかい", 380, 280, 180, 150, 126, 62, corebattle.LifetimeActor{SpeciesID: "monster-541",
			Participant: corebattle.Participant{MP: 144, CMP: 50},
			Jobs:        npcJobs("job-42", 999, "job-93", 999),
			NPCLoadout:  nm16Loadout("__data.cgi:127", "ラストスリープ", [3]string{"gem_inflict_sleep", "gem_instant_death_sky"}, [3]int{6, 26}),
		}),
		nativeEnemy("nm16-dragon-zombie", "ドラゴンゾンビ", 650, 350, 260, 100, 155, 100, corebattle.LifetimeActor{SpeciesID: "monster-557",
			Participant: corebattle.Participant{MP: 92, CMP: 50},
			Jobs:        npcJobs("job-58", 999, "job-52", 999),
			Temporary:   corebattle.TemporaryRevival,
			NPCLoadout:  nm16Loadout("__data.cgi:148", "フィルシィーフィースト", [3]string{"gem_drain_hp_sky", "gem_inflict_poison"}, [3]int{26, 6}),
		}),
		nativeEnemy("nm16-stone-golem", "ストーンゴーレム", 300, 280, 400, 100, 100, 200, corebattle.LifetimeActor{SpeciesID: "monster-547",
			Participant: corebattle.Participant{MP: 155, CMP: 60},
			Jobs:        npcJobs("job-03", 60, "", 30),
			NPCLoadout:  nm16Loadout("__data.cgi:170", "てっぺきぼうぎょのかまえ", [3]string{"gem_buff_def_1", "gem_big_guard_sky"}, [3]int{12, 37}),
		}),
		nativeEnemy("nm16-iclops", "イクロプス", 700, 500, 50, 50, 150, 10, corebattle.LifetimeActor{SpeciesID: "monster-564",
			Participant: corebattle.Participant{MP: 99, CMP: 100},
			Jobs:        npcJobs("job-01", 999, "job-21", 20),
			NPCLoadout:  nm16Loadout("__data.cgi:190", "マキシマムパワーゲイン", [3]string{"gem_buff_atk_1", "gem_divine_tension_sky"}, [3]int{16, 57}),
		}),
		nm16SpringCrystal,
	},
	Appears: []int{0, 0, 0, 0, 1, 1, 1, 2, 3, 4, 4, 5, 5, 5, 6},
}

// nm16Knights is __data.cgi's @bosses, which Y spawns on a Sunday draw of 0
// because get_boss_data leaves them in place (_1.cgi:43,72–76).
var nm16Knights = func() []DungeonMonster {
	knight := func(letter, line string) DungeonMonster {
		return nativeEnemy("nm16-white-knight-"+letter, "白騎士"+letter, 1300, 330, 280, 250, 500, 150, corebattle.LifetimeActor{
			SpeciesID:   "monster-501",
			Participant: corebattle.Participant{MP: 800, CMP: 100},
			Jobs:        npcJobs("job-54", 999, "job-17", 999),
			Hit:         150,
			Temporary:   corebattle.TemporaryReflectMagic,
			NPCLoadout:  nm16Loadout("__data.cgi:"+line, "レイピアスラスト", [3]string{"gem_burst_sky"}, [3]int{46}),
		})
	}
	cavalier := nativeEnemy("nm16-platinum-cavalier", "プラチナキャバリア", 5000, 350, 330, 270, 600, 300, corebattle.LifetimeActor{SpeciesID: "monster-1505",
		Participant:   corebattle.Participant{MP: 800, CMP: 200, ItemDefinitionIDs: []string{"item-246"}},
		Jobs:          npcJobs("job-23", 140, "job-48", 300),
		Hit:           150,
		CrystalReward: 5,
		Temporary:     corebattle.TemporaryReflectAttack,
		NPCLoadout:    nm16Loadout("__data.cgi:32", "ランスオラージュ", [3]string{"gem_combo_1", "gem_combo_burst_sky"}, [3]int{22, 46}),
	})
	return []DungeonMonster{knight("A", "10"), cavalier, knight("B", "58")}
}()

// nm16GemBosses are get_boss_data's six single rosters, keyed by kind
// (_1.cgi:147–294): each differs only in name, old job and held item.
var nm16GemBosses = func() map[string]DungeonMonster {
	out := make(map[string]DungeonMonster, len(nm16Kinds))
	for _, b := range []struct{ kind, id, name, species, oldJob, item string }{
		{"i", "gibeon", "ギベオン゛デーモン", "monster-1511", "job-29", "item-162"},
		{"j", "ruby", "ルビーデーモン", "monster-1512", "job-84", "item-189"},
		{"k", "sapphire", "サファイアデーモン", "monster-1513", "job-46", "item-158"},
		{"l", "emerald", "エメラルドデーモン", "monster-1514", "job-41", "item-158"},
		{"m", "topaz", "トパーズデーモン", "monster-1515", "job-14", "item-190"},
		{"n", "amethyst", "アメジストデーモン", "monster-1516", "job-58", "item-158"},
	} {
		out[b.kind] = nativeEnemy("nm16-"+b.id+"-demon", b.name, 6000, 380, 380, 380, 600, 300, corebattle.LifetimeActor{
			SpeciesID:     b.species,
			Participant:   corebattle.Participant{MP: 8000, ItemDefinitionIDs: []string{b.item}},
			Jobs:          npcJobs("job-20", 999, b.oldJob, 999),
			CrystalReward: 5,
			Temporary:     corebattle.TemporaryNullMagic,
		})
	}
	return out
}()

// nm16Morion is __2's get_boss_data_1, which V spawns once all six kinds are
// recorded (__2.cgi:50–76).
var nm16Morion = nativeEnemy("nm16-morion-demon", "モリオンデーモン", 10000, 420, 420, 420, 700, 500, corebattle.LifetimeActor{SpeciesID: "monster-1517",
	Participant:   corebattle.Participant{MP: 8000, CMP: 200, ItemDefinitionIDs: []string{"item-158"}},
	Jobs:          npcJobs("job-20", 999, "job-19", 999),
	CrystalReward: 9,
	Temporary:     corebattle.TemporaryNullMagic,
	NPCLoadout:    nm16Loadout("__2.cgi:53", "闇の瞳", [3]string{"gem_secret_art_sky", "gem_inflict_seal_magic"}, [3]int{20, 6}),
})

// nm16Ghosts is __2's get_boss_data_2, which V spawns with fewer kinds
// (__2.cgi:78–154).
var nm16Ghosts = func() []DungeonMonster {
	ghost := func(letter, line string, items []string) DungeonMonster {
		return nativeEnemy("nm16-ghost-swordsman-"+letter, "亡霊剣士"+letter, 1500, 250, 270, 110, 200, 80, corebattle.LifetimeActor{
			SpeciesID:     "monster-500",
			Participant:   corebattle.Participant{MP: 999, CMP: 200, ItemDefinitionIDs: items},
			Jobs:          npcJobs("job-02", 999, "", 0),
			Hit:           150,
			CrystalReward: 2,
			Temporary:     corebattle.TemporaryReflectAttack,
			NPCLoadout:    nm16Loadout("__2.cgi:"+line, "しでんいっせん", [3]string{"gem_buff_atk_1", "gem_secret_art_sky"}, [3]int{16, 20}),
		})
	}
	cavalier := nativeEnemy("nm16-gate-cavalier", "プラチナキャバリア", 7000, 400, 500, 300, 600, 300, corebattle.LifetimeActor{SpeciesID: "monster-1505",
		Participant:   corebattle.Participant{MP: 800, CMP: 200, ItemDefinitionIDs: []string{"item-246"}},
		Jobs:          npcJobs("job-23", 140, "job-48", 300),
		Hit:           150,
		CrystalReward: 5,
		Temporary:     corebattle.TemporaryReflectAttack,
		NPCLoadout:    nm16Loadout("__2.cgi:104", "ランスオラージュ", [3]string{"gem_combo_1", "gem_combo_burst_sky"}, [3]int{22, 46}),
	})
	return []DungeonMonster{ghost("A", "81", nil), cavalier, ghost("B", "130", []string{"item-158"})}
}()

// nm16Hydra is a ___data.cgi block; every one carries NPC job 504.
func nm16Hydra(id, name, species string, hp, at, df, exp, gold, sp, mp, maxMP, crystals int) DungeonMonster {
	return nativeEnemy(id, name, hp, at, df, 500, exp, gold, corebattle.LifetimeActor{
		SpeciesID:     species,
		Participant:   corebattle.Participant{MP: mp, MaxMP: maxMP, ItemDefinitionIDs: []string{"item-185"}},
		Jobs:          npcJobs("job-504", sp, "", 0),
		Hit:           1000,
		CrystalReward: crystals,
	})
}

// nm16Hydras is ___data.cgi's @bosses, which Z spawns. The small hydras
// repeat sp, so the later 9 is theirs (___data.cgi:10–71).
var nm16Hydras = []DungeonMonster{
	nm16Hydra("nm16-evil-hydra-A", "イービルヒュドラA", "monster-1507", 2000, 300, 200, 200, 500, 9, 5500, 6000, 4),
	nm16Hydra("nm16-demons-hydra", "デモンズヒュドラ", "monster-1509", 23000, 420, 420, 2000, 5000, 999, 8500, 9000, 18),
	nm16Hydra("nm16-evil-hydra-B", "イービルヒュドラB", "monster-1507", 2000, 300, 200, 200, 500, 9, 5500, 6000, 4),
}

// nm16SealedPool is ___data.cgi's @monsters, which summons on __1 draw
// (___data.cgi:75–95).
var nm16SealedPool = EncounterPool{Monsters: []DungeonMonster{
	nm16Hydra("nm16-evil-hydra", "イービルヒュドラ", "monster-1508", 7000, 400, 320, 200, 500, 999, 8500, 9000, 0),
}}
