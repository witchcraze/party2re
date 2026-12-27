package placelog

import (
	"context"
	"log/slog"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

// Kick is a committed ＠きっく whose rows the service owning the room publishes
// once (_skill.cgi:796–837, _casino.cgi:148–187).
type Kick struct {
	// Lobby is where the removed member reads the private notice.
	Lobby Place
	// Room takes the leader's public row; zero writes none, as for a run, whose
	// own log already holds it.
	Room       Place
	RoomName   string
	LeaderID   string
	LeaderName string
	// LeaderColor is empty when the service keeps no snapshot; the row then
	// takes the leader's current color.
	LeaderColor string
	TargetID    string
	TargetName  string
	// OccurredAt is the time of the kick, which recovery may publish later.
	OccurredAt time.Time
}

// KickPublisher writes a kick's rows. Losing them is display-only, so it
// reports nothing.
type KickPublisher func(ctx context.Context, kick Kick)

// KickRows words the notice and the leader's row, and names the notice's NPC.
type KickRows func(Kick) (notice, row Entry)

// KickLog is the place-log KickPublisher.
type KickLog struct {
	Log      LogStore
	Speakers SpeakerLookup
	Rows     KickRows
	// Record stages the Replay scene that follows the row; nil records none.
	Record LobbySceneRecorder
}

// Publish writes the private notice to the lobby and the leader's row to the room.
func (l KickLog) Publish(ctx context.Context, k Kick) {
	notice, row := l.Rows(k)
	notice.OccurredAt, notice.SpeakerKind, notice.RecipientCharacterID = time.Now().UTC(), SpeakerNPC, k.TargetID
	appendRows(ctx, l.Log, k.Lobby, notice)
	if k.Room == (Place{}) {
		return
	}
	leader := corecharacter.Character{ID: k.LeaderID, Name: k.LeaderName, Color: k.LeaderColor}
	if leader.Color == "" {
		current, err := l.Speakers.FindByID(ctx, k.LeaderID)
		if err != nil {
			slog.WarnContext(ctx, "kick row leader color unknown", slog.String("character_id", k.LeaderID), slog.String("error", err.Error()))
		}
		leader.Color = current.Color
	}
	row.OccurredAt, row.SpeakerKind, row.SpeakerCharacterID = k.OccurredAt.UTC(), SpeakerCharacter, leader.ID
	row.Name, row.Color = leader.Name, leader.Color
	appendRows(ctx, l.Log, k.Room, row)
	recordScene(ctx, l.Log, l.Record, leader, k.Room)
}

// recordScene stages the Replay scene that follows a room's rows; a nil record stages none.
func recordScene(ctx context.Context, log LogStore, record LobbySceneRecorder, actor corecharacter.Character, room Place) {
	if record == nil {
		return
	}
	if err := record(ctx, actor, room.ID, func(ctx context.Context) ([]Entry, error) {
		return log.Read(ctx, room, "")
	}); err != nil {
		slog.WarnContext(ctx, "lobby replay scene not recorded", slog.String("room_id", room.ID), slog.String("error", err.Error()))
	}
}

func appendRows(ctx context.Context, log LogStore, place Place, rows ...Entry) {
	if err := log.Append(ctx, place, rows...); err != nil {
		slog.WarnContext(ctx, "place log append failed", slog.String("place", place.Kind+":"+place.ID), slog.String("error", err.Error()))
	}
}
