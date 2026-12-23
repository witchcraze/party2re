package blackmarket

import (
	_ "embed"
	jsonv2 "encoding/json/v2"
	"fmt"
)

//go:embed data/blackmarket_prizes.json
var defaultBlackMarketPrizesJSON []byte

//go:embed data/blackmarket_sacrifices.json
var defaultBlackMarketSacrificesJSON []byte

// Prize represents an item obtainable by trading Rare Points or U-Rare Points.
type Prize struct {
	ID               string `json:"id"`
	ItemDefinitionID string `json:"item_definition_id"`
	Name             string `json:"name"`
	Cost             int    `json:"cost"`
	IsURare          bool   `json:"is_u_rare"`
	Description      string `json:"description"`
}

// SacrificeYield defines the point reward for sacrificing a rare item.
type SacrificeYield struct {
	ItemDefinitionID string `json:"item_definition_id"`
	RarePoints       int    `json:"rare_points"`
	URarePoints      int    `json:"u_rare_points"`
}

// Catalog holds all black market prize offerings and sacrifice definitions.
type Catalog struct {
	prizes            []Prize
	prizesByID        map[string]Prize
	regularPrizes     []Prize
	uPrizes           []Prize
	sacrifices        []SacrificeYield
	sacrificesByDefID map[string]SacrificeYield
}

// LoadDefaultCatalog loads the embedded black market prizes and sacrifices.
func LoadDefaultCatalog() (*Catalog, error) {
	return LoadAllCatalogs(defaultBlackMarketPrizesJSON, defaultBlackMarketSacrificesJSON)
}

// LoadAllCatalogs parses prizes and sacrifice data into a complete Catalog.
func LoadAllCatalogs(prizesData, sacrificesData []byte) (*Catalog, error) {
	var prizes []Prize
	if err := jsonv2.Unmarshal(prizesData, &prizes, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("failed to parse black market prizes: %w", err)
	}

	prizesByID := make(map[string]Prize, len(prizes))
	var regularPrizes []Prize
	var uPrizes []Prize
	for _, p := range prizes {
		if p.ID == "" || p.ItemDefinitionID == "" || p.Cost <= 0 {
			return nil, fmt.Errorf("invalid black market prize: %+v", p)
		}
		prizesByID[p.ID] = p
		if p.IsURare {
			uPrizes = append(uPrizes, p)
		} else {
			regularPrizes = append(regularPrizes, p)
		}
	}

	var sacrifices []SacrificeYield
	if err := jsonv2.Unmarshal(sacrificesData, &sacrifices, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("failed to parse black market sacrifices: %w", err)
	}

	sacrificesByDefID := make(map[string]SacrificeYield, len(sacrifices))
	for _, s := range sacrifices {
		if s.ItemDefinitionID == "" || (s.RarePoints <= 0 && s.URarePoints <= 0) {
			return nil, fmt.Errorf("invalid black market sacrifice yield: %+v", s)
		}
		sacrificesByDefID[s.ItemDefinitionID] = s
	}

	return &Catalog{
		prizes:            prizes,
		prizesByID:        prizesByID,
		regularPrizes:     regularPrizes,
		uPrizes:           uPrizes,
		sacrifices:        sacrifices,
		sacrificesByDefID: sacrificesByDefID,
	}, nil
}

// Sacrifices returns all sacrifice definitions.
func (c *Catalog) Sacrifices() []SacrificeYield {
	copied := make([]SacrificeYield, len(c.sacrifices))
	copy(copied, c.sacrifices)
	return copied
}

// Prizes returns all prize offerings.
func (c *Catalog) Prizes() []Prize {
	copied := make([]Prize, len(c.prizes))
	copy(copied, c.prizes)
	return copied
}

// RegularPrizes returns regular rare point prize offerings.
func (c *Catalog) RegularPrizes() []Prize {
	copied := make([]Prize, len(c.regularPrizes))
	copy(copied, c.regularPrizes)
	return copied
}

// UPrizes returns u-rare point prize offerings.
func (c *Catalog) UPrizes() []Prize {
	copied := make([]Prize, len(c.uPrizes))
	copy(copied, c.uPrizes)
	return copied
}

// FindPrizeByID finds a prize by prize ID.
func (c *Catalog) FindPrizeByID(id string) (Prize, bool) {
	p, ok := c.prizesByID[id]
	return p, ok
}

// GetSacrificeYield returns the point yield for a given item definition ID.
func (c *Catalog) GetSacrificeYield(defID string) (SacrificeYield, bool) {
	y, ok := c.sacrificesByDefID[defID]
	return y, ok
}
