package skill

import corebattle "github.com/witchcraze/party2re/internal/core/battle"

// BattleDefinitions holds registered native battle callbacks independently of
// learning, commerce and composition catalogs. Completeness across tables,
// children and delegates is verified in catalog_completeness_test.go.
type BattleDefinitions struct {
	Invocations    corebattle.CallbackCatalog
	lateBreathSong *corebattle.LateBreathSongContext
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
