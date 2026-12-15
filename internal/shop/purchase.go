package shop

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
)

type PurchaseResult struct {
	Character          corecharacter.Character
	Inventory          coreinventory.Inventory
	Depot              *depot.Depot
	ItemInstance       item.Instance
	ItemName           string
	TotalPrice         int
	TransferredToDepot bool
}

type BatchPurchaseItemRequest struct {
	ItemDefinitionID string `json:"item_definition_id"`
	Quantity         int    `json:"quantity"`
}

type BatchPurchaseResult struct {
	Character  corecharacter.Character `json:"character"`
	Depot      depot.Depot             `json:"depot"`
	Purchased  []item.Instance         `json:"purchased"`
	ItemNames  map[string]string       `json:"-"`
	TotalPrice int                     `json:"total_price"`
}

// activeHelperItems aborts on a failed helper read, as legacy get_helper_item does.
func (s *Service) activeHelperItems(ctx context.Context) ([]string, error) {
	if s.helper == nil {
		return nil, nil
	}
	return s.helper.GetActiveHelperItemIDs(ctx, time.Now())
}

// helperExcludes reports whether a helper request hides itemID from a listing.
// Legacy armor batch purchase reads weapon requests by number
// (armor.cgi matomete_kau: get_helper_item(1)), so a requested armor stays
// batch-purchasable and armor-NN is hidden while weapon-NN is requested.
func helperExcludes(active []string, shopType ShopType, itemID string, batch bool) bool {
	if no, ok := strings.CutPrefix(itemID, "armor-"); ok && batch && shopType == ShopTypeArmor {
		itemID = "weapon-" + no
	}
	return slices.Contains(active, itemID)
}

// PurchaseInShop buys one unit, as legacy ＠かう does: into the empty hand
// field, otherwise to the Depot.
func (s *Service) PurchaseInShop(ctx context.Context, characterID string, shopType ShopType, itemDefinitionID string) (PurchaseResult, error) {
	if characterID == "" {
		return PurchaseResult{}, corecharacter.ErrNotFound
	}
	if !ValidateShopType(shopType) {
		return PurchaseResult{}, ErrInvalidShopType
	}

	definition, err := s.catalog.FindByID(itemDefinitionID)
	if err != nil {
		return PurchaseResult{}, ErrItemNotFound
	}

	if active, err := s.activeHelperItems(ctx); err != nil {
		return PurchaseResult{}, err
	} else if helperExcludes(active, shopType, itemDefinitionID, false) {
		return PurchaseResult{}, ErrItemUnavailable
	}

	totalPrice, err := s.CalculateRetailPrice(shopType, itemDefinitionID, definition.Price)
	if err != nil {
		return PurchaseResult{}, err
	}

	var (
		purchasedInst      item.Instance
		purchasedDepot     *depot.Depot
		transferredToDepot bool
	)

	res, err := s.economy.ExecuteTransaction(ctx, economy.TransactionRequest{
		CharacterID: characterID,
		CostFunc: func(char corecharacter.Character) (economy.ResourceCost, error) {
			sales, err := GetSalesItemIDs(shopType, char.JobLevel)
			if err != nil {
				return economy.ResourceCost{}, err
			}
			if !slices.Contains(sales, itemDefinitionID) {
				return economy.ResourceCost{}, ErrItemNotFound
			}
			return economy.ResourceCost{Gold: totalPrice}, nil
		},
		LockInventory: true,
	}, func(tc *economy.TxContext) error {
		if !tc.Inventory.IsFull(itemDefinitionID) {
			newInst, err := item.NewInstance(itemDefinitionID, 1)
			if err != nil {
				return err
			}
			if err := tc.Inventory.Add(newInst); err != nil {
				return fmt.Errorf("%w: %v", economy.ErrInventoryFull, err)
			}

			if s.equipment != nil && definition.Slot != item.SlotNone {
				// Persist the new inventory_items row before equipment_slots references it (FK constraint).
				if err := s.inventories.Save(tc, tc.Inventory); err != nil {
					return err
				}
				eq, err := s.equipment.FindByCharacterIDForUpdate(tc, tc.Character.ID)
				if err != nil {
					return err
				}
				switch definition.Slot {
				case item.SlotMainHand:
					if tc.Character.WeaponCustomName != "" || tc.Character.WeaponSeal != 0 {
						tc.Character.ClearWeaponCustomization()
					}
				case item.SlotBody:
					if tc.Character.ArmorCustomName != "" {
						tc.Character.ClearArmorCustomization()
					}
				}
				if _, err := eq.Equip(&tc.Inventory, definition, newInst.ID); err != nil {
					return err
				}
				if err := s.equipment.Save(tc, eq); err != nil {
					return err
				}
			}

			if s.recorder != nil {
				if err := s.recorder.RecordItemDiscovered(tc, tc.Character.ID, definition.ID, definition.Name, item.LegacyCollectionCategory(definition.LegacyHandKind())); err != nil {
					return err
				}
			}

			purchasedInst = newInst
			return nil
		}

		// Slot occupied: Transfer to Depot (Rank 5)
		if s.depots == nil {
			return ErrDepotNotConfigured
		}

		dep, err := depot.FindOrCreate(tc, s.depots, tc.Character)
		if err != nil {
			return err
		}

		inst, err := item.NewInstance(itemDefinitionID, 1)
		if err != nil {
			return err
		}
		dep.Deliver(inst)

		if err := s.depots.Save(tc, dep); err != nil {
			return err
		}

		purchasedInst = inst
		purchasedDepot = &dep
		transferredToDepot = true
		return nil
	})
	if err != nil {
		if errors.Is(err, economy.ErrInsufficientGold) {
			return PurchaseResult{}, ErrInsufficientFunds
		}
		if errors.Is(err, economy.ErrCharacterNotFound) || errors.Is(err, economy.ErrInvalidCharacterID) {
			return PurchaseResult{}, corecharacter.ErrNotFound
		}
		return PurchaseResult{}, err
	}

	return PurchaseResult{
		Character:          res.Character,
		Inventory:          res.Inventory,
		Depot:              purchasedDepot,
		ItemInstance:       purchasedInst,
		ItemName:           definition.Name,
		TotalPrice:         totalPrice,
		TransferredToDepot: transferredToDepot,
	}, nil
}

// BatchPurchase purchases multiple items atomically and delivers ALL of them directly to depot.
func (s *Service) BatchPurchase(ctx context.Context, characterID string, shopType ShopType, items []BatchPurchaseItemRequest) (BatchPurchaseResult, error) {
	if len(items) == 0 {
		return BatchPurchaseResult{}, ErrEmptyPurchaseList
	}
	if characterID == "" {
		return BatchPurchaseResult{}, corecharacter.ErrNotFound
	}
	if !SupportsBatchPurchase(shopType) {
		return BatchPurchaseResult{}, ErrInvalidShopType
	}
	if s.depots == nil {
		return BatchPurchaseResult{}, ErrDepotNotConfigured
	}

	for _, it := range items {
		if it.Quantity <= 0 || it.Quantity > MaxTransactionQuantity {
			return BatchPurchaseResult{}, ErrInvalidQuantity
		}
	}
	active, err := s.activeHelperItems(ctx)
	if err != nil {
		return BatchPurchaseResult{}, err
	}
	for _, it := range items {
		if helperExcludes(active, shopType, it.ItemDefinitionID, true) {
			return BatchPurchaseResult{}, ErrItemUnavailable
		}
	}

	var (
		totalPrice     int
		instances      []item.Instance
		names          map[string]string
		purchasedDepot depot.Depot
	)

	res, err := s.economy.ExecuteTransaction(ctx, economy.TransactionRequest{
		CharacterID: characterID,
		CostFunc: func(char corecharacter.Character) (economy.ResourceCost, error) {
			salesIDs, err := GetSalesItemIDs(shopType, char.JobLevel)
			if err != nil {
				return economy.ResourceCost{}, err
			}

			totalPrice = 0
			instances = make([]item.Instance, 0, len(items))
			names = make(map[string]string, len(items))
			for _, it := range items {
				if !slices.Contains(salesIDs, it.ItemDefinitionID) {
					return economy.ResourceCost{}, ErrItemNotFound
				}

				def, err := s.catalog.FindByID(it.ItemDefinitionID)
				if err != nil {
					return economy.ResourceCost{}, ErrItemNotFound
				}

				unitPrice, err := s.CalculateRetailPrice(shopType, it.ItemDefinitionID, def.Price)
				if err != nil {
					return economy.ResourceCost{}, err
				}
				lineTotal, err := safeMultiply(unitPrice, it.Quantity)
				if err != nil {
					return economy.ResourceCost{}, err
				}

				// Check overflow in cumulative sum
				newTotal, err := economy.SafeAdd(totalPrice, lineTotal)
				if err != nil {
					return economy.ResourceCost{}, ErrPriceOverflow
				}
				totalPrice = newTotal

				inst, err := item.NewInstance(it.ItemDefinitionID, it.Quantity)
				if err != nil {
					return economy.ResourceCost{}, err
				}
				instances = append(instances, inst)
				names[it.ItemDefinitionID] = def.Name
			}

			return economy.ResourceCost{Gold: totalPrice}, nil
		},
	}, func(tc *economy.TxContext) error {
		// Lock Depot (Rank 5)
		dep, err := depot.FindOrCreate(tc, s.depots, tc.Character)
		if err != nil {
			return err
		}

		// send_item never checks capacity (system.cgi:818-837).
		for _, inst := range instances {
			dep.Deliver(inst)
		}

		if err := s.depots.Save(tc, dep); err != nil {
			return err
		}

		purchasedDepot = dep
		return nil
	})
	if err != nil {
		if errors.Is(err, economy.ErrInsufficientGold) {
			return BatchPurchaseResult{}, ErrInsufficientFunds
		}
		if errors.Is(err, economy.ErrCharacterNotFound) || errors.Is(err, economy.ErrInvalidCharacterID) {
			return BatchPurchaseResult{}, corecharacter.ErrNotFound
		}
		return BatchPurchaseResult{}, err
	}

	return BatchPurchaseResult{
		Character:  res.Character,
		Depot:      purchasedDepot,
		Purchased:  instances,
		ItemNames:  names,
		TotalPrice: totalPrice,
	}, nil
}

func (s *Service) InspectNPC(ctx context.Context, shopType ShopType, characterID string) (NPCInspectResult, error) {
	if !ValidateShopType(shopType) {
		return NPCInspectResult{}, ErrInvalidShopType
	}
	_, npc := GetShopMeta(shopType)
	hint := ""
	if shopType == ShopTypeItem {
		hint = SecretShopHint
	}
	return NPCInspectResult{
		ShopType:       shopType,
		NPCName:        npc,
		SecretShopHint: hint,
	}, nil
}
