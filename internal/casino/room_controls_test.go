package casino

import (
	"reflect"
	"testing"
)

func TestRoomViewControls(t *testing.T) {
	t.Parallel()
	v := RoomView{Room: RoomObservation{RoomSummary: RoomSummary{GameType: GameTypeHighLow, Status: RoomStatusWaiting, ParticipantCount: 2}, LeaderCharacterID: "hero", CurrentBet: 10, MaxBet: 50}, Members: []MemberObservation{{CharacterID: "hero"}, {CharacterID: "peer", CharacterName: "Peer"}, {CharacterID: "watcher", CharacterName: "Watcher", IsSpectator: true}}}
	c, err := v.Controls("hero", 1000)
	if err != nil || c.Role != "leader" || !c.CanStart || !reflect.DeepEqual(c.KickTargets, []KickTarget{{CharacterID: "peer", Name: "Peer"}, {CharacterID: "watcher", Name: "Watcher"}}) || len(c.Actions) != 0 {
		t.Fatalf("waiting controls: %+v %v", c, err)
	}
	v.Room.Round, v.Room.Status = 1, RoomStatusInProgress
	for _, tc := range []struct {
		actor, role         string
		game                GameType
		currentBet          int64
		startingPlayerCount int
		actions             []string
	}{
		{"hero", "leader", GameTypeIndian, 10, 0, []string{"call", "showdown", "fold"}},
		{"peer", "member", GameTypeHighLow, 10, 0, []string{"call", "high", "fold"}},
		{"hero", "leader", GameTypeDoppel, 10, 2, []string{"★", "●", "◆"}},
		{"watcher", "spectator", GameTypeIndian, 10, 0, []string{}},
	} {
		v.Room.GameType = tc.game
		v.Room.CurrentBet = tc.currentBet
		v.Room.StartingPlayerCount = tc.startingPlayerCount
		c, err := v.Controls(tc.actor, 1000)
		if err != nil || c.Role != tc.role || c.CanStart || len(c.KickTargets) != 0 || !reflect.DeepEqual(c.Actions, tc.actions) {
			t.Fatalf("%s/%s: %+v %v", tc.game, tc.actor, c, err)
		}
	}
	v.Room.GameType, v.Room.ParticipantCount, v.Room.StartingPlayerCount = GameTypeHighLow, 3, 0
	c, _ = v.Controls("hero", 1000)
	if !reflect.DeepEqual(c.Actions, []string{"call", "high", "low", "fold"}) {
		t.Fatalf("low choices: %+v", c)
	}
	v.Members[0].Action = "high"
	c, _ = v.Controls("hero", 1000)
	if len(c.Actions) != 0 {
		t.Fatal("acted member can act again")
	}
	v.Room.GameType, v.Room.CurrentBet, v.Room.StartingPlayerCount = GameTypeDoppel, 10, 3
	c, _ = v.Controls("hero", 1000)
	if len(c.Actions) != 4 {
		t.Fatal("existing Doppel mark reselection was hidden")
	}
	v.Room.StartingPlayerCount = 8
	c, _ = v.Controls("hero", 1000)
	if len(c.Actions) != len(AuthenticDoppelMarks) {
		t.Fatalf("expected 8 marks for 8 starting players, got %d (%v)", len(c.Actions), c.Actions)
	}
	v.Room.StartingPlayerCount = 0
	c, _ = v.Controls("hero", 1000)
	if len(c.Actions) != 0 {
		t.Fatalf("expected no Doppel marks when StartingPlayerCount is 0, got %v", c.Actions)
	}
	if _, err := v.Controls("outsider", 1000); err != ErrRoomViewForbidden {
		t.Fatalf("outsider: %v", err)
	}

	// つづける needs now_bet < max_bet && coin >= now_bet (casino_highlow.cgi:13-16).
	v.Members[0].Action = ""
	v.Room.GameType, v.Room.CurrentBet, v.Room.StartingPlayerCount = GameTypeHighLow, 10, 0
	for _, tc := range []struct {
		bet, coins int64
		call       bool
	}{{10, 10, true}, {10, 9, false}, {50, 1000, false}} {
		v.Room.CurrentBet = tc.bet
		c, _ = v.Controls("hero", tc.coins)
		if got := len(c.Actions) > 0 && c.Actions[0] == "call"; got != tc.call {
			t.Fatalf("bet %d coins %d: %v", tc.bet, tc.coins, c.Actions)
		}
	}

	// A mid-game entrant sits out every game and adds no Doppel mark; departures keep StartingPlayerCount fixed.
	v.Members = append(v.Members, MemberObservation{CharacterID: "late", Action: MemberWaiting})
	v.Room.ParticipantCount, v.Room.CurrentBet, v.Room.StartingPlayerCount = 3, 10, 2
	for _, game := range []GameType{GameTypeIndian, GameTypeHighLow, GameTypeDoppel} {
		v.Room.GameType = game
		if c, _ = v.Controls("late", 1000); len(c.Actions) != 0 {
			t.Fatalf("%s waiting entrant offered %v", game, c.Actions)
		}
	}
	if c, _ = v.Controls("hero", 1000); !reflect.DeepEqual(c.Actions, []string{"★", "●", "◆"}) {
		t.Fatalf("waiting entrant widened Doppel marks: %v", c.Actions)
	}
	v.Room.ParticipantCount, v.Room.CurrentBet, v.Room.StartingPlayerCount = 2, 10, 3
	if c, _ = v.Controls("hero", 1000); !reflect.DeepEqual(c.Actions, []string{"★", "●", "◆", "♪"}) {
		t.Fatalf("departure shrank Doppel marks: %v", c.Actions)
	}
}

func TestSlotBetRates(t *testing.T) {
	t.Parallel()
	for _, job := range []string{"", "job-01", "job-46", "46"} {
		want := []int64{1, 10, 50, 100}
		if job == "job-46" || job == "46" {
			want = append(want, 200)
		}
		if got := SlotBetRates(job); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %v", job, got)
		}
	}
}

func TestRoomActionsAcceptOnlyOfferedValues(t *testing.T) {
	t.Parallel()
	for _, alias := range []string{"つづける", "tsuzukeru", "ハイ", "0", "waiting", "hidden", ""} {
		if Action(alias).Valid() || HighLowAction(alias).Valid(MaxPartyCount) {
			t.Errorf("%q is a card action", alias)
		}
		if _, err := ParseDoppelMark(alias); err == nil {
			t.Errorf("%q is a Doppel mark", alias)
		}
	}
	for game, actions := range map[GameType][]string{GameTypeIndian: {"call", "showdown", "fold"}, GameTypeHighLow: {"call", "high", "low", "fold"}, GameTypeDoppel: {"★", "●", "◆", "♪"}} {
		v := RoomView{Room: RoomObservation{RoomSummary: RoomSummary{GameType: game, Status: RoomStatusInProgress, ParticipantCount: 3}, Round: 1, CurrentBet: 10, MaxBet: 50, StartingPlayerCount: 3}, Members: []MemberObservation{{CharacterID: "hero"}}}
		c, err := v.Controls("hero", 1000)
		if err != nil || !reflect.DeepEqual(c.Actions, actions) {
			t.Fatalf("%s offers %v: %v", game, c.Actions, err)
		}
		for _, a := range c.Actions {
			_, markErr := ParseDoppelMark(a)
			if ok := map[GameType]bool{GameTypeIndian: Action(a).Valid(), GameTypeHighLow: HighLowAction(a).Valid(3), GameTypeDoppel: markErr == nil}[game]; !ok {
				t.Errorf("%s rejects its offered %q", game, a)
			}
		}
	}
}
