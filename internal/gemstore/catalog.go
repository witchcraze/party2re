package gemstore

import (
	_ "embed"
	jsonv2 "encoding/json/v2"
	"fmt"

	coreitem "github.com/witchcraze/party2re/internal/core/item"
)

//go:embed data/gems.json
var rawGemsJSON []byte

//go:embed data/sales.json
var rawSalesJSON []byte

//go:embed data/recipes.json
var rawRecipesJSON []byte

//go:embed data/orb_appraisals.json
var rawOrbAppraisalsJSON []byte

// Gem represents a gem or jewel orb available in the gem store.
type Gem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Price       int    `json:"price"`
	SlotCost    int    `json:"slot_cost"`
	MPCost      int    `json:"mp_cost"`
	Description string `json:"description"`
}

// salesTier lists the gems on sale from MinJobLevel (transfer count) up to the next tier.
type salesTier struct {
	MinJobLevel int      `json:"min_job_level"`
	GemIDs      []string `json:"gem_ids"`
}

// Recipe represents a synthesis formula for creating advanced gems.
type Recipe struct {
	ID            string `json:"id"`
	ResultID      string `json:"result_id"`
	ResultName    string `json:"result_name"`
	Material1     string `json:"material_1"`
	Material1Name string `json:"material_1_name"`
	Material2     string `json:"material_2"`
	Material2Name string `json:"material_2_name"`
}

// OrbAppraisalCandidate represents a single gem outcome and its relative weight within an orb pool.
type OrbAppraisalCandidate struct {
	GemID  string `json:"gem_id"`
	Weight int    `json:"weight"`
}

// OrbAppraisalPool represents the weighted loot pool for an unidentified orb type.
type OrbAppraisalPool struct {
	OrbID      string                  `json:"orb_id"`
	Candidates []OrbAppraisalCandidate `json:"candidates"`
}

// Catalog provides in-memory access to gem definitions, synthesis recipes, and orb appraisal pools.
type Catalog struct {
	gemsByID    map[string]Gem
	gemsByName  map[string]Gem
	allGems     []Gem
	gemRanks    map[string]int
	recipesByID map[string]Recipe
	allRecipes  []Recipe
	orbPools    map[string][]string // by orb item ID, one entry per weight
	salesTiers  []salesTier         // descending MinJobLevel; the last tier starts at 0
	salesByTier []map[string]bool
}

// DefaultCatalog parses and returns the embedded gem store catalog.
func DefaultCatalog() (*Catalog, error) {
	var gems []Gem
	if err := jsonv2.Unmarshal(rawGemsJSON, &gems, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("unmarshal gems catalog: %w", err)
	}

	var recipes []Recipe
	if err := jsonv2.Unmarshal(rawRecipesJSON, &recipes, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("unmarshal recipes catalog: %w", err)
	}

	var tiers []salesTier
	if err := jsonv2.Unmarshal(rawSalesJSON, &tiers, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("unmarshal gem sales tiers: %w", err)
	}

	var orbPools []OrbAppraisalPool
	if err := jsonv2.Unmarshal(rawOrbAppraisalsJSON, &orbPools, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("unmarshal orb appraisals catalog: %w", err)
	}

	c := &Catalog{
		gemsByID:   make(map[string]Gem, len(gems)),
		gemsByName: make(map[string]Gem, len(gems)),
		allGems:    gems,
		gemRanks:   make(map[string]int, len(gems)),
	}

	for i, g := range gems {
		c.gemsByID[g.ID] = g
		c.gemsByName[g.Name] = g
		c.gemRanks[g.ID] = i
	}

	for i, t := range tiers {
		if (i > 0 && t.MinJobLevel >= tiers[i-1].MinJobLevel) || (i == len(tiers)-1 && t.MinJobLevel != 0) {
			return nil, fmt.Errorf("gem sales tiers must descend to min_job_level 0")
		}
		set := make(map[string]bool, len(t.GemIDs))
		for _, id := range t.GemIDs {
			if _, ok := c.gemsByID[id]; !ok {
				return nil, fmt.Errorf("invalid gem_id %q in sales tier %d", id, t.MinJobLevel)
			}
			set[id] = true
		}
		c.salesByTier = append(c.salesByTier, set)
	}
	c.salesTiers = tiers

	items, err := coreitem.DefaultCatalog()
	if err != nil {
		return nil, fmt.Errorf("load recipe item definitions: %w", err)
	}
	if err := c.loadRecipes(recipes, items); err != nil {
		return nil, err
	}

	if err := c.loadOrbPools(orbPools, items); err != nil {
		return nil, err
	}

	return c, nil
}

func (c *Catalog) loadOrbPools(pools []OrbAppraisalPool, items ItemDefinitionProvider) error {
	c.orbPools = make(map[string][]string, len(pools))
	for _, p := range pools {
		if _, err := items.FindByID(p.OrbID); err != nil {
			return fmt.Errorf("invalid orb_id %q in appraisal pools: %w", p.OrbID, err)
		}
		var expanded []string
		for _, cand := range p.Candidates {
			if _, ok := c.gemsByID[cand.GemID]; !ok {
				return fmt.Errorf("invalid gem_id %q in orb %q pool", cand.GemID, p.OrbID)
			}
			weight := cand.Weight
			if weight < 1 {
				weight = 1
			}
			for i := 0; i < weight; i++ {
				expanded = append(expanded, cand.GemID)
			}
		}
		c.orbPools[p.OrbID] = expanded
	}
	return nil
}

// FindGemByID finds a gem by its ID.
func (c *Catalog) FindGemByID(id string) (Gem, bool) {
	g, ok := c.gemsByID[id]
	return g, ok
}

// FindGemByName finds a gem by its display name.
func (c *Catalog) FindGemByName(name string) (Gem, bool) {
	g, ok := c.gemsByName[name]
	return g, ok
}

// AllGems returns all registered gems.
func (c *Catalog) AllGems() []Gem {
	result := make([]Gem, len(c.allGems))
	copy(result, c.allGems)
	return result
}

// GemRank returns the catalog index of the gem for sorting (lower is earlier).
// gems.json lists gems in legacy @gems number order, so this is that order.
func (c *Catalog) GemRank(id string) int {
	if rank, ok := c.gemRanks[id]; ok {
		return rank
	}
	return 9999
}

// GetGemsForJobLevel returns the gems on sale at the given job_lv (transfer count), in catalog order.
func (c *Catalog) GetGemsForJobLevel(jobLevel int) []Gem {
	var eligible []Gem
	for _, g := range c.allGems {
		if c.IsOnSale(g.ID, jobLevel) {
			eligible = append(eligible, g)
		}
	}
	return eligible
}

// IsOnSale reports whether the gem is in the sales list of the tier for jobLevel.
// Tiers are explicit lists, not thresholds: a higher tier may drop a gem a lower tier sells.
func (c *Catalog) IsOnSale(gemID string, jobLevel int) bool {
	for i, t := range c.salesTiers {
		if jobLevel >= t.MinJobLevel {
			return c.salesByTier[i][gemID]
		}
	}
	return false
}

// FindRecipeByID finds a recipe by its ID.
func (c *Catalog) FindRecipeByID(id string) (Recipe, bool) {
	r, ok := c.recipesByID[id]
	return r, ok
}

// AllRecipes returns all registered recipes.
func (c *Catalog) AllRecipes() []Recipe {
	result := make([]Recipe, len(c.allRecipes))
	copy(result, c.allRecipes)
	return result
}

// AppraiseUnidentifiedItem draws the gem revealed by an orb item from its weighted pool; ok is false for any other item.
func (c *Catalog) AppraiseUnidentifiedItem(orbID string, random RandomSource) (Gem, bool, error) {
	gemIDs, ok := c.orbPools[orbID]
	if !ok || len(gemIDs) == 0 {
		return Gem{}, false, nil
	}

	if random == nil {
		random = DefaultRandomSource()
	}

	idx, err := random.Intn(len(gemIDs))
	if err != nil {
		return Gem{}, true, fmt.Errorf("generate random index for orb %s: %w", orbID, err)
	}
	if idx < 0 || idx >= len(gemIDs) {
		idx = 0
	}

	gemID := gemIDs[idx]
	gem, ok := c.FindGemByID(gemID)
	if !ok {
		return Gem{}, true, fmt.Errorf("gem %q in orb %q pool not found in catalog", gemID, orbID)
	}

	return gem, true, nil
}
