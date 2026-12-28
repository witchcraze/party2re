package gemstore

import (
	"context"
	"errors"
	"sort"
	"strings"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/placelog"
)

type Option func(*Service)

// WithItemDefinitionProvider configures the item definition catalog.
func WithItemDefinitionProvider(provider ItemDefinitionProvider) Option {
	return func(s *Service) {
		s.items = provider
	}
}

// WithCharacterNames supplies the lookup of characters addressed by gem sends.
func WithCharacterNames(names placelog.CharacterNameLookup) Option {
	return func(s *Service) {
		s.names = names
	}
}

// WithTransactionProvider configures the transaction provider.
func WithTransactionProvider(provider TransactionProvider) Option {
	return func(s *Service) {
		s.txProvider = provider
	}
}

// WithTransactionRunner configures the economy transaction runner for single-character wallet mutations.
func WithTransactionRunner(runner economy.TransactionRunner) Option {
	return func(s *Service) {
		s.txRunner = runner
	}
}

// WithGemBoxRepository configures the dedicated gem box repository.
func WithGemBoxRepository(repo GemBoxRepository) Option {
	return func(s *Service) {
		s.gemBoxes = repo
	}
}

// WithDepotRepository configures the depot repository for crafting materials.
func WithDepotRepository(repo DepotRepository) Option {
	return func(s *Service) {
		s.depots = repo
	}
}

// Service implements all gem store operations and domain invariants.
type Service struct {
	mutationCheck func(context.Context, string) error
	catalog       *Catalog
	characters    CharacterRepository
	names         placelog.CharacterNameLookup
	depots        DepotRepository
	gemBoxes      GemBoxRepository
	items         ItemDefinitionProvider
	txProvider    TransactionProvider
	txRunner      economy.TransactionRunner
	randomSource  random.Source
	notifier      DeliveryNotifier
}

// NewService creates a new GemStore service instance.
func NewService(
	catalog *Catalog,
	characters CharacterRepository,
	opts ...Option,
) (*Service, error) {

	s := &Service{
		catalog:      catalog,
		characters:   characters,
		randomSource: random.Crypto(),
	}

	for _, opt := range opts {
		opt(s)
	}
	if s.catalog == nil || s.characters == nil || s.txProvider == nil || s.txRunner == nil || s.gemBoxes == nil ||
		s.depots == nil || s.items == nil || s.names == nil {
		return nil, ErrNilDependency
	}

	return s, nil
}

// GetGemBox retrieves the character's gem box with capacity dynamically derived from job_lv.
func (s *Service) GetGemBox(ctx context.Context, characterID string) (GemBox, error) {
	characterID = strings.TrimSpace(characterID)
	if characterID == "" {
		return GemBox{}, ErrInvalidCharacterID
	}

	char, err := s.characters.FindByID(ctx, characterID)
	if err != nil {
		return GemBox{}, err
	}

	expectedCap := CalculateGemBoxCapacity(char.JobLevel)
	box, err := s.gemBoxes.FindByCharacterID(ctx, characterID)
	if errors.Is(err, ErrGemBoxNotFound) {
		return GemBox{
			CharacterID: characterID,
			Capacity:    expectedCap,
			Items:       []coreitem.Instance{},
		}, nil
	}
	if err != nil {
		return GemBox{}, err
	}
	box.Capacity = expectedCap
	return box, nil
}

func (s *Service) getOrCreateGemBoxForUpdate(ctx context.Context, char corecharacter.Character) (GemBox, error) {
	expectedCap := CalculateGemBoxCapacity(char.JobLevel)
	box, err := s.gemBoxes.FindByCharacterIDForUpdate(ctx, char.ID)
	if errors.Is(err, ErrGemBoxNotFound) {
		return GemBox{
			CharacterID: char.ID,
			Capacity:    expectedCap,
			Items:       []coreitem.Instance{},
		}, nil
	}
	if err != nil {
		return GemBox{}, err
	}
	box.Capacity = expectedCap
	return box, nil
}

// SortGemBox sorts the gems in the character's gem box by catalog index, which
// is the legacy gem number every stored kind-4 row sorts by (gem_store.cgi seiton).
func (s *Service) SortGemBox(ctx context.Context, characterID string) (GemBox, error) {
	characterID = strings.TrimSpace(characterID)
	if characterID == "" {
		return GemBox{}, ErrInvalidCharacterID
	}

	var sortedBox GemBox
	run := func(txCtx context.Context) error {
		char, err := s.characters.FindByIDForUpdate(txCtx, characterID)
		if err != nil {
			return err
		}
		if err := s.checkMutation(txCtx, characterID); err != nil {
			return err
		}

		box, err := s.getOrCreateGemBoxForUpdate(txCtx, char)
		if err != nil {
			return err
		}

		sort.SliceStable(box.Items, func(i, j int) bool {
			rankI := s.catalog.GemRank(box.Items[i].DefinitionID)
			rankJ := s.catalog.GemRank(box.Items[j].DefinitionID)
			if rankI != rankJ {
				return rankI < rankJ
			}
			return box.Items[i].DefinitionID < box.Items[j].DefinitionID
		})

		if err := s.gemBoxes.Save(txCtx, box); err != nil {
			return err
		}
		sortedBox = box
		return nil
	}

	if err := s.txProvider.RunInTx(ctx, run); err != nil {
		return GemBox{}, err
	}

	return sortedBox, nil
}

// GetCatalog returns the gem catalog available for purchase at the specified job level (transfer count).
func (s *Service) GetCatalog(jobLevel int) []Gem {
	return s.catalog.GetGemsForJobLevel(jobLevel)
}

// GetRecipes returns all known gem synthesis recipes.
func (s *Service) GetRecipes() []Recipe {
	return s.catalog.AllRecipes()
}
