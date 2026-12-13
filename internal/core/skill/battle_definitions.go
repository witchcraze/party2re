package skill

import corebattle "github.com/witchcraze/party2re/internal/core/battle"

// BattleDefinitions contains explicitly certified native entries, independently
// of learning, commerce and composition catalogs. Each production entry needs
// source evidence and tests of its entire effect; a matching kind is not proof.
// The zero value admits no entries. Random/delegated effects require complete
// original tables and descendant certification.
type BattleDefinitions struct {
	ArithmeticSkills     map[string]bool
	RosterSkills         map[string]bool
	RecoveryStatGems     map[string]bool
	DamageGems           map[string]bool
	DefenseGems          map[string]bool
	RevivalSkills        map[string]bool
	StatusSkills         map[string]bool
	TransformationSkills map[string]bool
	PlayerTails          map[string]bool
	EquipmentTails       map[string]bool
	Invocations          corebattle.CallbackCatalog
	lateBreathSong       *corebattle.LateBreathSongContext
}

func (d *BattleDefinitions) invocations() *corebattle.CallbackCatalog {
	if d.Invocations.Entries == nil {
		d.Invocations.Entries = make(map[string]corebattle.CallbackDefinition)
	}
	if d.Invocations.JobTables == nil {
		d.Invocations.JobTables = make(map[int]corebattle.CallbackTable)
	}
	return &d.Invocations
}
