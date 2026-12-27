package placelog_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/placelog"
)

func TestLeaveLogPublish(t *testing.T) {
	room := placelog.Place{Kind: placelog.KindQuestRoom, ID: "r1"}
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.FixedZone("JST", 9*60*60))
	actor := placelog.Entry{OccurredAt: at.UTC(), SpeakerKind: placelog.SpeakerCharacter, SpeakerCharacterID: "c1", Name: "Alice", Color: "red", Text: "left"}
	handover := placelog.Entry{OccurredAt: at.UTC(), SpeakerKind: placelog.SpeakerNPC, Name: "npc", Color: "pink", Text: "Arena to Bob"}
	for _, tc := range []struct {
		name, newLeader string
		want            []placelog.Entry // Newest first.
	}{
		{"member", "", []placelog.Entry{actor}},
		{"leader", "Bob", []placelog.Entry{handover, actor}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newMemoryLogStore()
			var scene []placelog.Entry
			placelog.LeaveLog{Log: store,
				Rows: func(l placelog.Leave) (row, notice placelog.Entry) {
					return placelog.Entry{Text: "left"}, placelog.Entry{Name: "npc", Color: "pink", Text: l.RoomName + " to " + l.NewLeader}
				},
				Record: func(ctx context.Context, by corecharacter.Character, roomID string, read func(context.Context) ([]placelog.Entry, error)) error {
					if roomID != "r1" || by.ID != "c1" || by.Color != "red" {
						t.Errorf("scene of %s by %+v", roomID, by)
					}
					scene, _ = read(ctx)
					return errors.New("staging down")
				},
			}.Publish(t.Context(), placelog.Leave{Room: room, RoomName: "Arena", ActorID: "c1", ActorName: "Alice", ActorColor: "red", NewLeader: tc.newLeader, OccurredAt: at})
			if rows := store.rows(room); !slices.Equal(rows, tc.want) || !slices.Equal(scene, tc.want) || store.writes != 1 {
				t.Fatalf("rows %+v, scene %+v, writes %d; want %+v", rows, scene, store.writes, tc.want)
			}
		})
	}
}
