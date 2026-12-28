package casino_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/casino"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/testutil/casinotest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func TestParseDoppelMark(t *testing.T) {
	t.Parallel()
	tests := []struct {
		input   string
		want    int
		wantErr bool
	}{
		{"★", 0, false},
		{"●", 1, false},
		{"◆", 2, false},
		{"♪", 3, false},
		{"■", 4, false},
		{"▲", 5, false},
		{"†", 6, false},
		{"▼", 7, false},
		{"0", -1, true},
		{"invalid", -1, true},
		{"", -1, true},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := casino.ParseDoppelMark(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseDoppelMark(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("ParseDoppelMark(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestMultiplayerDoppel_ChildrenWin_LeaderTransfer(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	casinoRepo := newMockPrizeCasinoRepo()
	roomRepo := newMockMemoryRoomRepo()

	charRepo := &inMemoryCharRepo{chars: make(map[string]corecharacter.Character)}
	svc, err := casino.NewService(casinoRepo, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(roomRepo), casino.WithCharacterRepository(charRepo))
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	p1 := "dp-p1"
	p2 := "dp-p2"
	p3 := "dp-p3"
	for _, actor := range []string{p1, p2, p3} {
		charRepo.chars[actor] = corecharacter.Character{ID: actor}
	}

	casinoRepo.accounts[p1] = casino.Account{CharacterID: p1, Coins: 500}
	casinoRepo.accounts[p2] = casino.Account{CharacterID: p2, Coins: 500}
	casinoRepo.accounts[p3] = casino.Account{CharacterID: p3, Coins: 500}

	// 1. P1 creates Doppel room (Rate = 20)
	detail, err := svc.CreateRoom(ctx, p1, casino.CreateRoomRequest{
		Name:            "DoppelLobby",
		GameType:        casino.GameTypeDoppel,
		Speed:           casino.SpeedFast,
		MaxPlayers:      4,
		Rate:            20,
		AllowSpectators: true,
	})
	if err != nil {
		t.Fatalf("CreateRoom failed: %v", err)
	}
	roomID := detail.Room.ID

	// 2. P2 and P3 join
	if _, err := svc.JoinRoom(ctx, roomID, p2, ""); err != nil {
		t.Fatalf("P2 JoinRoom failed: %v", err)
	}
	if _, err := svc.JoinRoom(ctx, roomID, p3, ""); err != nil {
		t.Fatalf("P3 JoinRoom failed: %v", err)
	}

	// Non-leader cannot start
	if _, err := svc.StartDoppel(ctx, roomID, p2); !errors.Is(err, casino.ErrNotLeader) {
		t.Errorf("expected ErrNotLeader, got %v", err)
	}

	// 3. P1 (leader) starts the game
	startedDetail, err := svc.StartDoppel(ctx, roomID, p1)
	if err != nil {
		t.Fatalf("StartDoppel failed: %v", err)
	}
	if startedDetail.Room.Round != 1 || startedDetail.Room.Status != casino.RoomStatusInProgress {
		t.Fatalf("unexpected room state: round=%d status=%s", startedDetail.Room.Round, startedDetail.Room.Status)
	}
	if startedDetail.Room.StartingPlayerCount != 3 || startedDetail.Room.CurrentBet != 20 {
		t.Fatalf("expected StartingPlayerCount=3 and CurrentBet=20, got %+v", startedDetail.Room)
	}

	// 4. P1 chooses mark index 0 ("★"). Coins deducted: 20, Pot = 20.
	if _, err := svc.PlayDoppelAction(ctx, roomID, p1, 0); err != nil {
		t.Fatalf("P1 action failed: %v", err)
	}
	p1Acc, _ := casinoRepo.GetAccount(ctx, p1)
	if p1Acc.Coins != 480 {
		t.Errorf("expected P1 coins 480 after initial mark select, got %d", p1Acc.Coins)
	}

	// Masking check: P1 sees own mark "★", other members see "？" and a hidden action
	p2View, _ := casino.RoomSnapshotForTest(svc, ctx, roomID, p2)
	for _, m := range p2View.Members {
		if m.CharacterID == p1 {
			if m.CardDisplay != "？" || m.Card != -1 {
				t.Errorf("P2 should see P1 card masked as '？', got %s (%d)", m.CardDisplay, m.Card)
			}
			if m.Action != casino.MemberHidden {
				t.Errorf("P2 should see P1 action hidden, got %s", m.Action)
			}
		}
	}

	// P1 changes mark to index 2 ("◆"): Changing mark does NOT deduct coins again! (party2/lib/casino_doppel.cgi:46-53)
	if _, err := svc.PlayDoppelAction(ctx, roomID, p1, 2); err != nil {
		t.Fatalf("P1 change mark failed: %v", err)
	}
	p1Acc, _ = casinoRepo.GetAccount(ctx, p1)
	if p1Acc.Coins != 480 {
		t.Errorf("expected P1 coins to remain 480 on card change, got %d", p1Acc.Coins)
	}

	// 5. P2 chooses mark index 2 ("◆"): matches leader's mark!
	if _, err := svc.PlayDoppelAction(ctx, roomID, p2, 2); err != nil {
		t.Fatalf("P2 action failed: %v", err)
	}

	// 6. P3 chooses mark index 1 ("●"): does NOT match leader's mark.
	// All 3 participants have now chosen a mark -> Showdown triggers!
	finalDetail, err := svc.PlayDoppelAction(ctx, roomID, p3, 1)
	if err != nil {
		t.Fatalf("P3 action failed: %v", err)
	}

	// 7. Verify Showdown Outcome:
	// Pot = 20 * 3 = 60 coins.
	// Leader P1 chose "◆". Matching child: P2 ("◆").
	// P2 wins entire 60 coin pot!
	// Leadership transfers to P2!
	if finalDetail.Room.Round != 0 {
		t.Errorf("expected round reset to 0, got %d", finalDetail.Room.Round)
	}
	if finalDetail.Room.StartingPlayerCount != 0 || finalDetail.Room.CurrentBet != 20 {
		t.Errorf("expected StartingPlayerCount=0 and CurrentBet=20 after showdown, got %+v", finalDetail.Room)
	}
	if !slices.Equal(finalDetail.Room.WinnerCharacterIDs, []string{p2}) {
		t.Errorf("expected winner P2, got %v", finalDetail.Room.WinnerCharacterIDs)
	}
	if finalDetail.Room.LeaderCharacterID != p2 {
		t.Errorf("expected new leader P2, got %s", finalDetail.Room.LeaderCharacterID)
	}
	for _, member := range finalDetail.Members {
		if member.Action != casino.MemberWaiting {
			t.Errorf("%s action = %q, want waiting", member.CharacterID, member.Action)
		}
	}
	for actor, want := range map[string]int{p1: 0, p2: 1, p3: 0} {
		if got := charRepo.chars[actor].CasinoWins; got != want {
			t.Errorf("%s wins = %d, want %d", actor, got, want)
		}
	}

	p2Acc, _ := casinoRepo.GetAccount(ctx, p2)
	p3Acc, _ := casinoRepo.GetAccount(ctx, p3)

	// P2: 500 - 20 + 60 = 540 coins!
	if p2Acc.Coins != 540 {
		t.Errorf("P2 coins = %d, want 540", p2Acc.Coins)
	}
	// P3: 500 - 20 = 480 coins
	if p3Acc.Coins != 480 {
		t.Errorf("P3 coins = %d, want 480", p3Acc.Coins)
	}
}

func TestMultiplayerDoppel_ParentWins_LeaderKept(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	casinoRepo := newMockPrizeCasinoRepo()
	roomRepo := newMockMemoryRoomRepo()

	charRepo := &inMemoryCharRepo{chars: make(map[string]corecharacter.Character)}
	svc, err := casino.NewService(casinoRepo, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(roomRepo), casino.WithCharacterRepository(charRepo))
	if err != nil {
		t.Fatal(err)
	}

	p1 := "dp-lead"
	p2 := "dp-c1"
	p3 := "dp-c2"
	for _, actor := range []string{p1, p2, p3} {
		charRepo.chars[actor] = corecharacter.Character{ID: actor}
	}

	casinoRepo.accounts[p1] = casino.Account{CharacterID: p1, Coins: 100}
	casinoRepo.accounts[p2] = casino.Account{CharacterID: p2, Coins: 100}
	casinoRepo.accounts[p3] = casino.Account{CharacterID: p3, Coins: 100}

	detail, _ := svc.CreateRoom(ctx, p1, casino.CreateRoomRequest{
		Name:       "ParentWinLobby",
		GameType:   casino.GameTypeDoppel,
		Speed:      casino.SpeedFast,
		MaxPlayers: 3,
		Rate:       10,
	})
	roomID := detail.Room.ID
	_, _ = svc.JoinRoom(ctx, roomID, p2, "")
	_, _ = svc.JoinRoom(ctx, roomID, p3, "")
	_, _ = svc.StartDoppel(ctx, roomID, p1)

	// P1 chooses "★" (0)
	_, _ = svc.PlayDoppelAction(ctx, roomID, p1, 0)
	// P2 chooses "●" (1)
	_, _ = svc.PlayDoppelAction(ctx, roomID, p2, 1)
	// P3 chooses "◆" (2) -> Showdown triggers!
	res, err := svc.PlayDoppelAction(ctx, roomID, p3, 2)
	if err != nil {
		t.Fatalf("P3 action failed: %v", err)
	}

	// No children matched leader's mark (0)
	// Leader P1 wins entire pot (30 coins)! Leader remains P1.
	if !slices.Equal(res.Room.WinnerCharacterIDs, []string{p1}) {
		t.Errorf("expected leader P1 to win, got %v", res.Room.WinnerCharacterIDs)
	}
	if res.Room.LeaderCharacterID != p1 {
		t.Errorf("expected leader to remain P1, got %s", res.Room.LeaderCharacterID)
	}

	p1Acc, _ := casinoRepo.GetAccount(ctx, p1)
	// P1: 100 - 10 + 30 = 120 coins!
	if p1Acc.Coins != 120 {
		t.Errorf("P1 coins = %d, want 120", p1Acc.Coins)
	}
	if got := charRepo.chars[p1].CasinoWins; got != 0 {
		t.Errorf("parent wins = %d, want 0", got)
	}
}

func TestMultiplayerDoppel_MarkOutOfRange(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	casinoRepo := newMockPrizeCasinoRepo()
	roomRepo := newMockMemoryRoomRepo()

	p1 := "dp-v1"
	p2 := "dp-v2"
	charRepo := newInMemoryCharRepo(p1, p2)
	svc, err := casino.NewService(casinoRepo, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(roomRepo), casino.WithCharacterRepository(charRepo))
	if err != nil {
		t.Fatal(err)
	}

	casinoRepo.accounts[p1] = casino.Account{CharacterID: p1, Coins: 100}
	casinoRepo.accounts[p2] = casino.Account{CharacterID: p2, Coins: 100}

	detail, _ := svc.CreateRoom(ctx, p1, casino.CreateRoomRequest{
		Name:       "RangeCheckLobby",
		GameType:   casino.GameTypeDoppel,
		Speed:      casino.SpeedFast,
		MaxPlayers: 2,
		Rate:       10,
	})
	roomID := detail.Room.ID
	_, _ = svc.JoinRoom(ctx, roomID, p2, "")
	started, err := svc.StartDoppel(ctx, roomID, p1)
	if err != nil {
		t.Fatal(err)
	}
	if started.Room.StartingPlayerCount != 2 || started.Room.CurrentBet != 10 {
		t.Fatalf("expected StartingPlayerCount=2 and CurrentBet=10, got %+v", started.Room)
	}

	// For party of 2, available marks are 0..min(2, 7) = 0..2 (indices 0, 1, 2)
	// Choosing index 3 should return ErrInvalidDoppelMarkIndex
	_, err = svc.PlayDoppelAction(ctx, roomID, p1, 3)
	if !errors.Is(err, casino.ErrInvalidDoppelMarkIndex) {
		t.Errorf("expected ErrInvalidDoppelMarkIndex, got %v", err)
	}
}

func TestMultiplayerDoppel_EightPlayersCapAndMissingCountFailClosed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	casinoRepo := newMockPrizeCasinoRepo()
	roomRepo := newMockMemoryRoomRepo()
	charRepo := &inMemoryCharRepo{chars: make(map[string]corecharacter.Character)}

	svc, err := casino.NewService(casinoRepo, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(roomRepo), casino.WithCharacterRepository(charRepo))
	if err != nil {
		t.Fatal(err)
	}

	players := []string{"dp8-1", "dp8-2", "dp8-3", "dp8-4", "dp8-5", "dp8-6", "dp8-7", "dp8-8"}
	for _, p := range players {
		charRepo.chars[p] = corecharacter.Character{ID: p, PlayerID: "owner-" + p}
		casinoRepo.accounts[p] = casino.Account{CharacterID: p, Coins: 100}
	}

	detail, err := svc.CreateRoom(ctx, players[0], casino.CreateRoomRequest{
		Name:       "EightPlayerDoppel",
		GameType:   casino.GameTypeDoppel,
		Speed:      casino.SpeedFast,
		MaxPlayers: 8,
		Rate:       10,
	})
	if err != nil {
		t.Fatal(err)
	}
	roomID := detail.Room.ID
	for _, p := range players[1:] {
		if _, err := svc.JoinRoom(ctx, roomID, p, ""); err != nil {
			t.Fatal(err)
		}
	}
	started, err := svc.StartDoppel(ctx, roomID, players[0])
	if err != nil {
		t.Fatal(err)
	}
	if started.Room.StartingPlayerCount != 8 || started.Room.CurrentBet != 10 {
		t.Fatalf("expected StartingPlayerCount=8 and CurrentBet=10, got %+v", started.Room)
	}

	view, err := svc.GetRoomView(ctx, roomID, "owner-dp8-1", players[0])
	if err != nil {
		t.Fatal(err)
	}
	controls, err := view.Controls(players[0], 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(controls.Actions) != len(casino.AuthenticDoppelMarks) {
		t.Fatalf("expected 8 marks in controls, got %d (%v)", len(controls.Actions), controls.Actions)
	}
	if _, err := svc.PlayDoppelAction(ctx, roomID, players[0], 8); !errors.Is(err, casino.ErrInvalidDoppelMarkIndex) {
		t.Fatalf("expected ErrInvalidDoppelMarkIndex for mark 8, got %v", err)
	}
	if _, err := svc.PlayDoppelAction(ctx, roomID, players[0], 7); err != nil {
		t.Fatalf("expected mark 7 to be accepted, got %v", err)
	}

	// Zero StartingPlayerCount on an in-progress room fails closed even when CurrentBet is populated.
	room, err := roomRepo.GetRoom(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	room.StartingPlayerCount = 0
	if err := roomRepo.UpdateRoom(ctx, *room); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PlayDoppelAction(ctx, roomID, players[1], 0); !errors.Is(err, casino.ErrInvalidDoppelMarkIndex) {
		t.Fatalf("expected ErrInvalidDoppelMarkIndex when StartingPlayerCount is 0, got %v", err)
	}
}
