package party

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/stagedata"
)

// GetActiveParty reads the live lobby and actor's membership without joining,
// refreshing ready timers, or consulting historical adventure logs.
func (s *Service) GetActiveParty(ctx context.Context, characterID string) (Party, Member, error) {
	return s.repo.GetActivePartyByCharacter(ctx, characterID)
}

// ReadActivity observes the character's active party lobby as a PlayerContext activity.
func (s *Service) ReadActivity(ctx context.Context, _, characterID string) (*playercontext.Activity, error) {
	p, member, err := s.GetActiveParty(ctx, characterID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("party activity: %w", err)
	}
	if member.CharacterID != characterID || member.PartyID != p.ID {
		return nil, errors.New("party activity membership mismatch")
	}
	a := playercontext.Activity{
		Kind:    "party",
		ID:      p.ID,
		Phase:   p.Status,
		Role:    playercontext.RoleMember,
		Actions: []string{"party_leave"},
	}
	if member.IsLeader && p.LeaderCharacterID == characterID {
		a.Role = playercontext.RoleLeader
	}
	if p.Status == StatusRecruiting {
		room, err := s.WaitingRoom(ctx, p.ID)
		if err != nil {
			return nil, fmt.Errorf("party waiting room: %w", err)
		}
		if room != nil {
			a.MatchRoom = &playercontext.MatchRoom{Name: room.Name, Mode: room.Mode, Actors: room.Actors, Room: room.Room}
		}
		a.Actions = append(a.Actions, "party_invite")
		a.Actions = append(a.Actions, playercontext.WaitingRoomTalkActions()...)
	}
	if p.Status == StatusRecruiting && a.Role == playercontext.RoleLeader {
		start := "party_start"
		switch p.Kind {
		case KindChallenge:
			start = "challenge_party_start"
		case KindDungeon:
			start = "dungeon_party_start"
		}
		a.Actions = append(a.Actions, start, "party_kick")
	}
	return &a, nil
}

// HasPublicActivity reports whether the character is currently in a live party lobby.
func (s *Service) HasPublicActivity(ctx context.Context, characterID string) (bool, error) {
	p, member, err := s.GetActiveParty(ctx, characterID)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("public party activity: %w", err)
	}
	if member.CharacterID != characterID || member.PartyID != p.ID {
		return false, errors.New("public party membership mismatch")
	}
	return true, nil
}

// WaitingRoomHeader holds the round-0 stage facts of a waiting Party, Challenge
// or Dungeon lobby for header formatting (vs_monster.cgi, vs_challenge.cgi,
// vs_dungeon.cgi get_header_data).
type WaitingRoomHeader struct {
	Kind       string
	StageName  string
	RoundLimit int
	Background string // asset ID
}

func (s *Service) waitingRoomHeader(kind, stageID, season string) WaitingRoomHeader {
	switch kind {
	case KindDungeon:
		st, err := s.dungeonStages.FindDungeonStage(stageID)
		if err == nil {
			return WaitingRoomHeader{Kind: KindDungeon, StageName: cmp.Or(st.InitialFloorName, st.Name), RoundLimit: st.InitialRoundLimit, Background: st.Background}
		}
		return WaitingRoomHeader{Kind: KindDungeon}
	case KindChallenge:
		st, err := s.challengeStages.FindChallengeStage(stageID)
		if err == nil {
			return WaitingRoomHeader{Kind: KindChallenge, StageName: st.Name, Background: st.Background}
		}
		return WaitingRoomHeader{Kind: KindChallenge}
	default:
		if st, err := s.stages.FindLobbyStage(stageID); err == nil {
			return WaitingRoomHeader{Kind: "normal", StageName: st.Name, Background: stagedata.Background(stageID, season)}
		}
		return WaitingRoomHeader{Kind: "normal"}
	}
}

// WaitingRoom is a waiting lobby as ＠けんがく sees it; nil means no lobby waits
// under the ID. It writes nothing: spectating is the spectator's own location.
func (s *Service) WaitingRoom(ctx context.Context, lobbyID string) (*runhost.WaitingRoom, error) {
	d, err := s.GetParty(ctx, lobbyID)
	if errors.Is(err, ErrNotFound) || err == nil && (d.Party.Status != StatusRecruiting || d.Party.sleepUntil != 0) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p := d.Party
	actors := make([]runhost.ObservedActor, 0, len(d.Members))
	for _, m := range d.Members {
		a := runhost.ObserveActor(m.BattleActor)
		a.ID, a.Name, a.TeamID, a.Leader = m.CharacterID, m.CharacterName, "allies", m.CharacterID == p.LeaderCharacterID
		actors = append(actors, a)
	}
	return &runhost.WaitingRoom{
		Spectation:      runhost.Spectation{Kind: cmp.Or(p.Kind, "normal"), Name: p.Name, StageID: p.StageID, Mode: p.Mode, Speed: p.Speed, Actors: actors, Room: s.waitingRoomHeader(p.Kind, p.StageID, p.Season)},
		AllowSpectators: p.AllowSpectators, PasswordHash: p.PasswordHash,
	}, nil
}
