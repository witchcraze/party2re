package town

import (
	_ "embed"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
)

var (
	ErrTownNotFound      = errors.New("town not found")
	ErrInvalidHouseStyle = errors.New("invalid house style for town")
)

// Town represents configuration and metadata for a game town.
type Town struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Price       int      `json:"price"`
	CycleDays   int      `json:"cycle_days"`
	MaxHouses   int      `json:"max_houses"`
	HouseStyles []string `json:"house_styles"`
}

//go:embed towns.json
var defaultTownsData []byte

var (
	orderedTowns []Town
	townsByID    map[string]Town
)

func init() {
	list, byID, err := loadTowns(defaultTownsData)
	if err != nil {
		panic(fmt.Sprintf("town: %v", err))
	}
	orderedTowns = list
	townsByID = byID
}

func loadTowns(data []byte) ([]Town, map[string]Town, error) {
	var rows []Town
	if err := jsonv2.Unmarshal(data, &rows, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, nil, fmt.Errorf("decode town catalog: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil, errors.New("town catalog is empty")
	}
	byID := make(map[string]Town, len(rows))
	names := make(map[string]bool, len(rows))
	for i, t := range rows {
		if t.ID == "" || strings.TrimSpace(t.ID) != t.ID {
			return nil, nil, fmt.Errorf("town %d: invalid id %q", i, t.ID)
		}
		if _, dup := byID[t.ID]; dup {
			return nil, nil, fmt.Errorf("town %q: duplicate id", t.ID)
		}
		if t.Name == "" || strings.TrimSpace(t.Name) != t.Name || names[t.Name] {
			return nil, nil, fmt.Errorf("town %q: invalid or duplicate name %q", t.ID, t.Name)
		}
		if t.Price <= 0 {
			return nil, nil, fmt.Errorf("town %q: price %d must be positive", t.ID, t.Price)
		}
		if t.CycleDays <= 0 {
			return nil, nil, fmt.Errorf("town %q: cycle_days %d must be positive", t.ID, t.CycleDays)
		}
		if t.MaxHouses <= 0 {
			return nil, nil, fmt.Errorf("town %q: max_houses %d must be positive", t.ID, t.MaxHouses)
		}
		if len(t.HouseStyles) == 0 {
			return nil, nil, fmt.Errorf("town %q: house_styles must not be empty", t.ID)
		}
		styles := make(map[string]bool, len(t.HouseStyles))
		for _, style := range t.HouseStyles {
			if style == "" || strings.TrimSpace(style) != style || styles[style] {
				return nil, nil, fmt.Errorf("town %q: invalid or duplicate house style %q", t.ID, style)
			}
			styles[style] = true
		}
		names[t.Name] = true
		byID[t.ID] = t
	}
	return rows, byID, nil
}

func cloneTown(t Town) Town {
	t.HouseStyles = slices.Clone(t.HouseStyles)
	return t
}

// GetTown returns the Town metadata for the specified ID.
func GetTown(id string) (Town, bool) {
	t, ok := townsByID[strings.TrimSpace(id)]
	if !ok {
		return Town{}, false
	}
	return cloneTown(t), true
}

// AllTowns returns a list of all configured towns in standard order.
func AllTowns() []Town {
	res := make([]Town, len(orderedTowns))
	for i, t := range orderedTowns {
		res[i] = cloneTown(t)
	}
	return res
}

// IsValidHouseStyle verifies if the given houseStyle is permitted in townID.
func IsValidHouseStyle(townID, houseStyle string) bool {
	t, ok := townsByID[strings.TrimSpace(townID)]
	if !ok {
		return false
	}
	return slices.Contains(t.HouseStyles, houseStyle)
}
