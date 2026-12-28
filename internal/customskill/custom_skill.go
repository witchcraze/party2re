package customskill

import (
	"context"
	"errors"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/gemstore"
)

var (
	ErrCharacterNotFound   = errors.New("character not found")
	ErrInvalidSkillName    = errors.New("custom skill name is invalid")
	ErrInvalidSkillComment = errors.New("custom skill comment is invalid")
	ErrTooManyGemSlots     = errors.New("custom skill gem slots exceed 3")
	ErrGemNotOwned         = errors.New("custom skill gem is not owned")
	ErrGemNotFound         = errors.New("custom skill gem not found")
	ErrMissingDependency   = errors.New("custom skill dependency is missing")
)

type GemDefinition struct {
	ID       string
	Name     string
	SlotCost int
	MPCost   int
}

// ResolvedGem is one equipped custom-skill gem with its catalog name.
type ResolvedGem struct {
	ID   string
	Name string
}

// ChoosableGem is one catalog-resolved gem kind available to SetCustomSkill and its count.
type ChoosableGem struct {
	DefinitionID string
	Name         string
	Quantity     int
	SlotCost     int
	MPCost       int
}

type GemProvider interface {
	FindGemByID(id string) (GemDefinition, bool)
}

type GemBoxProvider interface {
	FindByCharacterIDForUpdate(ctx context.Context, characterID string) (gemstore.GemBox, error)
	Save(ctx context.Context, box gemstore.GemBox) error
}

type TransactionProvider interface {
	RunInTx(ctx context.Context, fn func(context.Context) error) error
}

type CustomSkill struct {
	CharacterID string    `json:"character_id"`
	Name        string    `json:"name"`
	Comment     string    `json:"comment"`
	CMP         int       `json:"cmp"`
	Gems        [3]string `json:"gems"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type CharacterProvider interface {
	FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error)
	FindByID(ctx context.Context, id string) (corecharacter.Character, error)
}

type Repository interface {
	SaveCustomSkill(ctx context.Context, skill CustomSkill) error
	FindCustomSkill(ctx context.Context, characterID string) (*CustomSkill, error)
}

type Service struct {
	repo       Repository
	charRepo   CharacterProvider
	gems       GemProvider
	gemBox     GemBoxProvider
	txProvider TransactionProvider
}

func NewService(repo Repository, charRepo CharacterProvider, txProvider TransactionProvider, gems GemProvider, gemBox GemBoxProvider) (*Service, error) {
	if repo == nil || charRepo == nil || txProvider == nil || gems == nil || gemBox == nil {
		return nil, ErrMissingDependency
	}
	return &Service{repo: repo, charRepo: charRepo, txProvider: txProvider, gems: gems, gemBox: gemBox}, nil
}
