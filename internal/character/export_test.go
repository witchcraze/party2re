package character

import (
	"context"
	"errors"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
)

// WithStubs answers the dependencies a test does not exercise: nobody is banned,
// listed or a guild member, and records are dropped. A referral delivery fails.
func WithStubs(s *Service) {
	catalog, err := corejob.InitialCatalog()
	if err != nil {
		panic(err)
	}
	s.guildChecker, s.fleaChecker, s.exileChecker, s.cleanup = stubs{}, stubs{}, stubs{}, stubs{}
	s.memories, s.imageUnlocks, s.costume, s.players, s.jobProvider = stubs{}, stubs{}, stubs{}, StubPlayers{}, catalog
	s.news = func(context.Context, string, string) error { return nil }
	s.referralDelivery = func(context.Context, string, corecharacter.Character) error {
		return errors.New("unexpected referral delivery on character stubs")
	}
}

type stubs struct{}

func (stubs) IsInGuild(context.Context, string) (bool, error)         { return false, nil }
func (stubs) HasActiveListings(context.Context, string) (bool, error) { return false, nil }
func (stubs) IsInvolved(context.Context, string) (bool, error)        { return false, nil }
func (stubs) CleanupCharacters(context.Context, ...string) error      { return nil }
func (stubs) AppendMemory(context.Context, string, corecharacter.MemoryKind, string) error {
	return nil
}
func (stubs) ListMemories(context.Context, string, int) ([]Memory, error) { return nil, nil }
func (stubs) ImageUnlocks(context.Context, string) (ImageUnlocks, error) {
	return ImageUnlocks{}, nil
}
func (stubs) ResetCostume(context.Context, string) error { return nil }

// StubPlayers finds an active player for every ID.
type StubPlayers struct{}

func (StubPlayers) FindByID(_ context.Context, id string) (coreplayer.Player, error) {
	return coreplayer.Player{ID: id}, nil
}
