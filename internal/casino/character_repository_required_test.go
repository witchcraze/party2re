package casino_test

import (
	"context"
	"testing"

	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/testutil/casinotest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

// Admission, departure and win updates lock or change characters, so a service
// without their repository must reject instead of skipping the step.
func TestRoomMutationsRequireTheCharacterRepository(t *testing.T) {
	ctx := context.Background()
	const want = "character repository is required"
	accounts := newMockPrizeCasinoRepo()
	for _, id := range []string{"p1", "p2", "spec"} {
		accounts.accounts[id] = casino.Account{CharacterID: id, Coins: 500}
	}
	rooms := casinotest.NewMemoryRoomRepository()
	departures := casinotest.NewMemoryDepartureRepository()
	options := []casino.Option{casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(rooms), casino.WithDepartureRepository(departures)}
	svc, err := casino.NewService(accounts, options...)
	if err != nil {
		t.Fatal(err)
	}
	expect := func(step string, err error) {
		t.Helper()
		if err == nil || err.Error() != want {
			t.Fatalf("%s: got %v, want %q", step, err, want)
		}
	}

	_, err = svc.CreateRoom(ctx, "p1", casino.CreateRoomRequest{Name: "room", GameType: casino.GameTypeIndian, Speed: casino.SpeedFast, MaxPlayers: 4, Rate: 10})
	expect("create", err)

	room := casino.Room{ID: "room", Name: "room", GameType: casino.GameTypeIndian, Status: casino.RoomStatusWaiting, LeaderCharacterID: "p1", Rate: 10, MaxPlayers: 4, AllowSpectators: true}
	if err := rooms.CreateRoom(ctx, room, casino.RoomMember{RoomID: "room", CharacterID: "p1"}); err != nil {
		t.Fatal(err)
	}
	if err := rooms.AddMember(ctx, casino.RoomMember{RoomID: "room", CharacterID: "p2"}); err != nil {
		t.Fatal(err)
	}
	_, err = svc.SpectateRoom(ctx, "room", "spec", "")
	expect("spectate", err)
	_, err = svc.LeaveRoom(ctx, "room", "p2")
	expect("leave", err)
	if d, err := departures.FindDeparture(ctx, "room"); err != nil || d.Version != 0 {
		t.Fatalf("rejected departure was recorded: %+v %v", d, err)
	}

	if _, err := svc.StartGame(ctx, "room", "p1"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PlayRoomAction(ctx, "room", "p1", "showdown"); err != nil {
		t.Fatal(err)
	}
	_, err = svc.PlayRoomAction(ctx, "room", "p2", "showdown")
	expect("win", err)
}
