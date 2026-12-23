package lottery

import coreitem "github.com/witchcraze/party2re/internal/core/item"

const (
	StandardRaffleCost = 3
	SpecialRaffleCost  = 300

	PrizeTierGrand = "GRAND_PRIZE"
	PrizeTier1st   = "1ST_PRIZE"
	PrizeTier2nd   = "2ND_PRIZE"
	PrizeTier3rd   = "3RD_PRIZE"
	PrizeTier4th   = "4TH_PRIZE"
	PrizeTier5th   = "5TH_PRIZE"
	PrizeTier6th   = "6TH_PRIZE"
	PrizeTierMiss  = "MISS"
)

type RaffleType string

const (
	RaffleStandard RaffleType = "STANDARD"
	RaffleSpecial  RaffleType = "SPECIAL"
)

// RafflePrizeGroup identifies a multi-item prize category shown as one row in the prize table.
type RafflePrizeGroup string

const (
	RafflePrizeGroupSeeds RafflePrizeGroup = "SEEDS"
	RafflePrizeGroupOrbs  RafflePrizeGroup = "ORBS"
)

type RafflePrize struct {
	Tier             string `json:"tier"`
	Name             string `json:"name"`
	Color            string `json:"color"`
	ColorName        string `json:"color_name"`
	ItemDefinitionID string `json:"item_definition_id,omitempty"`
}

// RafflePrizeTier describes one row in the raffle's public prize table.
type RafflePrizeTier struct {
	Tier             string           `json:"tier"`
	Color            string           `json:"color"`
	ColorName        string           `json:"color_name"`
	ItemDefinitionID string           `json:"item_definition_id,omitempty"`
	Name             string           `json:"name,omitempty"`
	Group            RafflePrizeGroup `json:"group,omitempty"`
}

// RaffleStatus describes the actor's raffle tickets, active mode, draw cost, and prize table.
type RaffleStatus struct {
	Tickets    int               `json:"tickets"`
	RaffleType RaffleType        `json:"raffle_type"`
	Cost       int               `json:"cost"`
	Prizes     []RafflePrizeTier `json:"prizes"`
}

type RaffleResult struct {
	RaffleType         RaffleType  `json:"raffle_type"`
	TicketsUsed        int         `json:"tickets_used"`
	Roll               int         `json:"roll"`
	Prize              RafflePrize `json:"prize"`
	TransferredToDepot bool        `json:"transferred_to_depot"`
}

func raffleMode(tickets int) (RaffleType, int, int64) {
	if tickets >= SpecialRaffleCost {
		return RaffleSpecial, SpecialRaffleCost, raffleTables[RaffleSpecial].rollRange()
	}
	return RaffleStandard, StandardRaffleCost, raffleTables[RaffleStandard].rollRange()
}

func normalizeWeekday(wday int) int {
	normalized := wday % 7
	if normalized < 0 {
		normalized += 7
	}
	return normalized
}

func resolveItemName(provider ItemDefinitionProvider, itemID string) string {
	if itemID == "" {
		return ""
	}
	if provider == nil {
		if catalog, err := coreitem.DefaultCatalog(); err == nil {
			provider = catalog
		}
	}
	if provider != nil {
		if def, err := provider.FindByID(itemID); err == nil && def.Name != "" {
			return def.Name
		}
	}
	return itemID
}

// evaluateRaffleRoll deterministically returns the prize for a roll based on legacy lib/lot.cgi rules.
func evaluateRaffleRoll(provider ItemDefinitionProvider, raffleType RaffleType, roll int, wday int, specialSubRoll ...int) RafflePrize {
	table := raffleTables[raffleType]
	slot := table.slotFor(roll)
	prize := RafflePrize{
		Tier:             slot.Tier,
		Name:             "なし",
		Color:            slot.Color,
		ColorName:        slot.ColorName,
		ItemDefinitionID: slot.ItemDefinitionID,
	}
	if slot.Tier == PrizeTierGrand {
		idx := normalizeWeekday(wday)
		if raffleType == RaffleSpecial {
			idx = 0
			if len(specialSubRoll) > 0 && specialSubRoll[0] >= 0 {
				idx = specialSubRoll[0] % len(table.GrandPrizeIDs)
			}
		}
		prize.ItemDefinitionID = table.GrandPrizeIDs[idx]
	}
	if prize.ItemDefinitionID != "" {
		prize.Name = resolveItemName(provider, prize.ItemDefinitionID)
	}
	return prize
}

// rafflePrizeTiers builds the public prize table mirroring lib/lot.cgi shouhin.
func rafflePrizeTiers(provider ItemDefinitionProvider, raffleType RaffleType, wday int) []RafflePrizeTier {
	if raffleType == RaffleSpecial {
		return []RafflePrizeTier{
			{
				Tier:  PrizeTier1st,
				Color: "gold",
				Group: RafflePrizeGroupOrbs,
			},
		}
	}

	table := raffleTables[RaffleStandard]
	tiers := make([]RafflePrizeTier, 0, 7)
	addedSeeds := false
	for _, slot := range table.Slots {
		if slot.Tier == PrizeTierMiss {
			continue
		}
		if slot.Tier == PrizeTier4th {
			if addedSeeds {
				continue
			}
			addedSeeds = true
			tiers = append(tiers, RafflePrizeTier{
				Tier:      slot.Tier,
				Color:     slot.Color,
				ColorName: slot.ColorName,
				Group:     RafflePrizeGroupSeeds,
			})
			continue
		}
		itemID := slot.ItemDefinitionID
		if slot.Tier == PrizeTierGrand {
			itemID = table.GrandPrizeIDs[normalizeWeekday(wday)]
		}
		tiers = append(tiers, RafflePrizeTier{
			Tier:             slot.Tier,
			Color:            slot.Color,
			ColorName:        slot.ColorName,
			ItemDefinitionID: itemID,
			Name:             resolveItemName(provider, itemID),
		})
	}
	return tiers
}
