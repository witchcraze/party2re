package party

import (
	"cmp"
	"context"
	"errors"

	"github.com/witchcraze/party2re/internal/runhost"
)

// GetActiveParty reads the live lobby and actor's membership without joining,
// refreshing ready timers, or consulting historical adventure logs.
func (s *Service) GetActiveParty(ctx context.Context, characterID string) (Party, Member, error) {
	return s.repo.GetActivePartyByCharacter(ctx, characterID)
}

// WaitingRoom is a waiting lobby as ＠けんがく sees it; nil means no lobby waits
// under the ID. It writes nothing: spectating is the spectator's own location.
func (s *Service) WaitingRoom(ctx context.Context, lobbyID string) (*runhost.WaitingRoom, error) {
	d, err := s.GetParty(ctx, lobbyID)
	if errors.Is(err, ErrNotFound) || err == nil && d.Party.Status != StatusRecruiting {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p := d.Party
	actors := make([]runhost.ObservedActor, 0, len(d.Members))
	for _, m := range d.Members {
		actors = append(actors, runhost.ObservedActor{ID: m.CharacterID, Name: m.CharacterName, TeamID: "allies", HP: m.HP, MaxHP: m.MaxHP, Leader: m.CharacterID == p.LeaderCharacterID})
	}
	return &runhost.WaitingRoom{
		Spectation:      runhost.Spectation{Kind: cmp.Or(p.Kind, "normal"), Name: p.Name, StageID: p.StageID, Mode: p.Mode, Speed: p.Speed, Actors: actors},
		AllowSpectators: p.AllowSpectators, PasswordHash: p.PasswordHash,
	}, nil
}
