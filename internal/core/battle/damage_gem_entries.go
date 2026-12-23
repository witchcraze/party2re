package battle

type DamageGemEntry struct {
	ID, Name    string
	SourceID    int
	TargetScope string
	Category    CallbackCategory
}

// DamageGemEntries binds existing native IDs to concrete source callbacks.
func DamageGemEntries() []DamageGemEntry {
	return []DamageGemEntry{
		{"gem_atk_1", "physical-strike-140", 1, TargetScopeSingleEnemy, CategoryPhysical},
		{"gem_atk_2", "physical-strike-180", 2, TargetScopeSingleEnemy, CategoryPhysical},
		{"gem_sky_atk_1", "physical-strike-with-recoil", 3, TargetScopeSingleEnemy, CategoryPhysical},
		{"gem_sky_atk_2", "physical-strike-250", 4, TargetScopeSingleEnemy, CategoryPhysical},
		{"gem_burst_sky", "direct-physical-strike", 5, TargetScopeSingleEnemy, CategoryPhysical},
		{"gem_combo_1", "physical-combo-3-4", 6, "random_enemies", CategoryPhysical},
		{"gem_combo_sky", "physical-combo-7-8", 7, "random_enemies", CategoryPhysical},
		{"gem_combo_burst_sky", "direct-physical-combo-2-3", 8, "random_enemies", CategoryPhysical},
		{"gem_dance_combo", "dance-combo-2-4", 9, "random_enemies", CategoryDance},
		{"gem_all_atk_1", "area-physical-80", 10, TargetScopeAllEnemies, CategoryPhysical},
		{"gem_all_atk_2", "area-physical-100", 11, TargetScopeAllEnemies, CategoryPhysical},
		{"gem_all_atk_sky", "area-physical-160", 12, TargetScopeAllEnemies, CategoryPhysical},
		{"gem_magic_atk_1", "magic-strike-50", 13, TargetScopeSingleEnemy, CategoryMagic},
		{"gem_magic_atk_2", "magic-strike-200", 14, TargetScopeSingleEnemy, CategoryMagic},
		{"gem_magic_atk_sky", "magic-strike-500", 15, TargetScopeSingleEnemy, CategoryMagic},
		{"gem_all_magic_1", "area-magic-50", 16, TargetScopeAllEnemies, CategoryMagic},
		{"gem_all_magic_sky", "area-magic-200", 17, TargetScopeAllEnemies, CategoryMagic},
		{"gem_all_breath_1", "area-breath-150", 18, TargetScopeAllEnemies, CategoryBreath},
		{"gem_drain_hp_sky", "requested-hp-drain", 26, TargetScopeSingleEnemy, CategoryMagic},
		{"gem_kamikaze_sky", "hp-sacrifice-strike", 72, TargetScopeSingleEnemy, CategoryMagic},
		{"gem_crisis_strike", "missing-hp-strike", 73, TargetScopeSingleEnemy, CategoryPhysical},
	}
}
