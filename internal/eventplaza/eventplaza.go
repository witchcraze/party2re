package eventplaza

import (
	"context"
	"errors"
	"fmt"
	"slices"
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
	ErrItemUnavailable    = errors.New("the traveling merchant does not sell this item now")
	ErrDepotNotConfigured = errors.New("depot repository not configured")
	ErrMerchantNotPresent = errors.New("traveling merchant is not present in event plaza")
)

// BazaarItem is one good of the traveling merchant, sold only at its tier.
type BazaarItem struct {
	ItemID string `json:"item_id"`
	Name   string `json:"name"`
	Price  int    `json:"price"`
	Tier   int    `json:"tier"`
}

// Plaza is what the next command will meet. Tier 0 means no merchant.
type Plaza struct {
	Tier  int
	Goods []BazaarItem
	Crowd []string
}

// PresenceTracker stores the crowd and merchant rows. The visitors argument adds
// the rows kept outside it to the count that selects the merchant.
type PresenceTracker interface {
	Visit(ctx context.Context, visitors int, now time.Time) (stored int, err error)
	AppendCrowd(ctx context.Context, crowd []Presence) error
	Rows(ctx context.Context) ([]Presence, error)
}

// VisitorCount counts the plaza's visitor rows, expired but uncleaned ones included.
type VisitorCount func(ctx context.Context) (int, error)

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
	visitors        VisitorCount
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
	visitors VisitorCount,
	characterRepo CharacterRepository,
	inventoryRepo InventoryRepository,
	opts ...Option,
) (*Service, error) {
	if tracker == nil || visitors == nil || characterRepo == nil || inventoryRepo == nil {
		return nil, ErrNilDependency
	}

	catalog, err := LoadDefaultBazaarCatalog()
	if err != nil {
		return nil, err
	}

	svc := &Service{
		presenceTracker: tracker,
		visitors:        visitors,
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

// merchantTier selects the catalog from the row count before cleanup (event.cgi:26-45).
func merchantTier(rows int) int {
	switch {
	case rows >= Tier3Threshold:
		return 3
	case rows >= Tier2Threshold:
		return 2
	case rows >= Tier1Threshold:
		return 1
	default:
		return 0
	}
}

// Visit is the plaza's part of a legacy request, run before the visitor's own
// refresh: it selects the merchant from the stored rows, adds the merchant's row
// and cleans up. The command that follows must use the returned tier.
func (s *Service) Visit(ctx context.Context) (tier int, err error) {
	visitors, err := s.visitors(ctx)
	if err != nil {
		return 0, fmt.Errorf("count plaza visitors: %w", err)
	}
	stored, err := s.presenceTracker.Visit(ctx, visitors, s.clock.Now())
	if err != nil {
		return 0, fmt.Errorf("record plaza visit: %w", err)
	}
	return merchantTier(stored), nil
}

// Observe reads the plaza without cleaning it up.
func (s *Service) Observe(ctx context.Context) (Plaza, error) {
	visitors, err := s.visitors(ctx)
	if err != nil {
		return Plaza{}, fmt.Errorf("count plaza visitors: %w", err)
	}
	rows, err := s.presenceTracker.Rows(ctx)
	if err != nil {
		return Plaza{}, fmt.Errorf("read plaza crowd: %w", err)
	}
	plaza := Plaza{Tier: merchantTier(len(rows) + visitors)}
	for _, row := range activeRows(rows, s.clock.Now()) {
		if row.Name != merchantRow {
			plaza.Crowd = append(plaza.Crowd, row.Name)
		}
	}
	plaza.Goods, err = s.goods(ctx, plaza.Tier)
	return plaza, err
}

// goods lists the tier's catalog without the items requested by helper quests.
func (s *Service) goods(ctx context.Context, tier int) ([]BazaarItem, error) {
	if tier == 0 {
		return nil, nil
	}
	var requested []string
	if s.helper != nil {
		var err error
		if requested, err = s.helper.GetActiveHelperItemIDs(ctx, s.clock.Now()); err != nil {
			return nil, fmt.Errorf("get active helper items: %w", err)
		}
	}
	var goods []BazaarItem
	for _, item := range s.bazaarCatalog {
		if item.Tier == tier && !slices.Contains(requested, item.ItemID) {
			goods = append(goods, item)
		}
	}
	return goods, nil
}
