package lottery

import (
	_ "embed"
	jsonv2 "encoding/json/v2"
	"fmt"
	"slices"

	coreitem "github.com/witchcraze/party2re/internal/core/item"
)

//go:embed raffle_prizes.json
var defaultRafflePrizesData []byte

var raffleTables = mustLoadRaffleTables()

// raffleTierOrder ranks the tiers as the slot tables list them.
var raffleTierOrder = []string{
	PrizeTierGrand, PrizeTier1st, PrizeTier2nd, PrizeTier3rd,
	PrizeTier4th, PrizeTier5th, PrizeTier6th, PrizeTierMiss,
}

type raffleTable struct {
	// GrandPrizeIDs is indexed by JST weekday (0 = Sunday) in the standard
	// raffle and by a second roll in the special one.
	GrandPrizeIDs []string     `json:"grand_prize_ids"`
	Slots         []raffleSlot `json:"slots"`
}

// raffleSlot wins on rolls below UpperBound that no earlier slot takes.
type raffleSlot struct {
	UpperBound       int    `json:"upper_bound"`
	Tier             string `json:"tier"`
	Color            string `json:"color"`
	ColorName        string `json:"color_name"`
	ItemDefinitionID string `json:"item_definition_id"`
}

func mustLoadRaffleTables() map[RaffleType]raffleTable {
	items, err := coreitem.DefaultCatalog()
	if err != nil {
		panic(fmt.Sprintf("lottery: load item catalog for raffle prizes: %v", err))
	}
	tables, err := loadRaffleTables(defaultRafflePrizesData, items)
	if err != nil {
		panic(fmt.Sprintf("lottery: %v", err))
	}
	return tables
}

func loadRaffleTables(data []byte, items *coreitem.Catalog) (map[RaffleType]raffleTable, error) {
	var file struct {
		Standard raffleTable `json:"standard"`
		Special  raffleTable `json:"special"`
	}
	if err := jsonv2.Unmarshal(data, &file, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("decode raffle catalog: %w", err)
	}
	if n := len(file.Standard.GrandPrizeIDs); n != 7 {
		return nil, fmt.Errorf("standard raffle has %d grand prizes, want one per weekday", n)
	}
	tables := map[RaffleType]raffleTable{RaffleStandard: file.Standard, RaffleSpecial: file.Special}
	for raffleType, table := range tables {
		if err := table.validate(items); err != nil {
			return nil, fmt.Errorf("%s raffle: %w", raffleType, err)
		}
	}
	return tables, nil
}

func (t raffleTable) validate(items *coreitem.Catalog) error {
	if len(t.GrandPrizeIDs) == 0 || len(t.Slots) == 0 {
		return fmt.Errorf("has %d grand prizes and %d slots", len(t.GrandPrizeIDs), len(t.Slots))
	}
	for _, id := range t.GrandPrizeIDs {
		if _, err := items.FindByID(id); err != nil {
			return fmt.Errorf("grand prize %q: %w", id, err)
		}
	}
	prev := raffleSlot{Tier: PrizeTierGrand}
	for i, slot := range t.Slots {
		if slot.UpperBound <= prev.UpperBound {
			return fmt.Errorf("slot %d upper bound %d does not increase", i, slot.UpperBound)
		}
		if slices.Index(raffleTierOrder, slot.Tier) < slices.Index(raffleTierOrder, prev.Tier) {
			return fmt.Errorf("slot %d tier %q is unknown or out of order", i, slot.Tier)
		}
		if (slot.Tier == PrizeTierMiss) != (i == len(t.Slots)-1) {
			return fmt.Errorf("slot %d: only the last slot is a miss", i)
		}
		if slot.Color == "" || slot.ColorName == "" {
			return fmt.Errorf("slot %d has no color", i)
		}
		// Ball colors identify tiers, and the prize table shows all 4th prizes as one row.
		if i > 0 && slot.Tier == prev.Tier && (slot.Color != prev.Color || slot.ColorName != prev.ColorName) {
			return fmt.Errorf("slot %d changes the color of tier %s", i, slot.Tier)
		}
		if slot.Tier == PrizeTierGrand || slot.Tier == PrizeTierMiss {
			if slot.ItemDefinitionID != "" {
				return fmt.Errorf("slot %d tier %s must not name an item", i, slot.Tier)
			}
		} else if _, err := items.FindByID(slot.ItemDefinitionID); err != nil {
			return fmt.Errorf("slot %d item %q: %w", i, slot.ItemDefinitionID, err)
		}
		prev = slot
	}
	return nil
}

// rollRange returns the exclusive upper limit of the draw.
func (t raffleTable) rollRange() int64 {
	return int64(t.Slots[len(t.Slots)-1].UpperBound)
}

func (t raffleTable) slotFor(roll int) raffleSlot {
	for _, slot := range t.Slots {
		if roll < slot.UpperBound {
			return slot
		}
	}
	return t.Slots[len(t.Slots)-1]
}
