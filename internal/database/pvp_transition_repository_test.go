package database

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/pvp"
)

func TestPvPTransitionRepository_ListOverdueRoomsCursor(t *testing.T) {
	db := CreateTestDatabase(t, "players", "characters", "character_depots", "pvp_room_transitions", "pvp_character_claims")
	repo, err := NewPvPTransitionRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	charIDs := make([]string, 8)
	for i := range charIDs {
		c, err := CreateTestCharacter(ctx, db, fmt.Sprintf("pvp-cursor-%d", i))
		if err != nil {
			t.Fatal(err)
		}
		charIDs[i] = c.ID
	}

	cutoff := time.Date(2026, 3, 1, 1, 0, 0, 0, time.UTC)
	t1 := cutoff.Add(-10 * time.Minute)
	t2 := cutoff.Add(-5 * time.Minute)
	fresh := cutoff.Add(10 * time.Minute)

	insertRow := func(roomID, charID string, lastActivity sql.NullTime, pending bool) {
		t.Helper()
		if _, err := db.ExecContext(ctx,
			`INSERT INTO pvp_room_transitions (room_id, version, pending, last_activity_at, transition_json) VALUES (?, 1, ?, ?, '{}')`,
			roomID, pending, lastActivity); err != nil {
			t.Fatal(err)
		}
		if charID != "" {
			if _, err := db.ExecContext(ctx,
				`INSERT INTO pvp_character_claims (character_id, room_id) VALUES (?, ?)`, charID, roomID); err != nil {
				t.Fatal(err)
			}
		}
	}

	insertRow("null-a", charIDs[0], sql.NullTime{}, true)
	insertRow("null-b", charIDs[1], sql.NullTime{}, true)
	insertRow("t1-a", charIDs[2], sql.NullTime{Time: t1, Valid: true}, false)
	insertRow("t1-b", charIDs[3], sql.NullTime{Time: t1, Valid: true}, false)
	insertRow("t2-a", charIDs[4], sql.NullTime{Time: t2, Valid: true}, false)
	insertRow("fresh-pending", charIDs[5], sql.NullTime{Time: fresh, Valid: true}, true)
	insertRow("fresh-ok", charIDs[6], sql.NullTime{Time: fresh, Valid: true}, false)
	insertRow("unclaimed", "", sql.NullTime{Time: t1, Valid: true}, false)

	if got, err := repo.ListOverdueRooms(ctx, cutoff, pvp.OverdueCursor{}, 0); err != nil || len(got) != 0 {
		t.Fatalf("limit=0 got=%+v err=%v, want empty", got, err)
	}

	wantOrder := []pvp.OverdueCursor{
		{RoomID: "null-a"},
		{RoomID: "null-b"},
		{RoomID: "t1-a", LastActivityAt: t1},
		{RoomID: "t1-b", LastActivityAt: t1},
		{RoomID: "t2-a", LastActivityAt: t2},
		{RoomID: "fresh-pending", LastActivityAt: fresh},
	}

	var collected []pvp.OverdueCursor
	var cursor pvp.OverdueCursor
	for range 10 {
		page, err := repo.ListOverdueRooms(ctx, cutoff, cursor, 2)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		collected = append(collected, page...)
		cursor = page[len(page)-1]
	}

	if !slices.Equal(collected, wantOrder) {
		t.Fatalf("paginated overdue rooms = %+v, want %+v", collected, wantOrder)
	}
}
