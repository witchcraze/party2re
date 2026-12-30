package alchemy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/notification"
)

var (
	ErrInvalidCharacterID    = errors.New("invalid character ID")
	ErrInvalidRecipeID       = errors.New("invalid recipe ID")
	ErrInsufficientMaterials = errors.New("insufficient ingredients in depot")
	ErrRecipeNotLearned      = errors.New("recipe has not been learned")
	ErrSynthesisInProgress   = errors.New("another synthesis is already in progress")
	ErrNoActiveSynthesis     = errors.New("no active synthesis to claim")
	ErrSynthesisNotReady     = errors.New("synthesis is not yet complete")
)

type SynthesisState string

const (
	StateNone      SynthesisState = "none"
	StateOngoing   SynthesisState = "ongoing"
	StateCompleted SynthesisState = "completed"
)

type Synthesis struct {
	CharacterID string         `json:"character_id"`
	RecipeID    string         `json:"recipe_id"`
	State       SynthesisState `json:"state"`
	StartedAt   *time.Time     `json:"started_at,omitempty"`
	TotalCrafts int            `json:"total_crafts"`
	CompAlc     bool           `json:"comp_alc"`
}

type SynthesisResult struct {
	Recipe    RecipeView     `json:"recipe"`
	State     SynthesisState `json:"state"`
	StartedAt time.Time      `json:"started_at"`
	// IngredientNames and ResultItemName (only once crafted) are for the reply.
	IngredientNames []string `json:"-"`
	ResultItemName  string   `json:"-"`
}

type ClaimResult struct {
	Recipe      Recipe            `json:"recipe"`
	CreatedItem coreitem.Instance `json:"created_item"`
	TotalCrafts int               `json:"total_crafts"`
	// IngredientNames and ResultItemName are for the reply.
	IngredientNames []string `json:"-"`
	ResultItemName  string   `json:"-"`
}

type CharacterRepository interface {
	FindByID(ctx context.Context, id string) (corecharacter.Character, error)
	FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error)
}

type DepotRepository interface {
	FindByCharacterID(ctx context.Context, characterID string) (depot.Depot, error)
	FindByCharacterIDForUpdate(ctx context.Context, characterID string) (depot.Depot, error)
	Save(ctx context.Context, d depot.Depot) error
}

type Repository interface {
	GetSynthesisState(ctx context.Context, characterID string) (Synthesis, error)
	GetSynthesisStateForUpdate(ctx context.Context, characterID string) (Synthesis, error)
	SaveSynthesisState(ctx context.Context, s Synthesis) error
	CompleteOngoingSynthesis(ctx context.Context, characterID string) error
	GetDiscoveredRecipes(ctx context.Context, characterID string) ([]DiscoveredRecipe, error)
	SaveDiscoveredRecipe(ctx context.Context, characterID, recipeID string, isCrafted bool) error
	MarkRecipeCrafted(ctx context.Context, characterID, recipeID string) error
	CountCraftedRecipes(ctx context.Context, characterID string) (int, error)
	SetCompAlcTitle(ctx context.Context, characterID string) error
}

type TransactionProvider interface {
	RunInTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// LegendInductor defines permanent Hall of Fame induction contract (legend.cgi).
type LegendInductor interface {
	RecordLegend(ctx context.Context, category, characterID string) error
}

type Option func(*Service)

func WithTransactionProvider(txProvider TransactionProvider) Option {
	return func(s *Service) {
		s.txProvider = txProvider
	}
}

// WithMemoryRecorder records the recipe completion in the character's trajectory.
func WithMemoryRecorder(recorder corecharacter.MemoryRecorder) Option {
	return func(s *Service) {
		s.memories = recorder
	}
}

type Service struct {
	characters CharacterRepository
	depots     DepotRepository
	repo       Repository
	txProvider TransactionProvider
	recipes    *RecipeCatalog
	items      coreitem.DefinitionProvider
	legend     LegendInductor
	news       notification.Publisher
	memories   corecharacter.MemoryRecorder
	nowFunc    func() time.Time
	rngMu      sync.Mutex
	rng        random.Generator
}

// NewService constructs an alchemy Service. The Set hooks are due before the
// first request.
func NewService(
	characters CharacterRepository,
	depots DepotRepository,
	repo Repository,
	recipes *RecipeCatalog,
	items coreitem.DefinitionProvider,
	opts ...Option,
) (*Service, error) {
	if characters == nil || depots == nil || repo == nil || recipes == nil || items == nil {
		return nil, errors.New("dependencies are nil")
	}
	s := &Service{
		characters: characters,
		depots:     depots,
		repo:       repo,
		recipes:    recipes,
		items:      items,
		rng:        random.Default(),
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.txProvider == nil || s.memories == nil {
		return nil, errors.New("transaction provider and memory recorder are required")
	}
	return s, nil
}

// SetNewsPublisher registers the news publisher announced on full recipe
// completion. It is due before the first request and panics if news is nil.
func (s *Service) SetNewsPublisher(news notification.Publisher) {
	if news == nil {
		panic("alchemy: news publisher is nil")
	}
	s.news = news
}

// SetLegendInductor registers the Hall of Fame legend inductor called on full
// recipe completion. It is due before the first request and panics if inductor
// is nil.
func (s *Service) SetLegendInductor(inductor LegendInductor) {
	if inductor == nil {
		panic("alchemy: legend inductor is nil")
	}
	s.legend = inductor
}

func (s *Service) now() time.Time {
	if s.nowFunc != nil {
		return s.nowFunc()
	}
	return time.Now()
}

func (s *Service) Synthesize(ctx context.Context, characterID string, recipeID string) (SynthesisResult, error) {
	characterID = strings.TrimSpace(characterID)
	recipeID = strings.TrimSpace(recipeID)
	if characterID == "" {
		return SynthesisResult{}, ErrInvalidCharacterID
	}
	if recipeID == "" {
		return SynthesisResult{}, ErrInvalidRecipeID
	}

	recipe, err := s.recipes.FindByID(recipeID)
	if err != nil {
		return SynthesisResult{}, err
	}

	var res SynthesisResult
	err = s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		// Rank 2: Lock Character
		char, err := s.characters.FindByIDForUpdate(txCtx, characterID)
		if err != nil {
			return err
		}

		// Rank 5: Lock Depot
		// A missing Depot holds nothing, so the learned check still runs first (alchemy.cgi:114-140).
		dep, err := s.depots.FindByCharacterIDForUpdate(txCtx, characterID)
		if errors.Is(err, depot.ErrNotFound) {
			dep, err = depot.Depot{CharacterID: characterID}, nil
		}
		if err != nil {
			return err
		}

		// Rank 8: Lock Synthesis State
		state, err := s.repo.GetSynthesisStateForUpdate(txCtx, characterID)
		if err != nil {
			return err
		}

		if state.State == StateOngoing || state.State == StateCompleted {
			return ErrSynthesisInProgress
		}

		// Verify recipe is learned
		discovered, err := s.repo.GetDiscoveredRecipes(txCtx, characterID)
		if err != nil {
			return err
		}
		var targetDiscovered *DiscoveredRecipe
		for i := range discovered {
			if discovered[i].RecipeID == recipeID {
				targetDiscovered = &discovered[i]
				break
			}
		}
		if targetDiscovered == nil {
			return ErrRecipeNotLearned
		}

		// Verify materials in Depot
		for _, ing := range recipe.Ingredients {
			if dep.Quantity(ing.DefinitionID) < ing.Quantity {
				return ErrInsufficientMaterials
			}
		}

		// Consume materials from Depot
		for _, ing := range recipe.Ingredients {
			needed := ing.Quantity
			// Range over a snapshot: Consume removes emptied slots from dep.Items in place,
			// which would shift the next entry past the range cursor and skip it.
			for _, inst := range append([]coreitem.Instance(nil), dep.Items...) {
				if inst.DefinitionID == ing.DefinitionID && inst.Quantity > 0 {
					toTake := inst.Quantity
					if toTake > needed {
						toTake = needed
					}
					if _, err := dep.Consume(inst.ID, toTake); err != nil {
						return err
					}
					needed -= toTake
					if needed <= 0 {
						break
					}
				}
			}
			if needed > 0 {
				return ErrInsufficientMaterials
			}
		}

		if err := s.depots.Save(txCtx, dep); err != nil {
			return fmt.Errorf("save depot: %w", err)
		}

		now := s.now()
		state.RecipeID = recipeID
		state.State = StateOngoing
		state.StartedAt = &now

		if err := s.repo.SaveSynthesisState(txCtx, state); err != nil {
			return fmt.Errorf("save synthesis state: %w", err)
		}

		res = SynthesisResult{
			Recipe:          viewRecipe(recipe, targetDiscovered.IsCrafted),
			State:           StateOngoing,
			StartedAt:       now,
			IngredientNames: s.ingredientNames(recipe),
		}
		if targetDiscovered.IsCrafted {
			res.ResultItemName = s.itemName(recipe.ResultItemDefinitionID)
		}
		_ = char
		return nil
	})
	// Only a learned recipe reaches the materials check, so naming it discloses nothing.
	if errors.Is(err, ErrInsufficientMaterials) {
		return SynthesisResult{}, &RefusalError{Err: err, IngredientNames: s.ingredientNames(recipe)}
	}
	if err != nil {
		return SynthesisResult{}, err
	}
	return res, nil
}

// RefusalError carries the ingredient names of a learned recipe refused for
// missing materials, which legacy answers by name (alchemy.cgi:126).
type RefusalError struct {
	Err             error
	IngredientNames []string
}

func (e *RefusalError) Error() string { return e.Err.Error() }
func (e *RefusalError) Unwrap() error { return e.Err }

func (s *Service) GetStatus(ctx context.Context, characterID string) (Synthesis, error) {
	characterID = strings.TrimSpace(characterID)
	if characterID == "" {
		return Synthesis{}, ErrInvalidCharacterID
	}
	return s.repo.GetSynthesisState(ctx, characterID)
}

func (s *Service) CompleteOngoingSynthesis(ctx context.Context, characterID string) error {
	characterID = strings.TrimSpace(characterID)
	if characterID == "" {
		return ErrInvalidCharacterID
	}
	return s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		return s.repo.CompleteOngoingSynthesis(txCtx, characterID)
	})
}

func (s *Service) Claim(ctx context.Context, characterID string) (ClaimResult, error) {
	characterID = strings.TrimSpace(characterID)
	if characterID == "" {
		return ClaimResult{}, ErrInvalidCharacterID
	}

	var res ClaimResult
	err := s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		// Rank 2: Lock Character
		char, err := s.characters.FindByIDForUpdate(txCtx, characterID)
		if err != nil {
			return err
		}

		// Rank 5: Lock Depot
		dep, err := depot.FindOrCreate(txCtx, s.depots, char)
		if err != nil {
			return err
		}

		// Rank 8: Lock Synthesis State
		state, err := s.repo.GetSynthesisStateForUpdate(txCtx, characterID)
		if err != nil {
			return err
		}

		if state.State == StateOngoing {
			return ErrSynthesisNotReady
		}
		if state.State != StateCompleted || state.RecipeID == "" {
			return ErrNoActiveSynthesis
		}

		recipe, err := s.recipes.FindByID(state.RecipeID)
		if err != nil {
			return err
		}

		createdInstance, err := coreitem.NewInstance(recipe.ResultItemDefinitionID, recipe.ResultQuantity)
		if err != nil {
			return fmt.Errorf("create item instance: %w", err)
		}

		dep.Deliver(createdInstance)

		if err := s.depots.Save(txCtx, dep); err != nil {
			return fmt.Errorf("save depot: %w", err)
		}

		if err := s.repo.MarkRecipeCrafted(txCtx, characterID, recipe.ID); err != nil {
			return fmt.Errorf("mark recipe crafted: %w", err)
		}

		state.TotalCrafts++

		state.State = StateNone
		state.RecipeID = ""
		state.StartedAt = nil

		if err := s.repo.SaveSynthesisState(txCtx, state); err != nil {
			return fmt.Errorf("save synthesis state: %w", err)
		}

		res = ClaimResult{
			Recipe:          recipe,
			CreatedItem:     createdInstance,
			TotalCrafts:     state.TotalCrafts,
			IngredientNames: s.ingredientNames(recipe),
			ResultItemName:  s.itemName(recipe.ResultItemDefinitionID),
		}

		return nil
	})
	if err != nil {
		return ClaimResult{}, err
	}
	return res, nil
}

// itemName falls back to the definition ID for an item missing from the catalog.
func (s *Service) itemName(definitionID string) string {
	if def, err := s.items.FindByID(definitionID); err == nil && def.Name != "" {
		return def.Name
	}
	return definitionID
}

// ingredientNames lists each unit, so 薬草×2 reads as 薬草 and 薬草 (_alchemy_recipe.cgi base×material).
func (s *Service) ingredientNames(recipe Recipe) []string {
	var names []string
	for _, ing := range recipe.Ingredients {
		for range ing.Quantity {
			names = append(names, s.itemName(ing.DefinitionID))
		}
	}
	return names
}
