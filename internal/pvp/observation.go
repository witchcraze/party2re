package pvp

import (
	"context"
	"errors"
	"strconv"

	"github.com/witchcraze/party2re/internal/runhost"
)

// Actors shows the waiting members as the actors their match's run will show.
func (d RoomDetail) Actors() []runhost.ObservedActor {
	actors := make([]runhost.ObservedActor, 0, len(d.Members))
	for _, m := range d.Members {
		actors = append(actors, runhost.ObservedActor{ID: m.CharacterID, Name: m.CharacterName, TeamID: m.TeamColor,
			HP: m.HP, MaxHP: m.MaxHP, MP: m.MP, MaxMP: m.MaxMP, Leader: m.CharacterID == d.Room.LeaderCharacterID, Header: runhost.ObserveHeader(m.battleActor)})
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
			Room: MatchObservation{Name: r.Name, TargetWins: r.TargetWins}},
		AllowSpectators: r.AllowSpectators, PasswordHash: r.PasswordHash,
	}, nil
}
