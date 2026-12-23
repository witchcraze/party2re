package dungeon

import (
	_ "embed"
	jsonv2 "encoding/json/v2"
	"fmt"
	"strings"

	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/stagedata"
)

//go:embed native_treasures.json
var nativeTreasureData []byte

var nativeTreasureTables = mustLoadNativeTreasures()

func mustLoadNativeTreasures() map[string]stagedata.Treasure {
	items, err := coreitem.DefaultCatalog()
	if err != nil {
		panic(fmt.Sprintf("dungeon: load item catalog for native treasures: %v", err))
	}
	tables, err := loadNativeTreasures(nativeTreasureData, items)
	if err != nil {
		panic(fmt.Sprintf("dungeon: %v", err))
	}
	return tables
}

// loadNativeTreasures decodes the map-owned @treasures tables. Entry order and
// repeats set the draw odds.
func loadNativeTreasures(data []byte, items *coreitem.Catalog) (map[string]stagedata.Treasure, error) {
	var tables map[string]stagedata.Treasure
	if err := jsonv2.Unmarshal(data, &tables, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("decode native treasures: %w", err)
	}
	for table, t := range tables {
		if len(t.Weapons)+len(t.Armors)+len(t.Items) == 0 {
			return nil, fmt.Errorf("treasure table %s is empty", table)
		}
		for prefix, ids := range map[string][]string{"weapon-": t.Weapons, "armor-": t.Armors, "item-": t.Items} {
			for _, id := range ids {
				if _, err := items.FindByID(id); err != nil || !strings.HasPrefix(id, prefix) {
					return nil, fmt.Errorf("treasure table %s: %q is not in the %s catalog", table, id, strings.TrimSuffix(prefix, "-"))
				}
			}
		}
	}
	return tables, nil
}

// nativeTreasures returns a map-owned @treasures table as an event's pools.
func nativeTreasures(id string) []runhost.TreasurePools {
	t, ok := nativeTreasureTables[id]
	if !ok {
		panic("dungeon: unknown native treasure table " + id)
	}
	return []runhost.TreasurePools{runhost.TreasurePools(t)}
}
