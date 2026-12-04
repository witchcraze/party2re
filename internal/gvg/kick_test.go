package gvg_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/gvg"
)

type recordedWaits map[string]time.Time

func (w recordedWaits) ImposeActionWaitUntil(_ context.Context, id string, until time.Time) error {
	w[id] = until
	return nil
}

func TestKickMember(t *testing.T) {
	ctx := context.Background()
	svc, rooms, chars, _, roomID := setupTwoGuildRoom(t, 1, &mockBattleEngine{outcome: corebattle.OutcomeWin})
	waits := recordedWaits{}
	svc.SetActionWait(waits)
	before, err := rooms.GetRoom(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}

	// The last failing legacy check wins: a non-leader's self-kick is a non-leader's.
	for _, tc := range []struct{ actor, target string }{{"c1", "c1"}, {"c2", "c3"}, {"c2", "c2"}, {"c1", "nobody"}} {
		_, err := svc.KickMember(ctx, roomID, tc.actor, tc.target)
		want := map[string]error{"c1c1": gvg.ErrCannotKickSelf, "c2c3": gvg.ErrNotRoomLeader, "c2c2": gvg.ErrNotRoomLeader, "c1nobody": gvg.ErrCharacterNotInRoom}[tc.actor+tc.target]
		if !errors.Is(err, want) {
			t.Fatalf("%s kicks %s: %v, want %v", tc.actor, tc.target, err, want)
		}
	}
	if after, _ := rooms.GetRoom(ctx, roomID); !reflect.DeepEqual(after, before) || len(waits) != 0 {
		t.Fatal("a rejected kick changed the room or imposed a wait", after, waits)
	}

	start := time.Now()
	res, err := svc.KickMember(ctx, roomID, "c1", "c3")
	if err != nil {
		t.Fatal(err)
	}
	if res != (gvg.KickResult{RoomName: "TestWar", LeaderName: "Leader", TargetName: "Enemy"}) {
		t.Fatal(res)
	}
	after, err := rooms.GetRoom(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	// 2 + 1 + 1: unlike ＠にげる, the kicked member's join GP stays.
	if len(after.Members) != 2 || after.Room.PrizePool != before.Room.PrizePool || after.Room.LeaderCharacterID != "c1" {
		t.Fatal("kick roster", after.Members, after.Room.PrizePool)
	}
	if _, err := rooms.GetCharacterRoom(ctx, "c3"); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatal("kicked member still mapped", err)
	}
	if wait := waits["c3"].Sub(start); wait < gvg.KickActionWait || wait > gvg.KickActionWait+time.Minute {
		t.Fatal("kick wait", wait)
	}
	if chars.characters["c3"].Tired != 0 {
		t.Fatal("a kick settled an exit", chars.characters["c3"])
	}

	// After the first かいし, the room is no longer kickable.
	if _, err := svc.JoinRoom(ctx, "c3", roomID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartMatch(ctx, "c1", roomID); err != nil {
		t.Fatal(err)
	}
	delete(waits, "c3")
	if _, err := svc.KickMember(ctx, roomID, "c1", "c3"); !errors.Is(err, gvg.ErrMatchAlreadyStarted) || len(waits) != 0 {
		t.Fatal("kicked after start", err, waits)
	}
}
