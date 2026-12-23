package stagedata_test

import (
	"testing"

	"github.com/witchcraze/party2re/internal/gemstore"
	"github.com/witchcraze/party2re/internal/stagedata"
)

func TestMonsterGemCostsMatchGemShop(t *testing.T) {
	gems, err := gemstore.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	monsters, err := stagedata.Monsters()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range monsters {
		if m.Combat == nil || m.Combat.NPCLoadout == nil {
			continue
		}
		load := m.Combat.NPCLoadout
		for i, id := range load.Gems {
			gem, ok := gems.FindGemByID(id)
			if ok != (id != "") || gem.MPCost != load.GemCosts[i] {
				t.Errorf("%s gem %q costs %d, shop has %+v", m.ID, id, load.GemCosts[i], gem)
			}
		}
	}
}
