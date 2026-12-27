package depot

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/id"
)

// effectiveJobLevel returns the job-change count used for depot capacity.
func effectiveJobLevel(char corecharacter.Character) int {
	return char.JobLevel
}

func (s *Service) findOrCreateDepot(ctx context.Context, characterID string, char corecharacter.Character) (Depot, error) {
	dep, err := FindOrCreate(ctx, s.depotRepo, char)
	if err != nil {
		return Depot{}, err
	}
	dep.ItemDefs = s.itemDefs
	return dep, nil
}

func (s *Service) saveDepot(ctx context.Context, dep Depot) error {
	if err := s.depotRepo.Save(ctx, dep); err != nil {
		return fmt.Errorf("save depot: %w", err)
	}
	return nil
}

func validateItemOp(characterID string, itemInstanceID string) error {
	if strings.TrimSpace(characterID) == "" {
		return ErrInvalidCharacterID
	}
	if strings.TrimSpace(itemInstanceID) == "" {
		return ErrInvalidItemInstanceID
	}
	return nil
}

func mapEconomyError(err error) error {
	if errors.Is(err, economy.ErrInsufficientGold) {
		return ErrInsufficientFunds
	}
	if errors.Is(err, economy.ErrCharacterNotFound) {
		return corecharacter.ErrNotFound
	}
	return err
}

type legacySortItem struct {
	instance item.Instance
	kind, no int
}

// withLegacySortKeys resolves each instance's stored kind/number through the
// item catalog. Missing definitions or non-canonical identities are errors
// rather than guessed classifications.
func (s *Service) withLegacySortKeys(items []item.Instance) ([]legacySortItem, error) {
	keyed := make([]legacySortItem, len(items))
	for i, inst := range items {
		_, kind, no, err := s.legacyDefinition("sort", inst.DefinitionID)
		if err != nil {
			return nil, err
		}
		keyed[i] = legacySortItem{instance: inst, kind: kind, no: no}
	}
	return keyed, nil
}

// legacyDefinition returns a definition with its legacy stored kind
// (1 weapon, 2 armor, 3 held item) and number.
func (s *Service) legacyDefinition(op, definitionID string) (item.Definition, int, int, error) {
	if s.itemDefs == nil {
		return item.Definition{}, 0, 0, fmt.Errorf("depot %s requires item definitions", op)
	}
	def, err := s.itemDefs.FindByID(definitionID)
	if err != nil {
		return item.Definition{}, 0, 0, fmt.Errorf("%s depot item %s: %w", op, definitionID, err)
	}
	kind, no, err := def.LegacyStorageKey()
	if err != nil {
		return item.Definition{}, 0, 0, fmt.Errorf("%s depot item %s: %w", op, definitionID, err)
	}
	return def, kind, no, nil
}

// Receipt is a command's resulting Depot with the catalog names its place-log
// echo shows (depot.cgi $npc_com).
type Receipt struct {
	Depot
	ItemName      string // deposited, withdrawn or sent definition
	ReturnedName  string // withdrawal: the hand occupant returned to storage
	RecipientID   string
	RecipientName string
	// Registered names the held items this withdrawal newly entered in the item collection.
	Registered []string
	Sales      []Sale
}

// Sale is one sold instance and its price.
type Sale struct {
	Name  string
	Price int
}

// itemName is display-only, so a missing catalog leaves it empty.
func (s *Service) itemName(definitionID string) string {
	if s.itemDefs == nil {
		return ""
	}
	def, err := s.itemDefs.FindByID(definitionID)
	if err != nil {
		return ""
	}
	return def.Name
}

func (s *Service) depotSnapshot(ctx context.Context, char corecharacter.Character) (Depot, error) {
	dep, err := s.depotRepo.FindByCharacterID(ctx, char.ID)
	if errors.Is(err, ErrNotFound) {
		newDep, err := NewDepotWithCapacity(char.ID, effectiveJobLevel(char), 0, char.OverDepot)
		if err != nil {
			return Depot{}, err
		}
		newDep.ItemDefs = s.itemDefs
		return newDep, nil
	}
	if err != nil {
		return Depot{}, err
	}
	dep.RefreshCapacity(char.JobLevel, char.OverDepot)
	dep.ItemDefs = s.itemDefs
	return dep, nil
}

// GetDepot returns the current depot state for the given character, computing dynamic capacity.
func (s *Service) GetDepot(ctx context.Context, characterID string) (Depot, error) {
	if strings.TrimSpace(characterID) == "" {
		return Depot{}, ErrInvalidCharacterID
	}
	char, err := s.charRepo.FindByID(ctx, characterID)
	if err != nil {
		return Depot{}, err
	}
	return s.depotSnapshot(ctx, char)
}

// DepositItem deposits an item from character inventory into the depot.
// Transaction: ExecuteTransaction.
// Lock Order: characters(2) -> inventory_items/equipment_slots(3) -> character_depots/depot_items(5).
func (s *Service) DepositItem(ctx context.Context, characterID string, itemInstanceID string) (Receipt, error) {
	if err := validateItemOp(characterID, itemInstanceID); err != nil {
		return Receipt{}, err
	}
	var resultDepot Depot
	var name string
	req := economy.TransactionRequest{CharacterID: characterID, LockInventory: true}
	_, err := s.runner.ExecuteTransaction(ctx, req, func(tc *economy.TxContext) error {
		itemInstance, found := tc.Inventory.Find(itemInstanceID)
		if !found {
			return ErrItemNotFound
		}
		if _, err := s.detachEquipment(tc.Context, &tc.Character, itemInstanceID); err != nil {
			return err
		}
		dep, err := s.findOrCreateDepot(tc.Context, characterID, tc.Character)
		if err != nil {
			return err
		}
		if err := dep.AddItem(itemInstance); err != nil {
			return err
		}
		name = s.itemName(itemInstance.DefinitionID)
		if err := tc.Inventory.Consume(itemInstanceID, itemInstance.Quantity); err != nil {
			return err
		}
		if err := s.saveDepot(tc.Context, dep); err != nil {
			return err
		}
		resultDepot = dep
		return nil
	})
	if err != nil {
		return Receipt{}, mapEconomyError(err)
	}
	return Receipt{Depot: resultDepot, ItemName: name}, nil
}

// WithdrawItem swaps one unit of a depot row into the matching legacy hand
// (weapon, armor or held item; depot.cgi:208–288 hikidasu). The previous
// occupant returns to that row without a capacity check, gear is equipped,
// weapon/armor customization is cleared and all held hand items are recorded in the
// Collection book, all in one transaction. While held gold fits in the wallet,
// hikidasu collects it instead (depot.cgi:211–215): the collected amounts are
// returned, items are untouched and itemInstanceID may be empty.
// Lock Order: characters(2) -> inventory_items/equipment_slots(3) -> character_depots/depot_items(5).
func (s *Service) WithdrawItem(ctx context.Context, characterID string, itemInstanceID string) (Receipt, []Remittance, error) {
	if strings.TrimSpace(characterID) == "" {
		return Receipt{}, nil, ErrInvalidCharacterID
	}
	var result Receipt
	var resultDepot Depot
	var collected []Remittance
	req := economy.TransactionRequest{CharacterID: characterID, LockInventory: true}
	_, err := s.runner.ExecuteTransaction(ctx, req, func(tc *economy.TxContext) error {
		result = Receipt{}
		var err error
		if collected, err = s.collectRemittances(tc.Context, &tc.Character); err != nil || len(collected) > 0 {
			if err == nil {
				resultDepot, err = s.findOrCreateDepot(tc.Context, characterID, tc.Character)
			}
			return err
		}
		if strings.TrimSpace(itemInstanceID) == "" {
			return ErrInvalidItemInstanceID
		}
		eq, err := s.lockEquipment(tc.Context, characterID)
		if err != nil {
			return err
		}
		dep, err := s.depotRepo.FindByCharacterIDForUpdate(tc.Context, characterID)
		if err != nil {
			return err
		}
		dep.RefreshCapacity(tc.Character.JobLevel, tc.Character.OverDepot)
		dep.ItemDefs = s.itemDefs
		index := slices.IndexFunc(dep.Items, func(i item.Instance) bool { return i.ID == itemInstanceID })
		if index < 0 {
			return ErrItemNotFound
		}
		def, kind, _, err := s.legacyDefinition("withdraw", dep.Items[index].DefinitionID)
		if err != nil {
			return err
		}
		var occupants []item.Instance
		result.ItemName = def.Name
		for _, held := range tc.Inventory.Items {
			heldDef, heldKind, _, err := s.legacyDefinition("withdraw", held.DefinitionID)
			if err != nil {
				return err
			}
			if heldKind == kind {
				occupants = append(occupants, held)
				result.ReturnedName = heldDef.Name
			}
		}
		if len(occupants) > 1 {
			return ErrInventoryFull // An ambiguous hand is not guessed.
		}

		taken, err := dep.ConsumeOne(itemInstanceID)
		if err != nil {
			return err
		}
		if index < len(dep.Items) && dep.Items[index].ID == itemInstanceID {
			taken.ID = id.New() // The remaining stack keeps its identity.
		}
		unlinked := false
		for _, old := range occupants {
			if eq != nil {
				if unlinked, err = eq.Detach(&tc.Character, old.ID); err != nil {
					return err
				}
			}
			if err := tc.Inventory.Consume(old.ID, old.Quantity); err != nil {
				return err
			}
			dep.ReturnAt(index, old)
		}
		switch kind {
		case 1:
			tc.Character.ClearWeaponCustomization()
		case 2:
			tc.Character.ClearArmorCustomization()
		}
		if err := tc.Inventory.Add(taken); err != nil {
			return ErrInventoryFull
		}
		if eq != nil {
			// equipment_slots references inventory_items: unlink before the
			// runner deletes the old row, link after the new row exists.
			if unlinked {
				if err := s.equipment.Save(tc.Context, *eq); err != nil {
					return err
				}
			}
			if def.Slot != item.SlotNone {
				if err := s.invRepo.Save(tc.Context, tc.Inventory); err != nil {
					return err
				}
				if _, err := eq.Equip(&tc.Inventory, def, taken.ID); err != nil {
					return err
				}
				if err := s.equipment.Save(tc.Context, *eq); err != nil {
					return err
				}
			}
		}
		if err := s.saveDepot(tc.Context, dep); err != nil {
			return err
		}
		if s.collector != nil {
			if result.Registered, err = s.collector.RecordHeldItems(tc.Context, characterID, tc.Inventory); err != nil {
				return err
			}
		}
		resultDepot = dep
		return nil
	})
	if err != nil {
		return Receipt{}, nil, mapEconomyError(err)
	}
	result.Depot = resultDepot
	return result, collected, nil
}

// SellItem sells a single item from the depot for 50% of its base catalog price.
// Transaction: delegates to SellItems (ExecuteTransaction).
// Lock Order: characters(2) -> character_depots/depot_items(5).
func (s *Service) SellItem(ctx context.Context, characterID string, itemInstanceID string) (Receipt, int, error) {
	if err := validateItemOp(characterID, itemInstanceID); err != nil {
		return Receipt{}, 0, err
	}
	return s.SellItems(ctx, characterID, []string{itemInstanceID})
}

// SalePayout is the gold a stored stack sells for: half the unit price, per unit (depot.cgi uru).
func SalePayout(def item.Definition, quantity int) (int, error) {
	if def.Price < 0 {
		return 0, ErrInvalidAmount
	}
	if quantity <= 0 {
		return 0, ErrInvalidQuantity
	}
	return economy.SafeMultiply(def.Price/2, quantity)
}

// SellItems sells multiple items from the depot in an atomic batch.
// Transaction: ExecuteTransaction.
// Lock Order: characters(2) -> character_depots/depot_items(5).
func (s *Service) SellItems(ctx context.Context, characterID string, itemInstanceIDs []string) (Receipt, int, error) {
	if strings.TrimSpace(characterID) == "" {
		return Receipt{}, 0, ErrInvalidCharacterID
	}
	if len(itemInstanceIDs) == 0 {
		return Receipt{}, 0, ErrEmptyItemList
	}
	var resultDepot Depot
	var sales []Sale
	var totalGoldEarned int
	req := economy.TransactionRequest{CharacterID: characterID}
	_, err := s.runner.ExecuteTransaction(ctx, req, func(tc *economy.TxContext) error {
		dep, err := s.findOrCreateDepot(tc.Context, characterID, tc.Character)
		if err != nil {
			return err
		}
		// Validate every target and its valuation before deleting any assets.
		sales = sales[:0]
		seen := make(map[string]bool, len(itemInstanceIDs))
		for _, targetID := range itemInstanceIDs {
			if seen[targetID] {
				return ErrItemNotFound
			}
			seen[targetID] = true
			found := false
			for _, existing := range dep.Items {
				if existing.ID == targetID {
					if s.itemDefs == nil {
						return fmt.Errorf("depot sale requires item definitions")
					}
					def, err := s.itemDefs.FindByID(existing.DefinitionID)
					if err != nil {
						return fmt.Errorf("value depot item %s: %w", existing.DefinitionID, err)
					}
					price, err := SalePayout(def, existing.Quantity)
					if err != nil {
						return err
					}
					totalGoldEarned, err = economy.SafeAdd(totalGoldEarned, price)
					if err != nil {
						return err
					}
					sales = append(sales, Sale{Name: def.Name, Price: price})
					found = true
					break
				}
			}
			if !found {
				return ErrItemNotFound
			}
		}

		for _, targetID := range itemInstanceIDs {
			if _, err := dep.PurgeSlot(targetID); err != nil {
				return err
			}
		}

		tc.AddGrant(economy.ResourceGrant{Gold: totalGoldEarned})
		if err := s.saveDepot(tc.Context, dep); err != nil {
			return err
		}
		resultDepot = dep
		return nil
	})
	if err != nil {
		return Receipt{}, 0, mapEconomyError(err)
	}
	return Receipt{Depot: resultDepot, Sales: sales}, totalGoldEarned, nil
}

// SortItems orders depot items by the original stored kind (1 weapon, 2 armor,
// 3 item-catalog entry including shields and accessories) and then by numeric
// item number (depot.cgi seiton). Equal keys keep their existing order.
// A definition without a resolvable key fails the sort and leaves the depot unchanged.
func (s *Service) SortItems(ctx context.Context, characterID string) (Depot, error) {
	if strings.TrimSpace(characterID) == "" {
		return Depot{}, ErrInvalidCharacterID
	}
	var resultDepot Depot
	req := economy.TransactionRequest{CharacterID: characterID}
	_, err := s.runner.ExecuteTransaction(ctx, req, func(tc *economy.TxContext) error {
		dep, err := s.findOrCreateDepot(tc.Context, characterID, tc.Character)
		if err != nil {
			return err
		}
		keyed, err := s.withLegacySortKeys(dep.Items)
		if err != nil {
			return err
		}
		sort.SliceStable(keyed, func(i, j int) bool {
			if keyed[i].kind != keyed[j].kind {
				return keyed[i].kind < keyed[j].kind
			}
			return keyed[i].no < keyed[j].no
		})
		for i := range keyed {
			dep.Items[i] = keyed[i].instance
		}
		if err := s.saveDepot(tc.Context, dep); err != nil {
			return err
		}
		resultDepot = dep
		return nil
	})
	if err != nil {
		return Depot{}, mapEconomyError(err)
	}
	return resultDepot, nil
}

// Expand expands depot capacity by 5 slots, consuming tiered gold cost up to 20 times.
func (s *Service) Expand(ctx context.Context, characterID string) (Depot, error) {
	if strings.TrimSpace(characterID) == "" {
		return Depot{}, ErrInvalidCharacterID
	}
	var resultDepot Depot
	req := economy.TransactionRequest{CharacterID: characterID}
	_, err := s.runner.ExecuteTransaction(ctx, req, func(tc *economy.TxContext) error {
		dep, err := s.findOrCreateDepot(tc.Context, characterID, tc.Character)
		if err != nil {
			return err
		}
		if dep.ExDepot >= MaxExDepot {
			return ErrDepotMaxExpanded
		}
		cost, err := ExpansionCost(dep.ExDepot)
		if err != nil {
			return err
		}
		if tc.Character.Money < cost {
			return ErrInsufficientFunds
		}
		if err := tc.Character.DeductMoney(cost); err != nil {
			return ErrInsufficientFunds
		}
		if err := s.charRepo.Update(tc.Context, tc.Character); err != nil {
			return err
		}
		dep.ExDepot++
		dep.RefreshCapacity(tc.Character.JobLevel, tc.Character.OverDepot)
		if err := s.saveDepot(tc.Context, dep); err != nil {
			return err
		}
		resultDepot = dep
		return nil
	})
	if err != nil {
		return Depot{}, mapEconomyError(err)
	}
	return resultDepot, nil
}
