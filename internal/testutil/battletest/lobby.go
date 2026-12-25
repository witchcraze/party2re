// Package battletest supplies the battle adapter ports of a waiting lobby.
package battletest

import (
	"context"
	"slices"
	"sync"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

// RowBuilder builds a battle row that holds only the character's stored HP and MP.
type RowBuilder struct{}

func (RowBuilder) BuildLifetimeActorFromCharacter(_ context.Context, c corecharacter.Character, _ string) (corebattle.LifetimeActor, error) {
	return corebattle.LifetimeActor{Participant: corebattle.Participant{ID: c.ID, HP: c.Stats.HP, MaxHP: c.Stats.MaxHP, MP: c.Stats.MP, MaxMP: c.Stats.MaxMP}}, nil
}

// CharacterRows builds a battle row that holds only a stored character's HP and MP.
type CharacterRows struct {
	Characters interface {
		FindByID(ctx context.Context, id string) (corecharacter.Character, error)
	}
}

func (r CharacterRows) BuildLifetimeActor(ctx context.Context, id, _ string) (corebattle.LifetimeActor, error) {
	c, err := r.Characters.FindByID(ctx, id)
	if err != nil {
		return corebattle.LifetimeActor{}, err
	}
	return corebattle.LifetimeActor{Participant: corebattle.Participant{ID: c.ID, HP: c.Stats.HP, MaxHP: c.Stats.MaxHP, MP: c.Stats.MP, MaxMP: c.Stats.MaxMP}}, nil
}

// Settler records settlement requests and changes no character.
type Settler struct {
	mu       sync.Mutex
	requests []battle.ApplyPostBattleRequest
}

func (s *Settler) ApplyPostBattleResult(_ context.Context, req battle.ApplyPostBattleRequest) (battle.ApplyPostBattleResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, req)
	return battle.ApplyPostBattleResponse{}, nil
}

// Requests returns the settlements recorded so far, oldest first.
func (s *Settler) Requests() []battle.ApplyPostBattleRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}
