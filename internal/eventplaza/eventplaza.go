package eventplaza

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
)

const (
	PresenceWindow = 5 * time.Minute

	Tier1Threshold = 10
	Tier2Threshold = 20
	Tier3Threshold = 30
)

var (
	ErrNilDependency      = errors.New("eventplaza dependency is nil")
	ErrCharacterNotFound  = errors.New("character not found")
	ErrInsufficientGold   = errors.New("insufficient gold to complete purchase")
	ErrItemNotFound       = errors.New("bazaar item not found in catalog")
	ErrItemTierLocked     = errors.New("bazaar item requires higher town population merchant tier")
	ErrItemUnavailable    = errors.New("item is currently unavailable (active helper quest)")
	ErrDepotNotConfigured = errors.New("depot repository not configured")
	ErrMerchantNotPresent = errors.New("traveling merchant is not present in event plaza")
)

// BazaarItem represents an item offered in the Traveling Merchant Bazaar.
type BazaarItem struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Category         string `json:"category"`
	Price            int    `json:"price"`
	TierRequired     int    `json:"tier_required"`
	Description      string `json:"description"`
	ItemDefinitionID string `json:"item_definition_id"`
}

// PlazaStatus represents the public state and unlocked features of the Event Plaza.
type PlazaStatus struct {
	ActiveParticipants     int    `json:"active_participants"`
	MerchantSelectionCount int    `json:"merchant_selection_count"`
	MerchantTier           int    `json:"merchant_tier"`
	MerchantTierName       string `json:"merchant_tier_name"`
	NextTierThreshold      int    `json:"next_tier_threshold"`
}

type PresenceTracker interface {
	Visit(ctx context.Context, displayName string, now time.Time) (PresenceSnapshot, error)
	AppendCrowd(ctx context.Context, crowd []Presence) error
	Observe(ctx context.Context, now time.Time) (PresenceSnapshot, error)
}

type CharacterRepository interface {
	FindByID(ctx context.Context, id string) (corecharacter.Character, error)
	FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error)
	Update(ctx context.Context, value corecharacter.Character) error
}

type InventoryRepository interface {
	FindByCharacterID(ctx context.Context, characterID string) (coreinventory.Inventory, error)
	FindByCharacterIDForUpdate(ctx context.Context, characterID string) (coreinventory.Inventory, error)
	Save(ctx context.Context, value coreinventory.Inventory) error
}

type DepotRepository interface {
	FindByCharacterID(ctx context.Context, characterID string) (depot.Depot, error)
	FindByCharacterIDForUpdate(ctx context.Context, characterID string) (depot.Depot, error)
	Save(ctx context.Context, value depot.Depot) error
}

type HelperProvider interface {
	GetActiveHelperItemIDs(ctx context.Context, now time.Time) ([]string, error)
}

type CollectionRecorder interface {
	RecordItemDiscovered(ctx context.Context, characterID, itemID, itemName, category string) error
}

type ItemDefinitionProvider interface {
	FindByID(id string) (coreitem.Definition, error)
}

type TransactionProvider interface {
	RunInTx(ctx context.Context, fn func(ctx context.Context) error) error
}

type Clock interface {
	Now() time.Time
}

type realClock struct{}

func (realClock) Now() time.Time {
	return time.Now().UTC()
}

type Service struct {
	presenceTracker PresenceTracker
	characterRepo   CharacterRepository
	inventoryRepo   InventoryRepository
	depotRepo       DepotRepository
	helper          HelperProvider
	recorder        CollectionRecorder
	itemDefProvider ItemDefinitionProvider
	txProvider      TransactionProvider
	clock           Clock
	bazaarCatalog   []BazaarItem
	economy         *economy.Service
	rng             interface{ Intn(int) int }
}

type Option func(*Service)

func WithRNG(rng interface{ Intn(int) int }) Option { //lint:ignore production-deadcode tracked in #3413
	return func(s *Service) { s.rng = rng }
}

func WithTransactionProvider(txProvider TransactionProvider) Option {
	return func(s *Service) {
		s.txProvider = txProvider
	}
}

func WithClock(clock Clock) Option { //lint:ignore production-deadcode tracked in #3413
	return func(s *Service) {
		s.clock = clock
	}
}

func WithBazaarCatalog(catalog []BazaarItem) Option { //lint:ignore production-deadcode tracked in #3413
	return func(s *Service) {
		s.bazaarCatalog = catalog
	}
}

func WithHelperProvider(helper HelperProvider) Option { //lint:ignore production-deadcode tracked in #3413
	return func(s *Service) {
		s.helper = helper
	}
}

func WithDepotRepository(depotRepo DepotRepository) Option {
	return func(s *Service) {
		s.depotRepo = depotRepo
	}
}

func WithCollectionRecorder(recorder CollectionRecorder) Option { //lint:ignore production-deadcode tracked in #3413
	return func(s *Service) {
		s.recorder = recorder
	}
}

func WithItemDefinitionProvider(provider ItemDefinitionProvider) Option {
	return func(s *Service) {
		s.itemDefProvider = provider
	}
}

func (s *Service) SetHelperProvider(helper HelperProvider) {
	s.helper = helper
}

func (s *Service) SetCollectionRecorder(recorder CollectionRecorder) {
	s.recorder = recorder
}

func NewService(
	tracker PresenceTracker,
	characterRepo CharacterRepository,
	inventoryRepo InventoryRepository,
	opts ...Option,
) (*Service, error) {
	if tracker == nil || characterRepo == nil || inventoryRepo == nil {
		return nil, ErrNilDependency
	}

	catalog, err := LoadDefaultBazaarCatalog()
	if err != nil {
		return nil, err
	}

	svc := &Service{
		presenceTracker: tracker,
		characterRepo:   characterRepo,
		inventoryRepo:   inventoryRepo,
		clock:           realClock{},
		bazaarCatalog:   catalog,
		rng:             random.Default(),
	}

	for _, opt := range opts {
		opt(svc)
	}

	var ecoOpts []economy.Option
	if svc.txProvider != nil {
		ecoOpts = append(ecoOpts, economy.WithTransactionProvider(svc.txProvider))
	}
	eco, err := economy.NewService(characterRepo, inventoryRepo, ecoOpts...)
	if err != nil {
		return nil, err
	}
	svc.economy = eco

	return svc, nil
}

func (s *Service) observeParticipants(ctx context.Context) (PresenceSnapshot, error) {
	return s.presenceTracker.Observe(ctx, s.clock.Now())
}

// CalculateMerchantTier selects the catalog using the stored count before display cleanup.
func CalculateMerchantTier(participants int) (tier int, tierName string, nextThreshold int) {
	if participants >= Tier3Threshold {
		return 3, "Gold Traveling Merchant (至高の行商人バザー)", 0
	}
	if participants >= Tier2Threshold {
		return 2, "Silver Traveling Merchant (熟練の行商人バザー)", Tier3Threshold
	}
	if participants >= Tier1Threshold {
		return 1, "Bronze Traveling Merchant (旅の行商人バザー)", Tier2Threshold
	}
	return 0, "Traveling Merchant On Journey (行商人巡回中)", Tier1Threshold
}

// visit is the legacy request visit: snapshot, merchant, cleanup, then visitor refresh.
func (s *Service) visit(ctx context.Context, characterID string) (PresenceSnapshot, error) {
	characterID = strings.TrimSpace(characterID)
	if characterID == "" {
		return PresenceSnapshot{}, ErrCharacterNotFound
	}
	char, err := s.characterRepo.FindByID(ctx, characterID)
	if err != nil {
		if errors.Is(err, corecharacter.ErrNotFound) {
			return PresenceSnapshot{}, ErrCharacterNotFound
		}
		return PresenceSnapshot{}, err
	}
	snapshot, err := s.presenceTracker.Visit(ctx, char.Name, s.clock.Now())
	if err != nil {
		return PresenceSnapshot{}, fmt.Errorf("failed to record plaza visit: %w", err)
	}
	return snapshot, nil
}

func (s *Service) RecordPresence(ctx context.Context, characterID string) error {
	_, err := s.visit(ctx, characterID)
	return err
}

func (s *Service) GetPlazaStatus(ctx context.Context) (PlazaStatus, error) {
	participants, err := s.observeParticipants(ctx)
	if err != nil {
		return PlazaStatus{}, fmt.Errorf("failed to count active participants: %w", err)
	}

	tier, tierName, nextThreshold := CalculateMerchantTier(participants.Stored)

	return PlazaStatus{
		ActiveParticipants:     participants.Active,
		MerchantSelectionCount: participants.Stored,
		MerchantTier:           tier,
		MerchantTierName:       tierName,
		NextTierThreshold:      nextThreshold,
	}, nil
}

func (s *Service) ListAvailableBazaarItems(ctx context.Context) ([]BazaarItem, int, error) {
	participants, err := s.observeParticipants(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to count active participants: %w", err)
	}

	tier, _, _ := CalculateMerchantTier(participants.Stored)
	if tier <= 0 {
		return []BazaarItem{}, 0, nil
	}

	var activeHelperIDs []string
	if s.helper != nil {
		ids, err := s.helper.GetActiveHelperItemIDs(ctx, s.clock.Now())
		if err != nil {
			return nil, 0, fmt.Errorf("failed to get active helper item ids: %w", err)
		}
		activeHelperIDs = ids
	}

	var available []BazaarItem
	for _, item := range s.bazaarCatalog {
		if item.TierRequired == tier {
			if slices.Contains(activeHelperIDs, item.ItemDefinitionID) {
				continue
			}
			available = append(available, item)
		}
	}

	return available, tier, nil
}
