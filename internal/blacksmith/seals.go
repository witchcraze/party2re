package blacksmith

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/witchcraze/party2re/internal/core/item"
)

// Seal represents an authentic weapon seal (刻印) from legacy Party2 (_data.cgi:2209-2230).
type Seal struct {
	ID                  int      `json:"id"`
	Name                string   `json:"name"`
	CrystalCost         int      `json:"crystal_cost"`
	AttackBonus         int      `json:"attack_bonus"`
	WeightBonus         int      `json:"weight_bonus"`
	Description         string   `json:"description"`
	ApplicableWeaponIDs []string `json:"applicable_weapon_ids,omitempty"` // empty means all weapons (1..71)
}

//go:embed seals.json
var defaultSealsData []byte

// Seals is the canonical catalog of all 12 authentic weapon seals loaded from seals.json.
var Seals = mustLoadDefaultSeals()

func mustLoadDefaultSeals() []Seal {
	items, err := item.DefaultCatalog()
	if err != nil {
		panic(fmt.Sprintf("blacksmith: load item catalog for seals: %v", err))
	}
	seals, err := loadSealCatalog(defaultSealsData, items)
	if err != nil {
		panic(fmt.Sprintf("blacksmith: %v", err))
	}
	return seals
}

func loadSealCatalog(data []byte, items *item.Catalog) ([]Seal, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var seals []Seal
	if err := dec.Decode(&seals); err != nil {
		return nil, fmt.Errorf("decode seal catalog: %w", err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return nil, fmt.Errorf("decode seal catalog: unexpected trailing content")
	}
	if len(seals) == 0 {
		return nil, fmt.Errorf("seal catalog is empty")
	}
	seenNames := make(map[string]struct{}, len(seals))
	for i, seal := range seals {
		expectedID := i + 1
		if seal.ID != expectedID {
			return nil, fmt.Errorf("seal[%d] has id %d, want sequential %d", i, seal.ID, expectedID)
		}
		if seal.Name == "" || strings.TrimSpace(seal.Name) != seal.Name {
			return nil, fmt.Errorf("seal %d name is blank or has surrounding whitespace", seal.ID)
		}
		if _, dup := seenNames[seal.Name]; dup {
			return nil, fmt.Errorf("duplicate seal name %q", seal.Name)
		}
		seenNames[seal.Name] = struct{}{}
		if seal.CrystalCost <= 0 {
			return nil, fmt.Errorf("seal %d crystal_cost must be positive, got %d", seal.ID, seal.CrystalCost)
		}
		if seal.Description == "" || strings.TrimSpace(seal.Description) != seal.Description {
			return nil, fmt.Errorf("seal %d description is blank or has surrounding whitespace", seal.ID)
		}
		seenWeapons := make(map[string]struct{}, len(seal.ApplicableWeaponIDs))
		for j, wid := range seal.ApplicableWeaponIDs {
			if wid == "" || strings.TrimSpace(wid) != wid {
				return nil, fmt.Errorf("seal %d applicable_weapon_ids[%d] is blank or has surrounding whitespace", seal.ID, j)
			}
			if _, dup := seenWeapons[wid]; dup {
				return nil, fmt.Errorf("seal %d has duplicate applicable weapon ID %q", seal.ID, wid)
			}
			seenWeapons[wid] = struct{}{}
			def, err := items.FindByID(wid)
			if err != nil {
				return nil, fmt.Errorf("seal %d applicable weapon ID %q: %w", seal.ID, wid, err)
			}
			if def.Slot != item.SlotMainHand {
				return nil, fmt.Errorf("seal %d applicable weapon ID %q has slot %q, want %q", seal.ID, wid, def.Slot, item.SlotMainHand)
			}
		}
	}
	return seals, nil
}

// GetSeal returns the seal definition by ID (1..12).
func GetSeal(id int) (Seal, bool) {
	if id < 1 || id > len(Seals) {
		return Seal{}, false
	}
	return Seals[id-1], true
}

// CanApplySeal checks if a seal can be placed on a specific weapon definition ID (_can_add_wea_seals in blacksmith.cgi).
func CanApplySeal(weaponDefID string, sealID int) bool {
	seal, ok := GetSeal(sealID)
	if !ok {
		return false
	}
	cleanID := strings.TrimSpace(weaponDefID)
	if cleanID == "" {
		return false
	}
	// Universal seals (IDs 1..6) apply to all weapons
	if len(seal.ApplicableWeaponIDs) == 0 {
		return true
	}
	return slices.Contains(seal.ApplicableWeaponIDs, cleanID)
}

// ListAvailableSeals returns all seals applicable to the specified weapon.
func ListAvailableSeals(weaponDefID string) []Seal {
	cleanID := strings.TrimSpace(weaponDefID)
	var available []Seal
	for _, seal := range Seals {
		if len(seal.ApplicableWeaponIDs) == 0 || slices.Contains(seal.ApplicableWeaponIDs, cleanID) {
			available = append(available, seal)
		}
	}
	return available
}
