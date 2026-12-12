package dungeon

import corebattle "github.com/witchcraze/party2re/internal/core/battle"

// nm17Outer is __data.cgi's @monsters with @appears; distinctive names are
// replaced (rule 00 §3).
var nm17Outer = EncounterPool{
	Monsters: []DungeonMonster{
		nativeEnemy("nm17-blood-hand", "血塗れの手", 160, 130, 50, 60, 41, 10, corebattle.LifetimeActor{SpeciesID: "monster-064",
			Participant: corebattle.Participant{MP: 41},
			Jobs:        npcJobs("job-09", 10, "job-61", 10),
		}),
		nativeEnemy("nm17-mummy", "マミー", 170, 150, 60, 60, 43, 16, corebattle.LifetimeActor{SpeciesID: "monster-041",
			Jobs: npcJobs("", 0, "", 20),
		}),
		// The source lists old_sp twice; Perl keeps the later 40 (__data.cgi:129–130).
		nativeEnemy("nm17-stinger", "スティンガー", 180, 180, 150, 120, 54, 28, corebattle.LifetimeActor{SpeciesID: "monster-1802",
			Participant: corebattle.Participant{MP: 500},
			Jobs:        npcJobs("job-90", 20, "", 40),
		}),
		nativeEnemy("nm17-wraith", "死霊", 199, 119, 199, 66, 45, 13, corebattle.LifetimeActor{SpeciesID: "monster-072",
			Participant: corebattle.Participant{MP: 42},
			Jobs:        npcJobs("job-31", 60, "", 0),
		}),
		nativeEnemy("nm17-mimic", "ミミック", 300, 100, 30, 300, 50, 100, corebattle.LifetimeActor{SpeciesID: "monster-091",
			Participant: corebattle.Participant{MP: 68},
			Jobs:        npcJobs("job-93", 10, "", 0),
			Temporary:   corebattle.TemporaryDouble,
		}),
		nativeEnemy("nm17-ooze-pharaoh", "粘体の王", 444, 144, 144, 144, 144, 144, corebattle.LifetimeActor{SpeciesID: "monster-234",
			Participant: corebattle.Participant{MP: 144},
			Jobs:        npcJobs("job-19", 60, "", 0),
		}),
	},
	Appears: []int{0, 0, 1, 1, 1, 2, 2, 3, 3, 4, 5},
}

// nm17Inner is ___data.cgi's @monsters with @appears.
var nm17Inner = EncounterPool{
	Monsters: []DungeonMonster{
		nativeEnemy("nm17-sphinx-a", "スフィンクス", 500, 400, 480, 100, 250, 100, corebattle.LifetimeActor{SpeciesID: "monster-1807",
			Participant: corebattle.Participant{MP: 500},
			Jobs:        npcJobs("job-37", 999, "job-30", 999),
			Hit:         150,
		}),
		nativeEnemy("nm17-sphinx-b", "スフィンクス", 500, 400, 480, 100, 250, 100, corebattle.LifetimeActor{SpeciesID: "monster-1808",
			Participant: corebattle.Participant{MP: 500},
			Jobs:        npcJobs("job-19", 999, "job-27", 999),
			Hit:         150,
		}),
		nativeEnemy("nm17-sand-golem", "サンドゴーレム", 350, 320, 450, 200, 200, 200, corebattle.LifetimeActor{SpeciesID: "monster-1806",
			Participant: corebattle.Participant{MP: 200},
			Jobs:        npcJobs("job-16", 999, "", 30),
			Temporary:   corebattle.TemporaryRevival,
		}),
		nativeEnemy("nm17-calamity-box", "災いの箱", 900, 300, 95, 800, 100, 500, corebattle.LifetimeActor{SpeciesID: "monster-092",
			Participant: corebattle.Participant{MP: 69},
			Jobs:        npcJobs("job-93", 20, "", 0),
			Temporary:   corebattle.TemporaryDouble,
		}),
		nativeEnemy("nm17-envoy", "ファラオのつかい", 450, 300, 800, 900, 130, 800, corebattle.LifetimeActor{SpeciesID: "monster-1801",
			Participant: corebattle.Participant{MP: 500, ItemDefinitionIDs: []string{"item-158"}},
			Jobs:        npcJobs("job-15", 200, "job-91", 200),
		}),
	},
	Appears: []int{0, 0, 1, 1, 2, 2, 3, 4},
}

// The underground groups (_1.cgi:108–254); the mimic and box are the pool entries.
var (
	nm17Robber = nativeEnemy("nm17-robber", "墓荒らし", 500, 40, 3, 89, 20, 7, corebattle.LifetimeActor{SpeciesID: "monster-1821",
		Participant: corebattle.Participant{MP: 200},
		Jobs:        npcJobs("job-09", 70, "job-52", 20),
	})
	nm17RobberChief = nativeEnemy("nm17-robber-chief", "墓荒らし", 1500, 200, 90, 400, 151, 56, corebattle.LifetimeActor{SpeciesID: "monster-1821",
		Participant: corebattle.Participant{MP: 999, ItemDefinitionIDs: []string{"item-158"}},
		Jobs:        npcJobs("job-09", 999, "job-52", 130),
	})
	nm17Mask = nativeEnemy("nm17-mask", "ファラオの呪面", 800, 200, 300, 200, 111, 111, corebattle.LifetimeActor{SpeciesID: "monster-1809",
		Participant: corebattle.Participant{MP: 999},
		Jobs:        npcJobs("job-31", 999, "job-15", 999),
	})
	nm17GreatMask = nativeEnemy("nm17-great-mask", "ファラオの呪面", 1300, 400, 600, 400, 222, 222, corebattle.LifetimeActor{SpeciesID: "monster-1809",
		Participant: corebattle.Participant{MP: 999},
		Jobs:        npcJobs("job-31", 999, "job-15", 999),
	})
)

// nm17Pharaohs is ___data.cgi's @bosses, fought at Z.
var nm17Pharaohs = []DungeonMonster{
	nativeEnemy("nm17-cobra-a", "ウァジェイダA", 1800, 500, 30, 500, 400, 10, nm17Cobra),
	nativeEnemy("nm17-pharaoh", "ファラオ", 6000, 380, 380, 200, 7800, 15000, corebattle.LifetimeActor{SpeciesID: "monster-1811",
		Participant: corebattle.Participant{MP: 10000, ItemDefinitionIDs: []string{"item-144"},
			Abilities: []string{"pharaoh", "poison1", "paralysis1", "sleep1", "sealed1", "confusion1"}},
		Jobs:          npcJobs("job-505", 40, "", 0),
		Hit:           150,
		CrystalReward: 15,
		Temporary:     corebattle.TemporaryNullMagic,
	}),
	nativeEnemy("nm17-cobra-b", "ウァジェイダB", 1800, 500, 30, 500, 400, 10, nm17Cobra),
}

var nm17Cobra = corebattle.LifetimeActor{
	SpeciesID:     "monster-1810",
	Participant:   corebattle.Participant{MP: 2000, Abilities: []string{"poison1", "paralysis1", "sleep1", "sealed1", "confusion1"}},
	Jobs:          npcJobs("job-93", 999, "job-20", 999),
	Hit:           150,
	CrystalReward: 5,
	Temporary:     corebattle.TemporaryNullAttack,
}

// nm17Necro is w's boss (1.cgi:179–200). Its max HP 12000 is preset, so it
// starts below full; add_boss leaves a preset maximum unscaled.
var nm17Necro = nativeEnemy("nm17-necro-pharaoh", "ネクロファラオ", 6000, 780, 10, 170, 9000, 0, corebattle.LifetimeActor{SpeciesID: "monster-1812",
	Participant: corebattle.Participant{MaxHP: 12000, ItemDefinitionIDs: []string{"item-144"},
		Abilities: []string{"poison1", "paralysis1", "sleep1", "sealed1", "confusion1"}},
	Jobs:          npcJobs("job-506", 0, "", 0),
	Hit:           75,
	CrystalReward: 15,
})

// nm17Guardians is __data.cgi's @bosses, fought at B.
var nm17Guardians = []DungeonMonster{
	nativeEnemy("nm17-golem-a", "サンドゴーレムA", 1300, 220, 400, 110, 250, 100, corebattle.LifetimeActor{SpeciesID: "monster-1806",
		Participant: corebattle.Participant{MP: 700},
		Jobs:        npcJobs("job-16", 999, "", 0),
		Hit:         150,
		Temporary:   corebattle.TemporaryRevival,
	}),
	nativeEnemy("nm17-sphinx-guard-a", "スフィンクスA", 3200, 260, 320, 150, 500, 200, corebattle.LifetimeActor{SpeciesID: "monster-1807",
		Participant:   corebattle.Participant{MP: 999},
		Jobs:          npcJobs("job-37", 999, "job-30", 999),
		Hit:           150,
		CrystalReward: 4,
		Temporary:     corebattle.TemporaryReflectAttack,
	}),
	nativeEnemy("nm17-sphinx-guard-b", "スフィンクスB", 3200, 260, 320, 150, 500, 200, corebattle.LifetimeActor{SpeciesID: "monster-1808",
		Participant:   corebattle.Participant{MP: 999},
		Jobs:          npcJobs("job-19", 999, "job-27", 999),
		Hit:           150,
		CrystalReward: 4,
		Temporary:     corebattle.TemporaryReflectMagic,
	}),
	nativeEnemy("nm17-golem-b", "サンドゴーレムB", 1300, 220, 400, 110, 250, 100, corebattle.LifetimeActor{SpeciesID: "monster-1806",
		Participant: corebattle.Participant{MP: 700},
		Jobs:        npcJobs("job-16", 999, "", 0),
		Hit:         150,
		Temporary:   corebattle.TemporaryRevival,
	}),
}
