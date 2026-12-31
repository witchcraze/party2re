package gvg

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
		a.ID, a.Name, a.TeamID, a.Leader = m.CharacterID, m.CharacterName, m.GuildColor, m.CharacterID == d.Room.LeaderCharacterID
		actors = append(actors, a)
	}
	return actors
}

// WaitingRoom is a round-0 room as ＠けんがく sees it; nil means no room waits
// under the ID, or the idle sweep is removing it. It takes no lock and changes
// nothing.
func (s *Service) WaitingRoom(ctx context.Context, roomID string) (*runhost.WaitingRoom, error) {
	detail, err := s.repo.GetRoom(ctx, roomID)
	if errors.Is(err, ErrRoomNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if detail.Room.Status != StatusRecruiting || detail.Room.Round > 0 || !detail.Room.sleepUntil.IsZero() {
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

// HasLiveRoom reports whether the character is currently in a non-disbanded GvG room.
func (s *Service) HasLiveRoom(ctx context.Context, characterID string) (bool, error) {
	gv, err := s.LiveCharacterRoom(ctx, characterID)
	if err != nil {
		return false, err
	}
	return gv != nil, nil
}

// ReadActivity observes the character's live GvG room or pending departure mapping.
func (s *Service) ReadActivity(ctx context.Context, _, characterID string) (*playercontext.Activity, error) {
	gv, err := s.LiveCharacterRoom(ctx, characterID)
	if err != nil {
		return nil, fmt.Errorf("gvg activity: %w", err)
	}
	if gv != nil {
		a := playercontext.Activity{
			Kind:    "gvg",
			ID:      gv.Room.ID,
			Phase:   gv.Room.Status,
			Round:   gv.Room.Round,
			Role:    playercontext.RoleMember,
			Actions: []string{"gvg_leave"},
		}
		if gv.Room.LeaderCharacterID == characterID {
			a.Role = playercontext.RoleLeader
		}
		if gv.Room.Status == StatusRecruiting {
			a.MatchRoom = &playercontext.MatchRoom{Name: gv.Room.Name, TargetWins: gv.Room.TargetWins, Actors: gv.Actors(),
				Room: MatchObservation{Name: gv.Room.Name, TargetWins: gv.Room.TargetWins, Background: stagedata.Background(strconv.Itoa(gv.Room.Stage), "")}}
			// しらべる, さそう and かいし are offered to every member; only the leader's first かいし starts (vs_guild.cgi:31–58).
			a.Actions = append(a.Actions, "player_inspect", "gvg_invite", "gvg_start")
			a.Actions = append(a.Actions, playercontext.WaitingRoomTalkActions()...)
			if a.Role == playercontext.RoleLeader {
				a.Actions = append(a.Actions, "gvg_kick")
			}
		}
		return &a, nil
	}
	// A committed departure whose mapping cleanup failed is finished by gvg_leave.
	roomID, err := s.PendingDepartureRoom(ctx, characterID)
	if err != nil {
		return nil, fmt.Errorf("gvg pending departure: %w", err)
	}
	if roomID == "" {
		return nil, nil
	}
	return &playercontext.Activity{
		Kind:    "gvg",
		ID:      roomID,
		Phase:   playercontext.PhaseRecoveryPending,
		Role:    playercontext.RoleMember,
		Actions: []string{"gvg_leave"},
	}, nil
}

// HasPublicActivity reports whether the character is currently in a live GvG room.
func (s *Service) HasPublicActivity(ctx context.Context, characterID string) (bool, error) {
	gv, err := s.LiveCharacterRoom(ctx, characterID)
	if err != nil {
		return false, fmt.Errorf("public gvg activity: %w", err)
	}
	return gv != nil, nil
}
