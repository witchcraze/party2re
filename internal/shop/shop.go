package shop

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
)

const (
	MaxTransactionQuantity = 49
)

var (
	ErrNilDependency     = errors.New("shop dependency is nil")
	ErrInsufficientFunds = errors.New("insufficient funds to purchase item")
	ErrItemNotFound      = errors.New("item not found in catalog")
	ErrUnownedItem       = errors.New("item is not owned in inventory")
	ErrInvalidQuantity   = errors.New("invalid transaction quantity")
	ErrNotInShopHand     = errors.New("item is not in the hand this shop buys from")
	ErrAmbiguousToolHand = errors.New("tool hand is ambiguous")
	ErrPriceOverflow     = economy.ErrGoldOverflow
)

type CharacterRepository interface {
	FindByID(ctx context.Context, id string) (corecharacter.Character, error)
	FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error)
	Update(ctx context.Context, value corecharacter.Character) error
}

type InventoryRepository interface {
	economy.InventoryRepository
	FindByCharacterID(ctx context.Context, characterID string) (coreinventory.Inventory, error)
}

type DepotRepository interface {
	FindByCharacterID(ctx context.Context, characterID string) (depot.Depot, error)
	FindByCharacterIDForUpdate(ctx context.Context, characterID string) (depot.Depot, error)
	Save(ctx context.Context, value depot.Depot) error
}

type EquipmentRepository interface {
	FindByCharacterIDForUpdate(ctx context.Context, characterID string) (coreequipment.Equipment, error)
	Save(ctx context.Context, value coreequipment.Equipment) error
}

type HelperProvider interface {
	GetActiveHelperItemIDs(ctx context.Context, now time.Time) ([]string, error)
}

type CollectionRecorder interface {
	RecordHeldItems(ctx context.Context, characterID string, inv coreinventory.Inventory, fallbackNames ...map[string]string) ([]string, error)
}

type Option func(*Service)

func WithTransactionProvider(txProvider economy.TransactionProvider) Option {
	return func(s *Service) {
		s.txProvider = txProvider
	}
}

func WithDepotRepository(depotRepo DepotRepository) Option {
	return func(s *Service) {
		s.depots = depotRepo
	}
}

func WithEquipmentRepository(equipRepo EquipmentRepository) Option {
	return func(s *Service) {
		s.equipment = equipRepo
	}
}

type SaleResult struct {
	Character    corecharacter.Character
	Inventory    coreinventory.Inventory
	SoldInstance item.Instance
	ItemName     string
	TotalPayout  int
}

type Service struct {
	characters  CharacterRepository
	inventories InventoryRepository
	depots      DepotRepository
	equipment   EquipmentRepository
	helper      HelperProvider
	recorder    CollectionRecorder
	txProvider  economy.TransactionProvider
	catalog     item.DefinitionProvider
	economy     *economy.Service
}

func NewService(characters CharacterRepository, inventories InventoryRepository, catalog item.DefinitionProvider, opts ...Option) (*Service, error) {
	if characters == nil || inventories == nil || catalog == nil {
		return nil, ErrNilDependency
	}
	s := &Service{
		characters:  characters,
		inventories: inventories,
		catalog:     catalog,
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.depots == nil || s.equipment == nil {
		return nil, ErrNilDependency
	}
	eco, err := economy.NewService(characters, inventories, economy.WithTransactionProvider(s.txProvider))
	if err != nil {
		return nil, err
	}
	s.economy = eco
	return s, nil
}

func (s *Service) SetHelperProvider(helper HelperProvider) {
	s.helper = helper
}

func (s *Service) SetCollectionRecorder(recorder CollectionRecorder) {
	s.recorder = recorder
}

func (s *Service) CalculateRetailPrice(shopType ShopType, itemID string, basePrice int) (int, error) {
	if basePrice <= 0 {
		return 0, nil
	}
	multiplier := 2
	if shopType == ShopTypeAccessory {
		if itemID == "item-150" || itemID == "item-151" {
			multiplier = 1000
		} else {
			multiplier = 10
		}
	}
	return safeMultiply(basePrice, multiplier)
}

func (s *Service) CalculateSellPrice(basePrice int) int {
	if basePrice <= 0 {
		return 0
	}
	return basePrice / 2
}

func safeMultiply(a, b int) (int, error) {
	return economy.SafeMultiply(a, b)
}

// GetCatalog returns the shop title, NPC name, and the available items with shop-specific retail pricing,
// filtering out items requested in active helper quests.
func (s *Service) GetCatalog(ctx context.Context, shopType ShopType, characterID string) (ShopCatalog, error) {
	if !ValidateShopType(shopType) {
		return ShopCatalog{}, ErrInvalidShopType
	}

	jobLv := 0
	if characterID != "" {
		char, err := s.characters.FindByID(ctx, characterID)
		if err != nil {
			return ShopCatalog{}, err
		}
		jobLv = char.JobLevel
	}

	salesIDs, err := GetSalesItemIDs(shopType, jobLv)
	if err != nil {
		return ShopCatalog{}, err
	}

	active, err := s.activeHelperItems(ctx)
	if err != nil {
		return ShopCatalog{}, err
	}

	items := make([]CatalogItem, 0, len(salesIDs))
	for _, id := range salesIDs {
		single := !helperExcludes(active, shopType, id, false)
		batch := SupportsBatchPurchase(shopType) && !helperExcludes(active, shopType, id, true)
		if !single && !batch {
			continue
		}
		def, err := s.catalog.FindByID(id)
		if err != nil {
			return ShopCatalog{}, fmt.Errorf("read catalog item %s: %w", id, err)
		}
		retailPrice, err := s.CalculateRetailPrice(shopType, def.ID, def.Price)
		if err != nil {
			return ShopCatalog{}, fmt.Errorf("price catalog item %s: %w", id, err)
		}
		items = append(items, CatalogItem{
			ID:          def.ID,
			Name:        def.Name,
			BasePrice:   def.Price,
			RetailPrice: retailPrice,
			Slot:        def.Slot,
			Purchasable: single, BatchPurchasable: batch,
		})
		switch shopType {
		case ShopTypeWeapon:
			items[len(items)-1].Power, items[len(items)-1].Weight = item.NominalWeaponStats(def.ID)
		case ShopTypeArmor:
			items[len(items)-1].Power, items[len(items)-1].Weight = item.NominalArmorStats(def.ID)
		}
	}

	title, _ := GetShopMeta(shopType)
	return ShopCatalog{
		ShopType: shopType,
		Title:    title,
		Items:    items,
	}, nil
}

// HasItem reports whether itemID is currently offered to characterID in shopType.
func (s *Service) HasItem(ctx context.Context, shopType ShopType, characterID, itemID string) (bool, error) {
	catalog, err := s.GetCatalog(ctx, shopType, characterID)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(catalog.Items, func(item CatalogItem) bool { return item.ID == itemID }), nil
}

// SaleOffer is the held item a shop buys back and its unit payout.
type SaleOffer struct {
	ItemInstanceID   string `json:"item_instance_id"`
	ItemDefinitionID string `json:"item_definition_id"`
	Name             string `json:"name"`
	Payout           int    `json:"payout"`
}

// handKind is the legacy hand a shop buys from: weapon 1, armor 2, otherwise the tool hand 3.
func handKind(shopType ShopType) int {
	switch shopType {
	case ShopTypeWeapon:
		return 1
	case ShopTypeArmor:
		return 2
	default:
		return 3
	}
}

// GetSaleOffer returns the item in the shop's hand, or nil when that hand is empty.
func (s *Service) GetSaleOffer(ctx context.Context, shopType ShopType, characterID string) (*SaleOffer, error) {
	if !ValidateShopType(shopType) {
		return nil, ErrInvalidShopType
	}
	inv, err := s.inventories.FindByCharacterID(ctx, characterID)
	if err != nil {
		return nil, err
	}
	var held item.Instance
	if kind := handKind(shopType); kind == 3 {
		var ok bool
		held, ok = inv.HeldTool()
		if !ok {
			return nil, ErrAmbiguousToolHand
		}
	} else {
		for _, inst := range inv.Items {
			if item.LegacyHandKindByID(inst.DefinitionID) == kind {
				held = inst
				break
			}
		}
	}
	if held.ID == "" {
		return nil, nil
	}
	def, err := s.catalog.FindByID(held.DefinitionID)
	if err != nil {
		return nil, fmt.Errorf("read held item %s: %w", held.DefinitionID, err)
	}
	return &SaleOffer{ItemInstanceID: held.ID, ItemDefinitionID: def.ID, Name: def.Name, Payout: s.CalculateSellPrice(def.Price)}, nil
}

// Sell buys back an item from the shop's hand only (legacy uru).
// One unit sells per call; legacy hand fields hold a single item.
func (s *Service) Sell(ctx context.Context, characterID string, shopType ShopType, itemInstanceID string) (SaleResult, error) {
	if !ValidateShopType(shopType) {
		return SaleResult{}, ErrInvalidShopType
	}
	if characterID == "" {
		return SaleResult{}, corecharacter.ErrNotFound
	}

	var (
		soldInstance item.Instance
		itemName     string
		totalPayout  int
	)
	res, err := s.economy.ExecuteTransaction(ctx, economy.TransactionRequest{
		CharacterID:   characterID,
		LockInventory: true,
	}, func(tc *economy.TxContext) error {
		instance, found := tc.Inventory.Find(itemInstanceID)
		if !found {
			return ErrUnownedItem
		}
		if item.LegacyHandKindByID(instance.DefinitionID) != handKind(shopType) {
			return ErrNotInShopHand
		}
		if handKind(shopType) == 3 {
			held, ok := tc.Inventory.HeldTool()
			if !ok {
				return ErrAmbiguousToolHand
			}
			if held.ID != itemInstanceID {
				return ErrNotInShopHand
			}
		}
		definition, err := s.catalog.FindByID(instance.DefinitionID)
		if err != nil {
			return ErrItemNotFound
		}
		if instance.Quantity < 1 {
			return ErrInvalidQuantity
		}

		totalPayout = s.CalculateSellPrice(definition.Price)

		eq, err := s.equipment.FindByCharacterIDForUpdate(tc, tc.Character.ID)
		if err != nil {
			return err
		}
		unlinked, err := eq.Detach(&tc.Character, itemInstanceID)
		if err != nil {
			return err
		}
		if unlinked {
			if err := s.equipment.Save(tc, eq); err != nil {
				return err
			}
		}

		if err := tc.Inventory.Consume(itemInstanceID, 1); err != nil {
			return err
		}
		tc.AddGrant(economy.ResourceGrant{Gold: totalPayout})

		soldInstance = instance
		soldInstance.Quantity = 1
		itemName = definition.Name
		return nil
	})
	if err != nil {
		if errors.Is(err, economy.ErrGoldOverflow) {
			return SaleResult{}, ErrPriceOverflow
		}
		if errors.Is(err, economy.ErrCharacterNotFound) || errors.Is(err, economy.ErrInvalidCharacterID) {
			return SaleResult{}, corecharacter.ErrNotFound
		}
		return SaleResult{}, err
	}

	return SaleResult{
		Character:    res.Character,
		Inventory:    res.Inventory,
		SoldInstance: soldInstance,
		ItemName:     itemName,
		TotalPayout:  totalPayout,
	}, nil
}
