package battle

// RevivalEntries is this owner's concrete subset, not a complete job table.
func RevivalEntries() []CallbackEntry {
	return []CallbackEntry{
		MustJobEntry(BaseGuardEntries(3), "job-3-entry-6"),
		MustJobEntry(BasicMagicEntries(5), "job-5-entry-7"),
		MustJobEntry(IncidentalJobEntries(7), "job-7-entry-8"),
		MustJobEntry(SongDanceDrainEntries(14), "job-14-entry-4"),
		MustJobEntry(AdvancedMagicEntries(16), "job-16-entry-6"),
		MustJobEntry(GuardianHealingEntries(17), "job-17-entry-4"),
		MustJobEntry(GuardianHealingEntries(17), "job-17-entry-6"),
		MustJobEntry(GuardianHealingEntries(18), "job-18-entry-4"),
		MustJobEntry(GuardianHealingEntries(18), "job-18-entry-6"),
		MustJobEntry(ProtectiveMagicEntries(32), "job-32-entry-4"),
		MustJobEntry(ProtectiveMagicEntries(33), "job-33-entry-6"),
		MustJobEntry(HybridBreathEntries(39), "job-39-entry-5"),
		MustJobEntry(TreatmentChanceEntries(43), "job-43-entry-6"),
		MustJobEntry(TreatmentMischiefEntries(50), "job-50-entry-6"),
		MustJobEntry(TreatmentMischiefEntries(51), "job-51-entry-5"),
		MustJobEntry(TreatmentMischiefEntries(57), "job-57-entry-4"),
		MustJobEntry(RosterEntries(66), "job-66-revive"),
		MustJobEntry(ControlClimaxEntries(70), "job-70-entry-3"),
		MustJobEntry(RitualDanceEntries(75, 0), "job-75-entry-5"),
		MustJobEntry(RitualDanceEntries(76, 0), "job-76-entry-3"),
		{ID: "tool-6", Name: "蘇生の葉"},
		{ID: "book-173", Name: "半蘇生の書", MPCost: 80},
		{ID: "book-196", Name: "完全蘇生の書", MPCost: 180},
		{ID: "gem_revive_sky_1", Name: "半蘇生の珠"},
		{ID: "gem_revive_sky_2", Name: "完全蘇生の珠"},
		{ID: "gem_revive_sky_3", Name: "蘇生の声の珠"},
		{ID: "gem_sacrifice_soul", Name: "献命の珠"},
		{ID: "extension-261", Name: "呪いの蘇生"},
	}
}

type revivalBody struct {
	mode             string
	fraction, chance float64
}

func revivalSpec(id string) (revivalBody, bool) {
	b := revivalBody{mode: "single", fraction: 1, chance: 1}
	switch id {
	case "tool-6", "book-196", "gem_revive_sky_2", "job-17-entry-6", "job-18-entry-6", "job-33-entry-6", "job-43-entry-6":
	case "book-173", "job-5-entry-7", "job-39-entry-5", "job-57-entry-4":
		b.fraction, b.chance = .5, .5
	case "gem_revive_sky_1":
		b.fraction = .5
	case "job-16-entry-6":
		b.fraction = .25
	case "gem_revive_sky_3", "job-18-entry-4", "job-70-entry-3":
		b.mode, b.fraction, b.chance = "party", .5, .5
	case "job-32-entry-4":
		b.mode, b.fraction = "party", .15
	case "job-51-entry-5":
		b.mode, b.chance = "party", .2
	case "extension-261":
		b.mode = "party"
	case "gem_sacrifice_soul", "job-3-entry-6", "job-14-entry-4", "job-17-entry-4", "job-76-entry-3":
		b.mode = "sacrifice"
	case "job-7-entry-8":
		b.mode = "death-sacrifice"
	case "job-50-entry-6":
		b.mode = "last"
	case "job-75-entry-5":
		b.mode = "mp"
	case "job-66-revive":
		b.mode = "helper"
	default:
		return b, false
	}
	return b, true
}
