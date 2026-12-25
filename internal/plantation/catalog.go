package plantation

import (
	_ "embed"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"

	coreitem "github.com/witchcraze/party2re/internal/core/item"
)

//go:embed seeds.json
var defaultSeedsData []byte

//go:embed fertilizers.json
var defaultFertilizersData []byte

var (
	defaultSeeds          []Seed
	selectableFertilizers []Fertilizer
	unfertilizedDefault   Fertilizer
)

func init() {
	items, err := coreitem.DefaultCatalog()
	if err != nil {
		panic(fmt.Sprintf("plantation: load item catalog: %v", err))
	}
	seeds, err := loadSeeds(defaultSeedsData, items)
	if err != nil {
		panic(fmt.Sprintf("plantation: %v", err))
	}
	ferts, noneFert, err := loadFertilizers(defaultFertilizersData, items)
	if err != nil {
		panic(fmt.Sprintf("plantation: %v", err))
	}
	defaultSeeds = seeds
	selectableFertilizers = ferts
	unfertilizedDefault = noneFert
}

func loadSeeds(data []byte, items *coreitem.Catalog) ([]Seed, error) {
	var seeds []Seed
	if err := jsonv2.Unmarshal(data, &seeds, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("decode seed catalog: %w", err)
	}
	if len(seeds) == 0 {
		return nil, errors.New("seed catalog is empty")
	}
	ids := make(map[string]bool, len(seeds))
	names := make(map[string]bool, len(seeds))
	for i, s := range seeds {
		if s.ID == "" || strings.TrimSpace(s.ID) != s.ID || ids[s.ID] {
			return nil, fmt.Errorf("seed %d: invalid or duplicate id %q", i, s.ID)
		}
		if s.Name == "" || strings.TrimSpace(s.Name) != s.Name || names[s.Name] {
			return nil, fmt.Errorf("seed %q: invalid or duplicate name %q", s.ID, s.Name)
		}
		ids[s.ID] = true
		names[s.Name] = true
		if s.Price <= 0 {
			return nil, fmt.Errorf("seed %q: price %d must be positive", s.ID, s.Price)
		}
		if s.HighBase <= 0 || s.HighRand < 0 {
			return nil, fmt.Errorf("seed %q: invalid high yield range base=%d rand=%d", s.ID, s.HighBase, s.HighRand)
		}
		if s.LowBase <= 0 || s.LowRand < 0 {
			return nil, fmt.Errorf("seed %q: invalid low yield range base=%d rand=%d", s.ID, s.LowBase, s.LowRand)
		}
		if s.HighRate < 0 || s.HighRate > 100 {
			return nil, fmt.Errorf("seed %q: high_rate %d out of range [0, 100]", s.ID, s.HighRate)
		}
		for _, span := range []struct {
			kind       string
			base, span int
		}{
			{"high", s.HighBase, max(1, s.HighRand)},
			{"low", s.LowBase, max(1, s.LowRand)},
		} {
			for offset := 0; offset < span.span; offset++ {
				itemID := fmt.Sprintf("item-%03d", span.base+offset)
				if _, err := items.FindByID(itemID); err != nil {
					return nil, fmt.Errorf("seed %q %s yield %q: %w", s.ID, span.kind, itemID, err)
				}
			}
		}
	}
	return seeds, nil
}

// loadFertilizers validates the fertilizer catalog and resolves item-based
// fertilizer display names from the item catalog.
func loadFertilizers(data []byte, items *coreitem.Catalog) ([]Fertilizer, Fertilizer, error) {
	var rows []Fertilizer
	if err := jsonv2.Unmarshal(data, &rows, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, Fertilizer{}, fmt.Errorf("decode fertilizer catalog: %w", err)
	}
	if len(rows) == 0 {
		return nil, Fertilizer{}, errors.New("fertilizer catalog is empty")
	}
	ids := make(map[string]bool, len(rows))
	names := make(map[string]bool, len(rows))
	itemIDs := make(map[string]bool, len(rows))
	selectable := make([]Fertilizer, 0, len(rows))
	var noneFert Fertilizer
	hasNone := false

	for i, f := range rows {
		if f.ID == "" || strings.TrimSpace(f.ID) != f.ID || ids[f.ID] {
			return nil, Fertilizer{}, fmt.Errorf("fertilizer %d: invalid or duplicate id %q", i, f.ID)
		}
		ids[f.ID] = true
		if f.ProbBonus < 0 || f.ProbBonus > 100 {
			return nil, Fertilizer{}, fmt.Errorf("fertilizer %q: prob_bonus %d out of range [0, 100]", f.ID, f.ProbBonus)
		}
		if f.WitherRate < 0 || f.WitherRate > 100 {
			return nil, Fertilizer{}, fmt.Errorf("fertilizer %q: wither_rate %d out of range [0, 100]", f.ID, f.WitherRate)
		}
		if f.YieldBonus < 0 {
			return nil, Fertilizer{}, fmt.Errorf("fertilizer %q: yield_bonus %d must be non-negative", f.ID, f.YieldBonus)
		}
		if f.IsItem {
			if f.ID == "none" {
				return nil, Fertilizer{}, errors.New("default fertilizer \"none\" must not be an item")
			}
			if f.Price != 0 {
				return nil, Fertilizer{}, fmt.Errorf("fertilizer %q: item fertilizer price %d must be 0", f.ID, f.Price)
			}
			if f.Name != "" {
				return nil, Fertilizer{}, fmt.Errorf("fertilizer %q: item fertilizer name comes from item catalog", f.ID)
			}
			if f.ItemID == "" || itemIDs[f.ItemID] {
				return nil, Fertilizer{}, fmt.Errorf("fertilizer %q: invalid or duplicate item_id %q", f.ID, f.ItemID)
			}
			def, err := items.FindByID(f.ItemID)
			if err != nil {
				return nil, Fertilizer{}, fmt.Errorf("fertilizer %q item %q: %w", f.ID, f.ItemID, err)
			}
			itemIDs[f.ItemID] = true
			f.Name = def.Name
		} else {
			if f.ItemID != "" {
				return nil, Fertilizer{}, fmt.Errorf("fertilizer %q: non-item fertilizer must not set item_id", f.ID)
			}
			if f.Name == "" || strings.TrimSpace(f.Name) != f.Name {
				return nil, Fertilizer{}, fmt.Errorf("fertilizer %q: invalid name %q", f.ID, f.Name)
			}
			if f.ID == "none" {
				if f.Price != 0 {
					return nil, Fertilizer{}, fmt.Errorf("default fertilizer \"none\" price %d must be 0", f.Price)
				}
			} else if f.Price <= 0 {
				return nil, Fertilizer{}, fmt.Errorf("fertilizer %q: price %d must be positive", f.ID, f.Price)
			}
		}
		if names[f.Name] {
			return nil, Fertilizer{}, fmt.Errorf("fertilizer %q: duplicate name %q", f.ID, f.Name)
		}
		names[f.Name] = true
		if f.ID == "none" {
			noneFert = f
			hasNone = true
			continue
		}
		selectable = append(selectable, f)
	}
	if !hasNone {
		return nil, Fertilizer{}, errors.New("fertilizer catalog must define default \"none\"")
	}
	return selectable, noneFert, nil
}

// AllSeeds returns a copy of all available seed definitions.
func AllSeeds() []Seed {
	return slices.Clone(defaultSeeds)
}

// AllFertilizers returns a copy of all available fertilizer definitions.
// Note: "none" is omitted from selectable fertilizers list for sowing/fertilizing.
func AllFertilizers() []Fertilizer {
	return slices.Clone(selectableFertilizers)
}

// FindSeedByID finds a seed by its exact ID.
func FindSeedByID(id string) (Seed, bool) {
	for _, s := range defaultSeeds {
		if s.ID == id {
			return s, true
		}
	}
	return Seed{}, false
}

// resolveSeed resolves a command's seed choice, given as an ID or a name.
func resolveSeed(input string) (Seed, bool) {
	input = strings.TrimSpace(input)
	if s, ok := FindSeedByID(input); ok {
		return s, true
	}
	for _, s := range defaultSeeds {
		if s.Name == input {
			return s, true
		}
	}
	return Seed{}, false
}

// FindFertilizerByID finds a selectable fertilizer by its exact ID. The
// unfertilized default "none" is not selectable; see GetDefaultFertilizer.
func FindFertilizerByID(id string) (Fertilizer, bool) {
	for _, f := range selectableFertilizers {
		if f.ID == id {
			return f, true
		}
	}
	return Fertilizer{}, false
}

// resolveFertilizer resolves a command's fertilizer choice, given as an ID or a name.
func resolveFertilizer(input string) (Fertilizer, bool) {
	input = strings.TrimSpace(input)
	if f, ok := FindFertilizerByID(input); ok {
		return f, true
	}
	for _, f := range selectableFertilizers {
		if f.Name == input {
			return f, true
		}
	}
	return Fertilizer{}, false
}

// GetDefaultFertilizer returns the unfertilized default parameters ("none").
func GetDefaultFertilizer() Fertilizer {
	return unfertilizedDefault
}
