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

// WaitingRoomHeader holds the round-0 stage facts of a waiting Party, Challenge
// or Dungeon lobby for header formatting (vs_monster.cgi, vs_challenge.cgi,
// vs_dungeon.cgi get_header_data).
type WaitingRoomHeader struct {
	Kind       string
	StageName  string
	RoundLimit int
}

func (s *Service) waitingRoomHeader(kind, stageID string) WaitingRoomHeader {
	switch kind {
	case KindDungeon:
		st, err := s.findDungeonStage(stageID)
		if err == nil {
			return WaitingRoomHeader{Kind: KindDungeon, StageName: cmp.Or(st.InitialFloorName, st.Name), RoundLimit: st.InitialRoundLimit}
		}
		return WaitingRoomHeader{Kind: KindDungeon}
	case KindChallenge:
		st, err := s.findChallengeStage(stageID)
		if err == nil {
			return WaitingRoomHeader{Kind: KindChallenge, StageName: st.Name}
		}
		return WaitingRoomHeader{Kind: KindChallenge}
	default:
		if s.stages != nil {
			if st, err := s.stages.FindLobbyStage(stageID); err == nil {
				return WaitingRoomHeader{Kind: "normal", StageName: st.Name}
			}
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
		a := runhost.ObservedActor{ID: m.CharacterID, Name: m.CharacterName, TeamID: "allies", HP: m.HP, MaxHP: m.MaxHP, Leader: m.CharacterID == p.LeaderCharacterID, Header: runhost.ObserveHeader(m.BattleActor)}
		if m.BattleActor != nil {
			mp, maxMP := m.BattleActor.MP, m.BattleActor.MaxMP
			a.MP, a.MaxMP = &mp, &maxMP
		}
		actors = append(actors, a)
	}
	return &runhost.WaitingRoom{
		Spectation:      runhost.Spectation{Kind: cmp.Or(p.Kind, "normal"), Name: p.Name, StageID: p.StageID, Mode: p.Mode, Speed: p.Speed, Actors: actors, Room: s.waitingRoomHeader(p.Kind, p.StageID)},
		AllowSpectators: p.AllowSpectators, PasswordHash: p.PasswordHash,
	}, nil
}
