package secretshop

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
)

const (
	MinAccessJobLevel = 7
	NPCName           = "@ヒミツジ"
	LocationName      = "秘密の店"
)

var (
	ErrNilDependency                = errors.New("secret shop dependency is nil")
	ErrCharacterNotFound            = errors.New("character not found")
	ErrAccessDenied                 = errors.New("secret shop access denied: character does not meet discovery requirements")
	ErrItemNotFound                 = errors.New("item not found in secret shop catalog")
	ErrItemUnavailableInHelperQuest = errors.New("item is temporarily unavailable due to active helper request")
	ErrInsufficientFunds            = errors.New("insufficient funds to purchase secret shop item")
	ErrPriceOverflow                = economy.ErrGoldOverflow
)

type CharacterRepository interface {
	FindByID(ctx context.Context, id string) (corecharacter.Character, error)
	FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error)
	Update(ctx context.Context, value corecharacter.Character) error
}

type DepotRepository interface {
	FindByCharacterIDForUpdate(ctx context.Context, characterID string) (depot.Depot, error)
	Save(ctx context.Context, value depot.Depot) error
}

type HelperQuestFilter interface {
	GetActiveHelperItemIDs(ctx context.Context) ([]string, error)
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

func WithHelperFilter(filter HelperQuestFilter) Option {
	return func(s *Service) {
		s.helperFilter = filter
	}
}

func WithDepotRepository(repo DepotRepository) Option {
	return func(s *Service) {
		s.depotRepo = repo
	}
}

type Service struct {
	characterRepo      CharacterRepository
	catalog            *Catalog
	helperFilter       HelperQuestFilter
	txProvider         economy.TransactionProvider
	economy            *economy.Service
	depotRepo          DepotRepository
	collectionRecorder CollectionRecorder
}

func (s *Service) SetCollectionRecorder(recorder CollectionRecorder) {
	s.collectionRecorder = recorder
}

func NewService(
	characterRepo CharacterRepository,
	inventoryRepo economy.InventoryRepository,
	catalog *Catalog,
	opts ...Option,
) (*Service, error) {
	if characterRepo == nil {
		return nil, fmt.Errorf("%w: character repository", ErrNilDependency)
	}
	if inventoryRepo == nil {
		return nil, fmt.Errorf("%w: inventory repository", ErrNilDependency)
	}
	if catalog == nil {
		return nil, fmt.Errorf("%w: catalog", ErrNilDependency)
	}

	s := &Service{
		characterRepo: characterRepo,
		catalog:       catalog,
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.helperFilter == nil {
		return nil, fmt.Errorf("%w: helper filter", ErrNilDependency)
	}
	if s.depotRepo == nil {
		return nil, fmt.Errorf("%w: depot repository", ErrNilDependency)
	}
	eco, err := economy.NewService(characterRepo, inventoryRepo, economy.WithTransactionProvider(s.txProvider))
	if err != nil {
		return nil, err
	}
	s.economy = eco
	return s, nil
}

// ShopStatus contains current secret shop status for a character.
type ShopStatus struct {
	CharacterID  string `json:"character_id"`
	LocationName string `json:"location_name"`
	NPCName      string `json:"npc_name"`
	IsEligible   bool   `json:"is_eligible"`
	Items        []Item `json:"items"`
}

// CheckEligibility returns true if the character meets secret shop discovery qualifications.
// The original CGI (item.cgi:himitsunomise) is accessible only when job_lv >= 7.
func CheckEligibility(c corecharacter.Character) bool {
	return c.JobLevel >= MinAccessJobLevel
}

// GetShopStatus checks access and returns available secret shop items.
func (s *Service) GetShopStatus(ctx context.Context, characterID string) (*ShopStatus, error) {
	if strings.TrimSpace(characterID) == "" {
		return nil, ErrCharacterNotFound
	}
	char, err := s.characterRepo.FindByID(ctx, characterID)
	if err != nil {
		if errors.Is(err, corecharacter.ErrNotFound) {
			return nil, ErrCharacterNotFound
		}
		return nil, err
	}

	if !CheckEligibility(char) {
		return nil, ErrAccessDenied
	}

	items, err := s.getAvailableItems(ctx)
	if err != nil {
		return nil, err
	}

	return &ShopStatus{
		CharacterID:  char.ID,
		LocationName: LocationName,
		NPCName:      NPCName,
		IsEligible:   true,
		Items:        items,
	}, nil
}

// HasItem reports whether itemID is currently offered to characterID.
// Ineligibility returns (false, nil); unexpected read errors propagate.
func (s *Service) HasItem(ctx context.Context, characterID, itemID string) (bool, error) {
	status, err := s.GetShopStatus(ctx, characterID)
	if errors.Is(err, ErrAccessDenied) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(status.Items, func(p Item) bool { return p.ID == itemID }), nil
}

func (s *Service) getAvailableItems(ctx context.Context) ([]Item, error) {
	activeHelperItemIDs, err := s.helperFilter.GetActiveHelperItemIDs(ctx)
	if err != nil {
		return nil, err
	}

	items := s.catalog.Items()
	if len(activeHelperItemIDs) == 0 {
		return items, nil
	}

	var filtered []Item
	for _, item := range items {
		if !slices.Contains(activeHelperItemIDs, item.ItemDefinitionID) {
			filtered = append(filtered, item)
		}
	}
	return filtered, nil
}
