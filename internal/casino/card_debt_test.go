package casino_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/casino"
)

func TestCardGameBetsCanOverdraw(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	for _, tc := range []struct {
		game        casino.GameType
		first       string
		firstStored casino.MemberAction
		host        string
		last        string
	}{
		{casino.GameTypeIndian, "call", "showdown", "showdown", "call"},
		{casino.GameTypeHighLow, "fold", "fold", "high", "high"},
		{casino.GameTypeDoppel, "●", "●", "★", "●"},
	} {
		t.Run(string(tc.game), func(t *testing.T) {
			svc, _, rooms, _, roomID := setupThreePlayerDepartureRoom(t, tc.game, map[string]int64{"p2": 5})
			first := play(t, svc, roomID, "p2", tc.first)
			if first.Room.Pot != 10 || memberAction(t, rooms, roomID, "p2") != tc.firstStored {
				t.Fatalf("first wager: pot=%d, want 10; p2 action=%q, want %q", first.Room.Pot, memberAction(t, rooms, roomID, "p2"), tc.firstStored)
			}
			if tc.game == casino.GameTypeDoppel {
				if detail := play(t, svc, roomID, "p2", "◆"); detail.Room.Pot != 10 {
					t.Fatalf("mark reselection changed pot to %d", detail.Room.Pot)
				}
			}
			if acc, err := svc.GetAccount(ctx, "p2"); err != nil || acc.Coins != -5 {
				t.Fatalf("p2 coins=%d err=%v, want -5", acc.Coins, err)
			}

			play(t, svc, roomID, "p1", tc.host)
			settled := play(t, svc, roomID, "p3", tc.last)
			if settled.Room.Round != 0 || !slices.Equal(settled.Room.WinnerCharacterIDs, []string{"p1"}) {
				t.Fatalf("want settled p1 victory, got %+v", settled.Room)
			}
			if acc, err := svc.GetAccount(ctx, "p1"); err != nil || acc.Coins != 520 {
				t.Fatalf("winner coins=%d err=%v, want 520", acc.Coins, err)
			}
			if _, err := rooms.GetMember(ctx, roomID, "p2"); !errors.Is(err, casino.ErrMemberNotFound) {
				t.Fatalf("overdrawn player remained in room: %v", err)
			}
		})
	}
}
