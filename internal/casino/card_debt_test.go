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
			// write_user saves no negative balance (lib/system.cgi:70).
			if acc, err := svc.GetAccount(ctx, "p2"); err != nil || acc.Coins != 0 {
				t.Fatalf("p2 coins=%d err=%v, want 0", acc.Coins, err)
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

// An overdrawn player who wins on another's later action keeps the whole pot;
// one whose own action settles the game is paid before the balance is saved.
func TestOverdrawnWinnerIsPaidOnTheUnsavedBalance(t *testing.T) {
	t.Parallel()
	for game, actions := range map[casino.GameType]map[string]string{
		casino.GameTypeIndian:  {"p1": "showdown", "p2": "showdown", "p3": "showdown"},
		casino.GameTypeHighLow: {"p1": "high", "p2": "high", "p3": "high"},
		casino.GameTypeDoppel:  {"p1": "●", "p2": "●", "p3": "★"},
	} {
		for want, order := range map[int64][]string{30: {"p2", "p1", "p3"}, 25: {"p1", "p3", "p2"}} {
			t.Run(string(game)+"/last "+order[2], func(t *testing.T) {
				svc, _, rooms, _, roomID := setupThreePlayerDepartureRoom(t, game, map[string]int64{"p2": 5})
				if game != casino.GameTypeDoppel {
					setCard(t, rooms, roomID, "p1", 0)
					setCard(t, rooms, roomID, "p2", 12)
				}
				var last *casino.RoomDetail
				for _, id := range order {
					last = play(t, svc, roomID, id, actions[id])
				}
				acc, err := svc.GetAccount(t.Context(), "p2")
				if err != nil || acc.Coins != want || !slices.Equal(last.Room.WinnerCharacterIDs, []string{"p2"}) {
					t.Fatalf("coins=%d err=%v winners=%v, want %d for p2", acc.Coins, err, last.Room.WinnerCharacterIDs, want)
				}
			})
		}
	}
}
