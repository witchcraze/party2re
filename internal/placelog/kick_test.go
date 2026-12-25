package placelog_test

import (
	"context"
	"errors"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/placelog"
)

type leaderLookup struct {
	leader corecharacter.Character
	err    error
}

func (l leaderLookup) FindByID(context.Context, string) (corecharacter.Character, error) {
	return l.leader, l.err
}

func TestKickLogPublish(t *testing.T) {
	ctx := context.Background()
	room := placelog.Place{Kind: placelog.KindQuestRoom, ID: "r1"}
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.FixedZone("JST", 9*60*60))
	words := func(k placelog.Kick) (notice, row placelog.Entry) {
		return placelog.Entry{Name: "npc", Color: "pink", Text: "notice " + k.RoomName}, placelog.Entry{Text: "kick " + k.TargetName}
	}
	kick := placelog.Kick{Lobby: placelog.QuestLobbyPlace, Room: room, RoomName: "Arena", LeaderID: "c1", LeaderName: "Alice", LeaderColor: "red", TargetID: "c2", TargetName: "Bob", OccurredAt: at}
	current := leaderLookup{leader: corecharacter.Character{ID: "c1", Name: "Alice", Color: "blue"}}

	for _, tc := range []struct {
		name     string
		edit     func(*placelog.Kick)
		speakers leaderLookup
		color    string
		rows     int
	}{
		{"snapshot color", func(*placelog.Kick) {}, current, "red", 1},
		{"current color without a snapshot", func(k *placelog.Kick) { k.LeaderColor = "" }, current, "blue", 1},
		{"unknown color keeps the row", func(k *placelog.Kick) { k.LeaderColor = "" }, leaderLookup{err: errors.New("db down")}, "", 1},
		{"no room row", func(k *placelog.Kick) { k.Room = placelog.Place{} }, current, "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newMemoryLogStore()
			scenes := 0
			log := placelog.KickLog{Log: store, Speakers: tc.speakers, Rows: words,
				Record: func(ctx context.Context, actor corecharacter.Character, roomID string, read func(context.Context) ([]placelog.Entry, error)) error {
					scenes++
					// The scene follows the row it shows.
					if rows, err := read(ctx); err != nil || len(rows) != 1 || roomID != "r1" || actor.ID != "c1" || actor.Color != tc.color {
						t.Errorf("scene of %s by %+v: %+v %v", roomID, actor, rows, err)
					}
					return errors.New("staging down")
				}}
			k := kick
			tc.edit(&k)
			before := time.Now()
			log.Publish(ctx, k)

			notices := store.rows(placelog.QuestLobbyPlace)
			if len(notices) != 1 || notices[0].OccurredAt.Before(before) {
				t.Fatalf("notices %+v", notices)
			}
			notices[0].OccurredAt = time.Time{}
			if notices[0] != (placelog.Entry{SpeakerKind: placelog.SpeakerNPC, Name: "npc", Color: "pink", Text: "notice Arena", RecipientCharacterID: "c2"}) {
				t.Errorf("notice %+v", notices[0])
			}
			rows := store.rows(room)
			if len(rows) != tc.rows || scenes != tc.rows {
				t.Fatalf("rows %+v, scenes %d", rows, scenes)
			}
			if tc.rows == 1 && rows[0] != (placelog.Entry{OccurredAt: at.UTC(), SpeakerKind: placelog.SpeakerCharacter, SpeakerCharacterID: "c1", Name: "Alice", Color: tc.color, Text: "kick Bob"}) {
				t.Errorf("row %+v", rows[0])
			}
		})
	}
}
