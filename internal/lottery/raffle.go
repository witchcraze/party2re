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

type raffleSlot struct {
	upperBound       int
	tier             string
	color            string
	colorName        string
	itemDefinitionID string
}

// dayOfWeekGrandPrizeIDs maps JST weekday (0=Sunday .. 6=Saturday) to the legacy grand prize item ($g_prizes[$wday]).
var dayOfWeekGrandPrizeIDs = [7]string{
	0: "item-027",
	1: "item-035",
	2: "item-036",
	3: "item-088",
	4: "item-037",
	5: "item-038",
	6: "item-039",
}

// specialGrandPrizeIDs contains the legacy special raffle materials (90..100, 142).
var specialGrandPrizeIDs = []string{
	"item-090",
	"item-091",
	"item-092",
	"item-093",
	"item-094",
	"item-095",
	"item-096",
	"item-097",
	"item-098",
	"item-099",
	"item-100",
	"item-142",
}

var specialRaffleSlots = []raffleSlot{
	{upperBound: 3, tier: PrizeTierGrand, color: "gold", colorName: "ゴールド"},
	{upperBound: 15, tier: PrizeTier1st, color: "silver", colorName: "シルバー", itemDefinitionID: "item-060"},
	{upperBound: 30, tier: PrizeTier2nd, color: "red", colorName: "レッド", itemDefinitionID: "item-061"},
	{upperBound: 40, tier: PrizeTier3rd, color: "blue", colorName: "ブルー", itemDefinitionID: "item-062"},
	{upperBound: 50, tier: PrizeTier4th, color: "green", colorName: "グリーン", itemDefinitionID: "item-063"},
	{upperBound: 60, tier: PrizeTier5th, color: "yellow", colorName: "イエロー", itemDefinitionID: "item-064"},
	{upperBound: 70, tier: PrizeTier6th, color: "purple", colorName: "パープル", itemDefinitionID: "item-065"},
}

var standardRaffleSlots = []raffleSlot{
	{upperBound: 1, tier: PrizeTierGrand, color: "#FFCC33", colorName: "金"},
	{upperBound: 4, tier: PrizeTier1st, color: "#FF3333", colorName: "赤", itemDefinitionID: "item-030"},
	{upperBound: 8, tier: PrizeTier2nd, color: "#CC66FF", colorName: "紫", itemDefinitionID: "item-033"},
	{upperBound: 14, tier: PrizeTier3rd, color: "#FFFF00", colorName: "黄", itemDefinitionID: "item-023"},
	{upperBound: 20, tier: PrizeTier4th, color: "#FF33FF", colorName: "桃", itemDefinitionID: "item-016"},
	{upperBound: 25, tier: PrizeTier4th, color: "#FF33FF", colorName: "桃", itemDefinitionID: "item-017"},
	{upperBound: 30, tier: PrizeTier4th, color: "#FF33FF", colorName: "桃", itemDefinitionID: "item-018"},
	{upperBound: 35, tier: PrizeTier4th, color: "#FF33FF", colorName: "桃", itemDefinitionID: "item-019"},
	{upperBound: 40, tier: PrizeTier4th, color: "#FF33FF", colorName: "桃", itemDefinitionID: "item-020"},
	{upperBound: 45, tier: PrizeTier4th, color: "#FF33FF", colorName: "桃", itemDefinitionID: "item-021"},
	{upperBound: 55, tier: PrizeTier5th, color: "#6666FF", colorName: "青", itemDefinitionID: "item-012"},
	{upperBound: 75, tier: PrizeTier6th, color: "#33FF33", colorName: "緑", itemDefinitionID: "item-125"},
}

func raffleMode(tickets int) (RaffleType, int, int64) {
	if tickets >= SpecialRaffleCost {
		return RaffleSpecial, SpecialRaffleCost, 100
	}
	return RaffleStandard, StandardRaffleCost, 1000
}

func normalizeWeekday(wday int) int {
	normalized := wday % 7
	if normalized < 0 {
		normalized += 7
	}
	return normalized
}

func resolveRaffleItemName(provider ItemDefinitionProvider, itemID string) string {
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
	if raffleType == RaffleSpecial {
		for _, slot := range specialRaffleSlots {
			if roll < slot.upperBound {
				itemID := slot.itemDefinitionID
				if slot.tier == PrizeTierGrand {
					idx := 0
					if len(specialSubRoll) > 0 && specialSubRoll[0] >= 0 {
						idx = specialSubRoll[0] % len(specialGrandPrizeIDs)
					}
					itemID = specialGrandPrizeIDs[idx]
				}
				return RafflePrize{
					Tier:             slot.tier,
					Name:             resolveRaffleItemName(provider, itemID),
					Color:            slot.color,
					ColorName:        slot.colorName,
					ItemDefinitionID: itemID,
				}
			}
		}
		return RafflePrize{
			Tier:      PrizeTierMiss,
			Name:      "なし",
			Color:     "white",
			ColorName: "ホワイト",
		}
	}

	grandPrizeID := dayOfWeekGrandPrizeIDs[normalizeWeekday(wday)]
	for _, slot := range standardRaffleSlots {
		if roll < slot.upperBound {
			itemID := slot.itemDefinitionID
			if slot.tier == PrizeTierGrand {
				itemID = grandPrizeID
			}
			return RafflePrize{
				Tier:             slot.tier,
				Name:             resolveRaffleItemName(provider, itemID),
				Color:            slot.color,
				ColorName:        slot.colorName,
				ItemDefinitionID: itemID,
			}
		}
	}
	return RafflePrize{
		Tier:      PrizeTierMiss,
		Name:      "なし",
		Color:     "#FFFFFF",
		ColorName: "白",
	}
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

	grandPrizeID := dayOfWeekGrandPrizeIDs[normalizeWeekday(wday)]
	tiers := make([]RafflePrizeTier, 0, 7)
	addedSeeds := false
	for _, slot := range standardRaffleSlots {
		if slot.tier == PrizeTier4th {
			if addedSeeds {
				continue
			}
			addedSeeds = true
			tiers = append(tiers, RafflePrizeTier{
				Tier:      slot.tier,
				Color:     slot.color,
				ColorName: slot.colorName,
				Group:     RafflePrizeGroupSeeds,
			})
			continue
		}
		itemID := slot.itemDefinitionID
		if slot.tier == PrizeTierGrand {
			itemID = grandPrizeID
		}
		tiers = append(tiers, RafflePrizeTier{
			Tier:             slot.tier,
			Color:            slot.color,
			ColorName:        slot.colorName,
			ItemDefinitionID: itemID,
			Name:             resolveRaffleItemName(provider, itemID),
		})
	}
	return tiers
}
