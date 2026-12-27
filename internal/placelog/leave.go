package placelog

import (
	"context"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

// Leave is a committed ＠にげる from a waiting room that keeps members, whose
// rows the service owning the room publishes once (_battle.cgi:1330–1345).
type Leave struct {
	Room       Place
	RoomName   string
	ActorID    string
	ActorName  string
	ActorColor string
	// NewLeader is set when the leave handed the lead over.
	NewLeader string
	// OccurredAt is the time of the leave, which recovery may publish later.
	OccurredAt time.Time
}

// LeavePublisher writes a leave's rows. Losing them is display-only, so it
// reports nothing.
type LeavePublisher func(ctx context.Context, leave Leave)

// LeaveRows words the leaver's row and the handover notice, and names the
// notice's NPC. The notice is written only when the lead changed.
type LeaveRows func(Leave) (row, handover Entry)

// LeaveLog is the place-log LeavePublisher.
type LeaveLog struct {
	Log  LogStore
	Rows LeaveRows
	// Record stages the Replay scene that follows the rows; nil records none.
	Record LobbySceneRecorder
}

// Publish writes the leaver's row and then any handover notice to the room.
func (l LeaveLog) Publish(ctx context.Context, leave Leave) {
	row, handover := l.Rows(leave)
	row.OccurredAt, row.SpeakerKind, row.SpeakerCharacterID = leave.OccurredAt.UTC(), SpeakerCharacter, leave.ActorID
	row.Name, row.Color = leave.ActorName, leave.ActorColor
	rows := []Entry{row}
	if leave.NewLeader != "" {
		handover.OccurredAt, handover.SpeakerKind = row.OccurredAt, SpeakerNPC
		rows = append(rows, handover)
	}
	appendRows(ctx, l.Log, leave.Room, rows...)
	recordScene(ctx, l.Log, l.Record, corecharacter.Character{ID: leave.ActorID, Name: leave.ActorName, Color: leave.ActorColor}, leave.Room)
}
