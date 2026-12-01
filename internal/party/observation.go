package party

import (
	"context"

	"github.com/witchcraze/party2re/internal/runhost"
)

// GetActiveParty reads the live lobby and actor's membership without joining,
// refreshing ready timers, or consulting historical adventure logs.
func (s *Service) GetActiveParty(ctx context.Context, characterID string) (Party, Member, error) {
	return s.repo.GetActivePartyByCharacter(ctx, characterID)
}

// AdmitSpectator checks a waiting lobby's visitor flag and password, as
// ＠けんがく does without checking the head count (quest.cgi:1109–1156). It
// writes nothing: spectating is the spectator's own location.
func (s *Service) AdmitSpectator(ctx context.Context, lobbyID, password string) error {
	d, err := s.waitingLobby(ctx, lobbyID)
	if err != nil {
		return err
	}
	if !d.Party.AllowSpectators {
		return runhost.ErrSpectatorsNotAllowed
	}
	if !runhost.PasswordMatches(d.Party.PasswordHash, password) {
		return ErrInvalidPassword
	}
	return nil
}

// SpectateLobby reads a waiting lobby's public row for a spectator; nil means
// it does not allow spectators, and ErrNotFound that no lobby waits under the ID.
func (s *Service) SpectateLobby(ctx context.Context, lobbyID string) (*PartySummary, error) {
	d, err := s.waitingLobby(ctx, lobbyID)
	if err != nil || !d.Party.AllowSpectators {
		return nil, err
	}
	summary := newSummary(d.Party, d.Members)
	summary.StageName = s.stageName(summary.Kind, summary.StageID)
	return &summary, nil
}

func (s *Service) waitingLobby(ctx context.Context, lobbyID string) (PartyDetail, error) {
	d, err := s.GetParty(ctx, lobbyID)
	if err == nil && d.Party.Status != StatusRecruiting {
		return PartyDetail{}, ErrNotFound
	}
	return d, err
}
