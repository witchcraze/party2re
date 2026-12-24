package battle

import (
	"slices"

	"github.com/witchcraze/party2re/internal/core/random"
)

type RecoveryStatGemEntry struct {
	ID, Name    string
	SourceID    int
	TargetScope string
	Category    CallbackCategory
}

// RecoveryStatGemEntries is the finite native subset at _data.cgi:2107–2184.
// Commerce/learning catalogs and batch Power payloads do not supply these bodies.
func RecoveryStatGemEntries() []RecoveryStatGemEntry {
	return []RecoveryStatGemEntry{
		{"gem_heal_1", "ally-heal-100", 19, TargetScopeSingleAlly, CategoryMagic},
		{"gem_heal_sky_1", "self-heal-300", 20, TargetScopeSelf, CategoryUntyped},
		{"gem_heal_sky_2", "ally-heal-300", 21, TargetScopeSingleAlly, CategoryMagic},
		{"gem_all_heal_1", "party-heal-100", 22, TargetScopeAllAllies, CategoryMagic},
		{"gem_all_heal_sky", "party-heal-300", 23, TargetScopeAllAllies, CategoryMagic},
		{"gem_buff_atk_1", "self-attack-up", 28, TargetScopeSelf, CategoryPhysical},
		{"gem_buff_atk_2", "ally-attack-up", 29, TargetScopeSingleAlly, CategoryMagic},
		{"gem_buff_def_1", "self-defense-up", 30, TargetScopeSelf, CategoryPhysical},
		{"gem_buff_def_2", "ally-defense-up", 31, TargetScopeSingleAlly, CategoryMagic},
		{"gem_buff_spd_1", "self-agility-up", 32, TargetScopeSelf, CategoryPhysical},
		{"gem_buff_spd_2", "ally-agility-up", 33, TargetScopeSingleAlly, CategoryMagic},
		{"gem_mind_eye", "party-accuracy-reset", 54, TargetScopeAllAllies, CategoryUntyped},
		{"gem_divine_tension_sky", "self-tension-twice", 67, TargetScopeSelf, CategoryUntyped},
		{"gem_calm_orb", "enemy-tension-reset", 68, TargetScopeSingleEnemy, CategoryPhysical},
		{"gem_calm_sky", "all-tension-reset", 69, "all_members", CategoryUntyped},
		{"gem_inspire_sky", "ally-tension", 74, TargetScopeSingleAlly, CategoryUntyped},
		{"gem_debuff_atk", "enemies-attack-down", 93, TargetScopeAllEnemies, CategoryMagic},
		{"gem_debuff_def", "enemies-defense-down", 94, TargetScopeAllEnemies, CategoryMagic},
		{"gem_debuff_spd", "enemies-agility-down", 95, TargetScopeAllEnemies, CategoryMagic},
		{"gem_debuff_hit", "enemies-accuracy-down", 96, TargetScopeAllEnemies, CategoryMagic},
	}
}

// ValidateRecoveryStatGem checks the entry and its target context only.
func (s *LifetimeState) ValidateRecoveryStatGem(id int, c *EffectContext, rng random.Generator) error {
	if s == nil || c == nil {
		return ErrInvalidRequest
	}
	if !slices.ContainsFunc(RecoveryStatGemEntries(), func(e RecoveryStatGemEntry) bool { return e.SourceID == id }) {
		return ErrUnsupportedEffect
	}
	return s.validateTargetContext(c.TargetContext, rng)
}
