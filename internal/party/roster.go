package party

import (
	"context"
	"errors"
	"time"

	"github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/runhost"
)

var ErrMemberBusy = errors.New("party member is busy")

// SetMemberActivityCheck prevents the ordinary Party start from bypassing
// Dungeon/Challenge enrollment after the lobby handoff.
func (s *Service) SetMemberActivityCheck(check func(context.Context, string) error) {
	s.activityCheck = check
}

// checkMemberActivity translates runhost.ErrBusy to ErrMemberBusy without
// wrapping runhost.ErrBusy so HTTP keeps busy-actor rejections distinct from
// handed-off or timed-out lobby rejections.
func (s *Service) checkMemberActivity(ctx context.Context, characterID string) error {
	if s.activityCheck == nil {
		return nil
	}
	err := s.activityCheck(ctx, characterID)
	if errors.Is(err, runhost.ErrBusy) {
		return ErrMemberBusy
	}
	return err
}

// withRosterDetail validates the live lobby roster under the handoff lock;
// the callback receives the stored roster with the leader first.
func (s *Service) withRosterDetail(ctx context.Context, actor, partyID string, start func(context.Context, PartyDetail, []string) error) error {
	if partyID == "" {
		p, _, err := s.GetActiveParty(ctx, actor)
		if err != nil {
			return err
		}
		partyID = p.ID
	}
	return s.repo.WithPartyAdventureLock(ctx, partyID, func(ctx context.Context) error {
		detail, err := s.GetParty(ctx, partyID)
		if err != nil {
			return err
		}
		if detail.Party.ID != partyID {
			return ErrNotFound
		}
		if detail.Party.LeaderCharacterID != actor {
			return ErrNotPartyLeader
		}
		if detail.Party.Status != StatusRecruiting || detail.Party.sleepUntil != 0 {
			return ErrPartyNotRecruiting
		}
		seen := make(map[string]bool, len(detail.Members))
		ids := []string{actor}
		for _, m := range detail.Members {
			if m.CharacterID == "" || m.PartyID != partyID || seen[m.CharacterID] {
				return ErrCharacterNotInParty
			}
			seen[m.CharacterID] = true
			if m.CharacterID != actor {
				ids = append(ids, m.CharacterID)
			}
		}
		if !seen[actor] || len(ids) > MaxPartyMembers {
			return ErrCharacterNotInParty
		}
		return start(ctx, detail, ids)
	})
}

func (s *Service) withLobbyMutation(ctx context.Context, partyID string, fn func(context.Context) error) error {
	return s.repo.WithPartyAdventureLock(ctx, partyID, func(ctx context.Context) error {
		return s.withWaitingLobbyTx(ctx, partyID, fn)
	})
}

func (s *Service) withWaitingLobbyTx(ctx context.Context, partyID string, fn func(context.Context) error) error {
	return s.withWaitingLobby(ctx, partyID, func(ctx context.Context) error { return s.txProvider.RunInTx(ctx, fn) })
}

type LobbyBoundary interface {
	WithWaitingLobby(context.Context, string, func(context.Context) error) error
	CheckWaitingLobby(context.Context, string) error
}

func (s *Service) SetLobbyBoundaries(boundaries map[string]LobbyBoundary) {
	s.lobbyBoundaries = boundaries
}

func (s *Service) withWaitingLobby(ctx context.Context, partyID string, fn func(context.Context) error) error {
	if s.lobbyBoundaries == nil {
		return fn(ctx)
	}
	p, err := s.repo.GetParty(ctx, partyID)
	if errors.Is(err, ErrNotFound) {
		// Cleanup removes the kind along with the lobby. Only consult existing records.
		for _, boundary := range s.lobbyBoundaries {
			if boundary == nil {
				continue
			}
			if err := boundary.CheckWaitingLobby(ctx, partyID); err != nil {
				return err
			}
		}
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	boundary := s.lobbyBoundaries[p.Kind]
	if boundary == nil {
		return ErrLobbyKind
	}
	return boundary.WithWaitingLobby(ctx, partyID, fn)
}

// WithLobbyRoster validates the live roster of a lobby of kind inside the
// durable handoff lock. The callback receives the party and members ordered
// with the leader first.
func (s *Service) WithLobbyRoster(ctx context.Context, kind, actor, partyID string, start func(context.Context, Party, []Member) error) error {
	return s.repo.WithPartyAdventureLock(ctx, partyID, func(ctx context.Context) error {
		return s.withWaitingLobby(ctx, partyID, func(ctx context.Context) error {
			return s.withRosterDetail(ctx, actor, partyID, func(ctx context.Context, detail PartyDetail, ids []string) error {
				if detail.Party.Kind != kind {
					return ErrLobbyKind
				}
				byID := make(map[string]Member, len(detail.Members))
				for _, m := range detail.Members {
					byID[m.CharacterID] = m
				}
				ordered := make([]Member, 0, len(ids))
				for _, id := range ids {
					ordered = append(ordered, byID[id])
				}
				return start(ctx, detail.Party, ordered)
			})
		})
	})
}

// AdmissionFromRoster builds a run admission from a locked lobby roster.
func AdmissionFromRoster(actor string, p Party, members []Member) runhost.Admission {
	ids := make([]string, len(members))
	joinedAt := make(map[string]time.Time, len(members))
	actors := make([]battle.LifetimeActor, len(members))
	for i, m := range members {
		ids[i], joinedAt[m.CharacterID], actors[i] = m.CharacterID, m.JoinedAt.UTC(), m.BattleActor
	}
	return runhost.Admission{
		Generation:      "party:" + p.ID,
		PartyID:         p.ID,
		ActorID:         actor,
		CharacterIDs:    ids,
		JoinedAt:        joinedAt,
		Actors:          actors,
		StageID:         p.StageID,
		Season:          p.Season,
		Mode:            p.Mode,
		Speed:           p.Speed,
		Name:            p.Name,
		MaxMembers:      p.MaxMembers,
		NeedJoin:        p.NeedJoin,
		AllowSpectators: p.AllowSpectators,
		PasswordHash:    p.PasswordHash,
		ChallengeRecord: p.challengeRecord,
	}
}
