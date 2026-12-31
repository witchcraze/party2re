package pvp

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/stagedata"
)

// Actors shows the waiting members as the actors their match's run will show.
func (d RoomDetail) Actors() []runhost.ObservedActor {
	actors := make([]runhost.ObservedActor, 0, len(d.Members))
	for _, m := range d.Members {
		a := runhost.ObserveActor(m.BattleActor)
		a.ID, a.Name, a.TeamID, a.Leader = m.CharacterID, m.CharacterName, m.TeamColor, m.CharacterID == d.Room.LeaderCharacterID
		actors = append(actors, a)
	}
	return actors
}

// WaitingRoom is a round-0 room as ＠けんがく sees it; nil means no room waits
// under the ID, or it has timed out. It takes no lock and changes nothing.
func (s *Service) WaitingRoom(ctx context.Context, roomID string) (*runhost.WaitingRoom, error) {
	detail, err := s.repo.GetRoom(ctx, roomID)
	if errors.Is(err, ErrRoomNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if detail.Room.Status != StatusRecruiting || detail.Room.Round > 0 || s.isInactive(detail.Room.LastActivityAt, s.now()) {
		return nil, nil
	}
	r := detail.Room
	return &runhost.WaitingRoom{
		Spectation: runhost.Spectation{Kind: runKind, Name: r.Name, StageID: strconv.Itoa(r.Stage), Speed: r.Speed, Actors: detail.Actors(),
			Room: MatchObservation{Name: r.Name, TargetWins: r.TargetWins, Background: stagedata.Background(strconv.Itoa(r.Stage), "")}},
		AllowSpectators: r.AllowSpectators, PasswordHash: r.PasswordHash,
	}, nil
}

// LiveCharacterRoom returns the non-disbanded room the character is currently
// a member of, or nil when absent or disbanded.
func (s *Service) LiveCharacterRoom(ctx context.Context, characterID string) (*RoomDetail, error) {
	detail, err := s.GetCharacterRoom(ctx, characterID)
	if errors.Is(err, ErrRoomNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if detail.Room.Status == StatusDisbanded {
		return nil, nil
	}
	return &detail, nil
}

// HasLiveRoom reports whether the character is currently in a non-disbanded PvP room.
func (s *Service) HasLiveRoom(ctx context.Context, characterID string) (bool, error) {
	pv, err := s.LiveCharacterRoom(ctx, characterID)
	if err != nil {
		return false, err
	}
	return pv != nil, nil
}

// ReadActivity observes the character's live PvP room or unrecovered participation claim.
func (s *Service) ReadActivity(ctx context.Context, _, characterID string) (*playercontext.Activity, error) {
	pv, err := s.LiveCharacterRoom(ctx, characterID)
	if err != nil {
		return nil, fmt.Errorf("pvp activity: %w", err)
	}
	if pv != nil {
		a := playercontext.Activity{
			Kind:    "pvp",
			ID:      pv.Room.ID,
			Phase:   pv.Room.Status,
			Round:   pv.Room.Round,
			Role:    playercontext.RoleMember,
			Actions: []string{"pvp_leave"},
		}
		if pv.Room.LeaderCharacterID == characterID {
			a.Role = playercontext.RoleLeader
		}
		if pv.Room.Status == StatusRecruiting {
			a.MatchRoom = &playercontext.MatchRoom{Name: pv.Room.Name, TargetWins: pv.Room.TargetWins, Actors: pv.Actors(),
				Room: MatchObservation{Name: pv.Room.Name, TargetWins: pv.Room.TargetWins, Background: stagedata.Background(strconv.Itoa(pv.Room.Stage), "")}}
			// かいし is offered to every member; only the leader's first one starts (vs_player.cgi:40–41,89–92).
			a.Actions = append(a.Actions, "pvp_team", "player_inspect", "pvp_invite", "pvp_start")
			a.Actions = append(a.Actions, playercontext.WaitingRoomTalkActions()...)
			if a.Role == playercontext.RoleLeader {
				a.Actions = append(a.Actions, "pvp_kick")
			}
		}
		return &a, nil
	}
	// A SQL claim without a live room still requires PvP-owned recovery.
	roomID, err := s.GetCharacterClaim(ctx, characterID)
	if err != nil {
		return nil, fmt.Errorf("pvp claim activity: %w", err)
	}
	if roomID == "" {
		return nil, nil
	}
	_, pending, err := s.GetPendingSleepPenalty(ctx, characterID)
	if err != nil {
		return nil, fmt.Errorf("pvp penalty activity: %w", err)
	}
	return &playercontext.Activity{
		Kind:       "pvp",
		ID:         roomID,
		Phase:      playercontext.PhaseRecoveryPending,
		Role:       playercontext.RoleMember,
		BlocksWake: pending,
		Actions:    []string{"pvp_leave"},
	}, nil
}

// HasPublicActivity reports whether the character is in a live PvP room or holds a PvP claim.
func (s *Service) HasPublicActivity(ctx context.Context, characterID string) (bool, error) {
	pv, err := s.LiveCharacterRoom(ctx, characterID)
	if err != nil {
		return false, fmt.Errorf("public pvp activity: %w", err)
	}
	if pv != nil {
		return true, nil
	}
	claim, err := s.GetCharacterClaim(ctx, characterID)
	if err != nil {
		return false, fmt.Errorf("public pvp claim: %w", err)
	}
	return claim != "", nil
}
