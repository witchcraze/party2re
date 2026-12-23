package stagedata

import (
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

func TestMonstersStoreNoDerivedFields(t *testing.T) {
	monsters, err := Monsters()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range monsters {
		c := m.Combat
		if c == nil {
			continue
		}
		if c.NPC || c.Icon != "" || c.OriginalJobs != (corebattle.BattleJobs{}) || c.Jobs.JobID == "starter" || c.Jobs.OldJobID == "starter" ||
			(c.Gear != nil && *c.Gear == (corebattle.BattleGearStats{})) {
			t.Errorf("%s stores a value NPCPayload derives: %+v", m.ID, c)
		}
	}
}

func TestDecodeRejectsUnknownFields(t *testing.T) {
	_, monster := decode[[]Monster]("monsters", []byte(`[{"id":"a","luck":1}]`))
	_, combat := decode[[]Monster]("monsters", []byte(`[{"id":"a","combat":{"luck":1}}]`))
	_, stage := decode[map[string]Stage]("tables", []byte(`{"stage-00":{"luck":1}}`))
	_, treasure := decode[map[string]Treasure]("treasures", []byte(`{"stage-00":{"luck":1}}`))
	for name, err := range map[string]error{"monster": monster, "combat": combat, "stage": stage, "treasure": treasure} {
		if err == nil {
			t.Errorf("%s accepted an unknown field", name)
		}
	}
}
