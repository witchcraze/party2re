package database

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/casino"
)

func TestCasinoDepartureRetention(t *testing.T) {
	db := CreateTestDatabase(t, "players", "characters", "character_depots", "casino_departures", "casino_departure_claims")
	repo, err := NewCasinoRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	depart := func(room string, version int) error {
		return repo.CommitDeparture(ctx, &casino.Departure{Version: version, Pending: true, Member: casino.RoomMember{CharacterID: "leaver"},
			Detail: casino.RoomDetail{Room: casino.Room{ID: room}}}, func(context.Context) error { return nil })
	}
	publish := func(room string, version int) {
		t.Helper()
		if settled, err := repo.AcknowledgeDeparture(ctx, room, version); err != nil || !settled {
			t.Fatalf("acknowledge %s = %v, %v", room, settled, err)
		}
	}
	for _, room := range []string{"old", "recent", "unpublished"} {
		if err := depart(room, 1); err != nil {
			t.Fatal(err)
		}
	}
	publish("old", 1)
	publish("recent", 1)
	if _, err := db.ExecContext(ctx, `UPDATE casino_departures SET updated_at = NOW(6) - INTERVAL 25 HOUR WHERE room_id <> 'recent'`); err != nil {
		t.Fatal(err)
	}
	if err := repo.RetireDepartures(ctx, 24*time.Hour, 100); err != nil {
		t.Fatal(err)
	}
	for room, want := range map[string]int{"old": 0, "recent": 1, "unpublished": 1} {
		if d, err := repo.FindDeparture(ctx, room); err != nil || d.Version != want {
			t.Fatalf("%s = version %d, %v; want %d", room, d.Version, err, want)
		}
	}

	// A room that outlived its receipt continues its own version, once.
	if err := depart("old", 2); err != nil {
		t.Fatal(err)
	}
	publish("old", 2)
	if err := depart("old", 2); !errors.Is(err, casino.ErrDepartureRecovery) {
		t.Fatalf("stale departure = %v, want ErrDepartureRecovery", err)
	}
}

func TestGvGExitClaimRetention(t *testing.T) {
	db := CreateTestDatabase(t, "players", "characters", "character_depots", "gvg_exit_claims")
	repo, err := NewGvGRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	c, err := CreateTestCharacter(ctx, db, "GvGExit")
	if err != nil {
		t.Fatal(err)
	}
	for _, join := range []string{"old", "recent"} {
		for _, first := range []bool{true, false} {
			if claimed, err := repo.ClaimRoomExit(ctx, "room", c.ID, join); err != nil || claimed != first {
				t.Fatalf("claim %s = %v, %v; want %v", join, claimed, err, first)
			}
		}
	}
	if claimed, err := repo.ClaimRoomExit(ctx, "room", "deleted", "join"); err == nil {
		t.Fatalf("a missing character claimed an exit: %v", claimed)
	}
	if _, err := db.ExecContext(ctx, `UPDATE gvg_exit_claims SET created_at = NOW() - INTERVAL 25 HOUR WHERE join_id = 'old'`); err != nil {
		t.Fatal(err)
	}
	if err := repo.RetireExitClaims(ctx, 24*time.Hour, 100); err != nil {
		t.Fatal(err)
	}
	for join, want := range map[string]bool{"old": false, "recent": true} {
		if claimed, err := repo.HasRoomExitClaim(ctx, "room", c.ID, join); err != nil || claimed != want {
			t.Fatalf("%s after retirement = %v, %v; want %v", join, claimed, err, want)
		}
	}
}
