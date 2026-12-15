package adventure

import (
	"context"
	"errors"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/runhost"
)

const StarterAdventure = "stage-00"

var (
	ErrCharacterUnconscious = runhost.ErrCharacterUnconscious
	ErrCharacterExhausted   = runhost.ErrCharacterExhausted
	ErrInvalidQuestName     = errors.New("quest name must be 1 to 50 characters without whitespace or prohibited characters")
)

// Adventure represents a persisted per-run stage clear record.
type Adventure struct {
	ID            string
	CharacterID   string
	StageID       string
	Season        string
	SeasonalSubID int
	IsCleared     bool
	Resolved      bool
}

type Repository interface {
	Save(ctx context.Context, value Adventure) error
	GetStageClearCounts(ctx context.Context, characterID string) ([]StageClearCount, error)
}

type CharacterRepository interface {
	FindByID(ctx context.Context, id string) (corecharacter.Character, error)
}

// Service reads a character's adventure record (home 冒険の記録).
type Service struct {
	adventures Repository
	characters CharacterRepository
	stages     *StageCatalog
}

func NewServiceWithCatalogs(adventures Repository, characters CharacterRepository, stages *StageCatalog) (*Service, error) {
	if adventures == nil || characters == nil {
		return nil, errors.New("adventure dependencies are nil")
	}
	return &Service{adventures: adventures, characters: characters, stages: stages}, nil
}
