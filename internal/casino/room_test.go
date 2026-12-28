package casino_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/casino"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/testutil/casinotest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func newMockMemoryRoomRepo() *casinotest.MemoryRoomRepository {
	return casinotest.NewMemoryRoomRepository()
}

func TestCasinoRoomLobby(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	casinoRepo := newMockPrizeCasinoRepo()
	roomRepo := casinotest.NewMemoryRoomRepository()
	charRepo := newInMemoryCharRepo("char-leader", "char-50-runes", "char-nfc", "char-nfc-2", "char-poor", "char-p2", "char-spec")

	svc, err := casino.NewService(casinoRepo, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithDepartureRepository(casinotest.NewMemoryDepartureRepository()), casino.WithRoomRepository(roomRepo), casino.WithCharacterRepository(charRepo))
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	charLeader := "char-leader"
	casinoRepo.accounts[charLeader] = casino.Account{CharacterID: charLeader, Coins: 500}

	// 1. Create room validation errors
	t.Run("Room Name Validation", func(t *testing.T) {
		invalidNames := []string{
			"",
			"   ",
			"  Poker  ",
			" Poker",
			"Poker ",
			"Bad Room Name",
			"Bad\tRoom",
			"カジノ　部屋",
			"　Poker",
			"Poker　",
			"room\u00A0name",
			strings.Repeat("あ", 51),
			"room,1",
			"room;1",
			`room"1`,
			"room'1",
			"room&1",
			"room<1>",
			`room\1`,
			"room/1",
			"room@1",
			"＠カジノ",
			"room\x001",
			"room\u200B1",
			"room\u202E1",
			"Z\u20D0\u20D1\u20D2",
		}
		for _, name := range invalidNames {
			_, err := svc.CreateRoom(ctx, charLeader, casino.CreateRoomRequest{
				Name:       name,
				GameType:   casino.GameTypeIndian,
				Speed:      casino.SpeedNormal,
				MaxPlayers: 4,
				Rate:       10,
			})
			if !errors.Is(err, casino.ErrInvalidRoomName) {
				t.Errorf("CreateRoom(%q) = %v, want ErrInvalidRoomName", name, err)
			}
		}

		longNameLeader := "char-50-runes"
		casinoRepo.accounts[longNameLeader] = casino.Account{CharacterID: longNameLeader, Coins: 500}
		if _, err := svc.CreateRoom(ctx, longNameLeader, casino.CreateRoomRequest{
			Name:       strings.Repeat("あ", 50),
			GameType:   casino.GameTypeIndian,
			Speed:      casino.SpeedNormal,
			MaxPlayers: 4,
			Rate:       10,
		}); err != nil {
			t.Errorf("CreateRoom(50 runes) = %v, want nil", err)
		}
	})

	t.Run("Create Room NFC Normalization and Duplicate Check", func(t *testing.T) {
		nfcLeader := "char-nfc"
		casinoRepo.accounts[nfcLeader] = casino.Account{CharacterID: nfcLeader, Coins: 500}
		detail, err := svc.CreateRoom(ctx, nfcLeader, casino.CreateRoomRequest{
			Name:       "か\u3099",
			GameType:   casino.GameTypeIndian,
			Speed:      casino.SpeedNormal,
			MaxPlayers: 4,
			Rate:       10,
		})
		if err != nil {
			t.Fatalf("CreateRoom NFC error: %v", err)
		}
		if detail.Room.Name != "が" {
			t.Errorf("expected NFC-normalized room name %q, got %q", "が", detail.Room.Name)
		}
		nfcLeader2 := "char-nfc-2"
		casinoRepo.accounts[nfcLeader2] = casino.Account{CharacterID: nfcLeader2, Coins: 500}
		if _, err := svc.CreateRoom(ctx, nfcLeader2, casino.CreateRoomRequest{
			Name:       "が",
			GameType:   casino.GameTypeIndian,
			Speed:      casino.SpeedNormal,
			MaxPlayers: 4,
			Rate:       10,
		}); !errors.Is(err, casino.ErrRoomNameTaken) {
			t.Errorf("expected ErrRoomNameTaken for NFC duplicate, got %v", err)
		}
	})

	t.Run("Insufficient Coins for Creator (needs rate * 5)", func(t *testing.T) {
		casinoRepo.accounts["char-poor"] = casino.Account{CharacterID: "char-poor", Coins: 40}
		_, err := svc.CreateRoom(ctx, "char-poor", casino.CreateRoomRequest{
			Name:       "PoorRoom",
			GameType:   casino.GameTypeIndian,
			Speed:      casino.SpeedNormal,
			MaxPlayers: 4,
			Rate:       10, // needs 50 coins
		})
		if !errors.Is(err, casino.ErrInsufficientCoinsForRate) {
			t.Errorf("expected ErrInsufficientCoinsForRate, got %v", err)
		}
	})

	// 2. Successful creation
	var createdRoomID string
	t.Run("Create Room Success", func(t *testing.T) {
		detail, err := svc.CreateRoom(ctx, charLeader, casino.CreateRoomRequest{
			Name:            "PokerBattle",
			GameType:        casino.GameTypeIndian,
			Speed:           casino.SpeedNormal,
			MaxPlayers:      4,
			Rate:            10,
			Password:        "secret",
			AllowSpectators: true,
		})
		if err != nil {
			t.Fatalf("CreateRoom error: %v", err)
		}
		if detail.Room.LeaderCharacterID != charLeader {
			t.Errorf("expected leader %s, got %s", charLeader, detail.Room.LeaderCharacterID)
		}
		if len(detail.Members) != 1 || detail.Members[0].CharacterID != charLeader {
			t.Errorf("expected leader in members list, got %+v", detail.Members)
		}
		createdRoomID = detail.Room.ID
	})

	// 3. Duplicate name
	t.Run("Duplicate Room Name Rejection", func(t *testing.T) {
		_, err := svc.CreateRoom(ctx, charLeader, casino.CreateRoomRequest{
			Name:       "PokerBattle",
			GameType:   casino.GameTypeIndian,
			Speed:      casino.SpeedNormal,
			MaxPlayers: 4,
			Rate:       10,
		})
		if !errors.Is(err, casino.ErrRoomNameTaken) {
			t.Errorf("expected ErrRoomNameTaken, got %v", err)
		}
	})

	// 4. Join room
	charP2 := "char-p2"
	casinoRepo.accounts[charP2] = casino.Account{CharacterID: charP2, Coins: 100}

	t.Run("Join Room with Wrong Password", func(t *testing.T) {
		_, err := svc.JoinRoom(ctx, createdRoomID, charP2, "wrong_pass")
		if !errors.Is(err, casino.ErrInvalidPassword) {
			t.Errorf("expected ErrInvalidPassword, got %v", err)
		}
	})

	t.Run("Join Room Exhausted Character Rejected", func(t *testing.T) {
		charRepo.chars[charP2] = corecharacter.Character{ID: charP2, Name: charP2, Tired: 100}
		_, err := svc.JoinRoom(ctx, createdRoomID, charP2, "secret")
		if !errors.Is(err, casino.ErrCharacterExhausted) {
			t.Errorf("expected ErrCharacterExhausted, got %v", err)
		}
		charRepo.chars[charP2] = corecharacter.Character{ID: charP2, Name: charP2, Tired: 50}
	})

	t.Run("Join Room Success", func(t *testing.T) {
		detail, err := svc.JoinRoom(ctx, createdRoomID, charP2, "secret")
		if err != nil {
			t.Fatalf("JoinRoom error: %v", err)
		}
		if len(detail.Members) != 2 {
			t.Errorf("expected 2 members, got %d", len(detail.Members))
		}
	})

	t.Run("Cannot Join Twice", func(t *testing.T) {
		_, err := svc.JoinRoom(ctx, createdRoomID, charP2, "secret")
		if !errors.Is(err, casino.ErrAlreadyInRoom) {
			t.Errorf("expected ErrAlreadyInRoom, got %v", err)
		}
	})

	// 5. Spectating
	charSpectator := "char-spec"
	t.Run("Spectate Room", func(t *testing.T) {
		detail, err := svc.SpectateRoom(ctx, createdRoomID, charSpectator, "secret")
		if err != nil {
			t.Fatalf("SpectateRoom error: %v", err)
		}
		found := false
		for _, m := range detail.Members {
			if m.CharacterID == charSpectator && m.IsSpectator {
				found = true
			}
		}
		if !found {
			t.Errorf("expected spectator member in list, got %+v", detail.Members)
		}
	})

	// 6. Kick
	t.Run("Non-leader cannot kick", func(t *testing.T) {
		err := svc.KickMember(ctx, createdRoomID, charP2, charSpectator)
		if !errors.Is(err, casino.ErrNotLeader) {
			t.Errorf("expected ErrNotLeader, got %v", err)
		}
	})

	t.Run("Leader cannot kick self", func(t *testing.T) {
		err := svc.KickMember(ctx, createdRoomID, charLeader, charLeader)
		if !errors.Is(err, casino.ErrCannotKickSelf) {
			t.Errorf("expected ErrCannotKickSelf, got %v", err)
		}
	})

	t.Run("Leader kicks member", func(t *testing.T) {
		err := svc.KickMember(ctx, createdRoomID, charLeader, charSpectator)
		if err != nil {
			t.Fatalf("KickMember error: %v", err)
		}
		m, err := roomRepo.GetMember(ctx, createdRoomID, charSpectator)
		if err == nil && m != nil {
			t.Errorf("expected kicked member to be gone")
		}
	})

	// 7. Leave room and leader transfer
	t.Run("Leader leaves room -> transfers leader", func(t *testing.T) {
		_, err := svc.LeaveRoom(ctx, createdRoomID, charLeader)
		if err != nil {
			t.Fatalf("LeaveRoom error: %v", err)
		}
		r, err := roomRepo.GetRoom(ctx, createdRoomID)
		if err != nil {
			t.Fatalf("GetRoom error: %v", err)
		}
		if r.LeaderCharacterID != charP2 {
			t.Errorf("expected leader to transfer to charP2, got %s", r.LeaderCharacterID)
		}
	})

	t.Run("Last member leaves room -> disbands room", func(t *testing.T) {
		_, err := svc.LeaveRoom(ctx, createdRoomID, charP2)
		if err != nil {
			t.Fatalf("LeaveRoom error: %v", err)
		}
		r, err := roomRepo.GetRoom(ctx, createdRoomID)
		if err != nil {
			t.Fatalf("GetRoom error: %v", err)
		}
		if r.Status != casino.RoomStatusDisbanded {
			t.Errorf("expected status disbanded, got %s", r.Status)
		}
	})
}

func TestRoom_UnifiedStartAndActionDispatch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	casinoRepo := newMockPrizeCasinoRepo()
	roomRepo := newMockMemoryRoomRepo()

	p1 := "u-p1"
	p2 := "u-p2"
	svc, err := casino.NewService(casinoRepo, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(roomRepo), casino.WithCharacterRepository(newInMemoryCharRepo(p1, p2)))
	if err != nil {
		t.Fatal(err)
	}

	casinoRepo.accounts[p1] = casino.Account{CharacterID: p1, Coins: 500}
	casinoRepo.accounts[p2] = casino.Account{CharacterID: p2, Coins: 500}

	// 1. High-Low via unified StartGame & PlayRoomAction
	hlRoom, _ := svc.CreateRoom(ctx, p1, casino.CreateRoomRequest{
		Name:       "UnifiedHL",
		GameType:   casino.GameTypeHighLow,
		Speed:      casino.SpeedFast,
		MaxPlayers: 2,
		Rate:       10,
	})
	_, _ = svc.JoinRoom(ctx, hlRoom.Room.ID, p2, "")

	startedHL, err := svc.StartGame(ctx, hlRoom.Room.ID, p1)
	if err != nil {
		t.Fatalf("StartGame(HL) failed: %v", err)
	}
	if startedHL.Room.Round != 1 {
		t.Errorf("expected round 1, got %d", startedHL.Room.Round)
	}

	_, err = svc.PlayRoomAction(ctx, hlRoom.Room.ID, p1, "high")
	if err != nil {
		t.Fatalf("PlayRoomAction(HL high) failed: %v", err)
	}
	if err := roomRepo.DeleteRoom(ctx, hlRoom.Room.ID); err != nil {
		t.Fatalf("DeleteRoom(HL) failed: %v", err)
	}

	// 2. Doppel via unified StartGame & PlayRoomAction
	dpRoom, _ := svc.CreateRoom(ctx, p1, casino.CreateRoomRequest{
		Name:       "UnifiedDP",
		GameType:   casino.GameTypeDoppel,
		Speed:      casino.SpeedFast,
		MaxPlayers: 2,
		Rate:       20,
	})
	_, _ = svc.JoinRoom(ctx, dpRoom.Room.ID, p2, "")

	startedDP, err := svc.StartGame(ctx, dpRoom.Room.ID, p1)
	if err != nil {
		t.Fatalf("StartGame(DP) failed: %v", err)
	}
	if startedDP.Room.Round != 1 {
		t.Errorf("expected round 1, got %d", startedDP.Room.Round)
	}

	_, err = svc.PlayRoomAction(ctx, dpRoom.Room.ID, p1, "★")
	if err != nil {
		t.Fatalf("PlayRoomAction(DP mark) failed: %v", err)
	}
}

func TestRoom_LeaveRoomFatigue(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	casinoRepo := newMockPrizeCasinoRepo()
	roomRepo := casinotest.NewMemoryRoomRepository()
	charRepo := &inMemoryCharRepo{chars: make(map[string]corecharacter.Character)}

	p1 := "part-1"
	p2 := "part-2"
	spec := "spec-1"

	charRepo.chars[p1] = corecharacter.Character{ID: p1, Name: "P1", Tired: 10}
	charRepo.chars[p2] = corecharacter.Character{ID: p2, Name: "P2", Tired: 20}
	charRepo.chars[spec] = corecharacter.Character{ID: spec, Name: "Spec", Tired: 0}

	casinoRepo.accounts[p1] = casino.Account{CharacterID: p1, Coins: 500}
	casinoRepo.accounts[p2] = casino.Account{CharacterID: p2, Coins: 500}
	casinoRepo.accounts[spec] = casino.Account{CharacterID: spec, Coins: 500}

	svc, err := casino.NewService(
		casinoRepo, casinotest.WithStubs(),
		casino.WithTransactionProvider(txtest.Passthrough{}),
		casino.WithDepartureRepository(casinotest.NewMemoryDepartureRepository()), casino.WithRoomRepository(roomRepo),
		casino.WithCharacterRepository(charRepo),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	detail, err := svc.CreateRoom(ctx, p1, casino.CreateRoomRequest{
		Name:            "FatigueRoom",
		GameType:        casino.GameTypeIndian,
		Speed:           casino.SpeedFast,
		MaxPlayers:      4,
		Rate:            10,
		AllowSpectators: true,
	})
	if err != nil {
		t.Fatalf("CreateRoom failed: %v", err)
	}
	roomID := detail.Room.ID

	// P2 joins as participant
	if _, err := svc.JoinRoom(ctx, roomID, p2, ""); err != nil {
		t.Fatalf("P2 JoinRoom failed: %v", err)
	}

	// Spectator joins as spectator
	if _, err := svc.SpectateRoom(ctx, roomID, spec, ""); err != nil {
		t.Fatalf("Spec SpectateRoom failed: %v", err)
	}

	// Start game
	if _, err := svc.StartGame(ctx, roomID, p1); err != nil {
		t.Fatalf("StartGame failed: %v", err)
	}

	// 1. Spectator leaves active room -> fatigue must remain unchanged
	if _, err := svc.LeaveRoom(ctx, roomID, spec); err != nil {
		t.Fatalf("Spec LeaveRoom failed: %v", err)
	}
	specChar, _ := charRepo.FindByID(ctx, spec)
	if specChar.Tired != 0 {
		t.Errorf("expected spectator Tired=0, got %d", specChar.Tired)
	}

	// 2. Participant P2 leaves active room -> fatigue must increment by 1
	if _, err := svc.LeaveRoom(ctx, roomID, p2); err != nil {
		t.Fatalf("P2 LeaveRoom failed: %v", err)
	}
	p2Char, _ := charRepo.FindByID(ctx, p2)
	if p2Char.Tired != 21 {
		t.Errorf("expected participant P2 Tired=21, got %d", p2Char.Tired)
	}
}

func TestRoom_ShowdownIncrementsCasinoWins(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("Indian Poker showdown increments winner CasinoWins", func(t *testing.T) {
		casinoRepo := newMockPrizeCasinoRepo()
		roomRepo := casinotest.NewMemoryRoomRepository()
		charRepo := &inMemoryCharRepo{chars: make(map[string]corecharacter.Character)}

		p1 := "ip-p1"
		p2 := "ip-p2"
		charRepo.chars[p1] = corecharacter.Character{ID: p1, Name: "P1", CasinoWins: 0}
		charRepo.chars[p2] = corecharacter.Character{ID: p2, Name: "P2", CasinoWins: 3}
		casinoRepo.accounts[p1] = casino.Account{CharacterID: p1, Coins: 500}
		casinoRepo.accounts[p2] = casino.Account{CharacterID: p2, Coins: 500}

		svc, _ := casino.NewService(casinoRepo, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(roomRepo), casino.WithCharacterRepository(charRepo))
		room, _ := svc.CreateRoom(ctx, p1, casino.CreateRoomRequest{
			Name: "IPWins", GameType: casino.GameTypeIndian, Speed: casino.SpeedFast, MaxPlayers: 2, Rate: 10,
		})
		_, _ = svc.JoinRoom(ctx, room.Room.ID, p2, "")
		_, _ = svc.StartGame(ctx, room.Room.ID, p1)

		// Set cards so P2 wins (P1=2, P2=12)
		m1, _ := roomRepo.GetMember(ctx, room.Room.ID, p1)
		m1.Card = 2
		_ = roomRepo.UpdateMember(ctx, *m1)
		m2, _ := roomRepo.GetMember(ctx, room.Room.ID, p2)
		m2.Card = 12
		_ = roomRepo.UpdateMember(ctx, *m2)

		_, _ = svc.PlayIndianPokerAction(ctx, room.Room.ID, p1, casino.ActionShowdown)
		_, err := svc.PlayIndianPokerAction(ctx, room.Room.ID, p2, casino.ActionShowdown)
		if err != nil {
			t.Fatalf("Showdown failed: %v", err)
		}

		c1, _ := charRepo.FindByID(ctx, p1)
		c2, _ := charRepo.FindByID(ctx, p2)
		if c1.CasinoWins != 0 {
			t.Errorf("expected loser P1 CasinoWins=0, got %d", c1.CasinoWins)
		}
		if c2.CasinoWins != 4 {
			t.Errorf("expected winner P2 CasinoWins=4 (was 3), got %d", c2.CasinoWins)
		}
	})

	t.Run("High & Low showdown increments split winners CasinoWins", func(t *testing.T) {
		casinoRepo := newMockPrizeCasinoRepo()
		roomRepo := casinotest.NewMemoryRoomRepository()
		charRepo := &inMemoryCharRepo{chars: make(map[string]corecharacter.Character)}

		p1 := "hl-p1"
		p2 := "hl-p2"
		p3 := "hl-p3"
		charRepo.chars[p1] = corecharacter.Character{ID: p1, Name: "P1", CasinoWins: 0}
		charRepo.chars[p2] = corecharacter.Character{ID: p2, Name: "P2", CasinoWins: 5}
		charRepo.chars[p3] = corecharacter.Character{ID: p3, Name: "P3", CasinoWins: 2}
		casinoRepo.accounts[p1] = casino.Account{CharacterID: p1, Coins: 500}
		casinoRepo.accounts[p2] = casino.Account{CharacterID: p2, Coins: 500}
		casinoRepo.accounts[p3] = casino.Account{CharacterID: p3, Coins: 500}

		svc, _ := casino.NewService(casinoRepo, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(roomRepo), casino.WithCharacterRepository(charRepo))
		room, _ := svc.CreateRoom(ctx, p1, casino.CreateRoomRequest{
			Name: "HLWins", GameType: casino.GameTypeHighLow, Speed: casino.SpeedFast, MaxPlayers: 3, Rate: 10,
		})
		_, _ = svc.JoinRoom(ctx, room.Room.ID, p2, "")
		_, _ = svc.JoinRoom(ctx, room.Room.ID, p3, "")
		_, _ = svc.StartGame(ctx, room.Room.ID, p1)

		// P1 gets high card 12, P2 gets low card 0, P3 gets middle card 5
		m1, _ := roomRepo.GetMember(ctx, room.Room.ID, p1)
		m1.Card = 12
		_ = roomRepo.UpdateMember(ctx, *m1)
		m2, _ := roomRepo.GetMember(ctx, room.Room.ID, p2)
		m2.Card = 0
		_ = roomRepo.UpdateMember(ctx, *m2)
		m3, _ := roomRepo.GetMember(ctx, room.Room.ID, p3)
		m3.Card = 5
		_ = roomRepo.UpdateMember(ctx, *m3)

		_, _ = svc.PlayHighLowAction(ctx, room.Room.ID, p1, casino.HighLowActionHigh)
		_, _ = svc.PlayHighLowAction(ctx, room.Room.ID, p2, casino.HighLowActionLow)
		_, err := svc.PlayHighLowAction(ctx, room.Room.ID, p3, casino.HighLowActionFold)
		if err != nil {
			t.Fatalf("PlayHighLowAction failed: %v", err)
		}

		c1, _ := charRepo.FindByID(ctx, p1)
		c2, _ := charRepo.FindByID(ctx, p2)
		c3, _ := charRepo.FindByID(ctx, p3)
		if c1.CasinoWins != 1 {
			t.Errorf("expected high winner P1 CasinoWins=1, got %d", c1.CasinoWins)
		}
		if c2.CasinoWins != 6 {
			t.Errorf("expected low winner P2 CasinoWins=6 (was 5), got %d", c2.CasinoWins)
		}
		if c3.CasinoWins != 2 {
			t.Errorf("expected folded P3 CasinoWins=2, got %d", c3.CasinoWins)
		}
	})

	t.Run("Doppelganger showdown increments winner CasinoWins", func(t *testing.T) {
		casinoRepo := newMockPrizeCasinoRepo()
		roomRepo := casinotest.NewMemoryRoomRepository()
		charRepo := &inMemoryCharRepo{chars: make(map[string]corecharacter.Character)}

		leader := "dp-leader"
		child := "dp-child"
		charRepo.chars[leader] = corecharacter.Character{ID: leader, Name: "Leader", CasinoWins: 1}
		charRepo.chars[child] = corecharacter.Character{ID: child, Name: "Child", CasinoWins: 0}
		casinoRepo.accounts[leader] = casino.Account{CharacterID: leader, Coins: 500}
		casinoRepo.accounts[child] = casino.Account{CharacterID: child, Coins: 500}

		svc, _ := casino.NewService(casinoRepo, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(roomRepo), casino.WithCharacterRepository(charRepo))
		room, _ := svc.CreateRoom(ctx, leader, casino.CreateRoomRequest{
			Name: "DPWins", GameType: casino.GameTypeDoppel, Speed: casino.SpeedFast, MaxPlayers: 2, Rate: 10,
		})
		_, _ = svc.JoinRoom(ctx, room.Room.ID, child, "")
		_, _ = svc.StartGame(ctx, room.Room.ID, leader)

		// Leader chooses mark 0, child chooses mark 0 -> Child matches and wins!
		_, _ = svc.PlayDoppelAction(ctx, room.Room.ID, leader, 0)
		_, err := svc.PlayDoppelAction(ctx, room.Room.ID, child, 0)
		if err != nil {
			t.Fatalf("PlayDoppelAction failed: %v", err)
		}

		cLeader, _ := charRepo.FindByID(ctx, leader)
		cChild, _ := charRepo.FindByID(ctx, child)
		if cLeader.CasinoWins != 1 {
			t.Errorf("expected losing leader CasinoWins=1, got %d", cLeader.CasinoWins)
		}
		if cChild.CasinoWins != 1 {
			t.Errorf("expected winning child CasinoWins=1, got %d", cChild.CasinoWins)
		}
	})
}

func TestCasinoKickPublishesRowsOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	casinoRepo := newMockPrizeCasinoRepo()
	roomRepo := casinotest.NewMemoryRoomRepository()
	charRepo := &inMemoryCharRepo{chars: map[string]corecharacter.Character{
		"leader": {ID: "leader", Name: "Alice"},
		"peer":   {ID: "peer", Name: "Bob"},
	}}
	casinoRepo.accounts["leader"] = casino.Account{CharacterID: "leader", Coins: 500}
	casinoRepo.accounts["peer"] = casino.Account{CharacterID: "peer", Coins: 500}

	var kicks []placelog.Kick
	svc, err := casino.NewService(
		casinoRepo, casinotest.WithStubs(),
		casino.WithKickLog(func(_ context.Context, k placelog.Kick) { kicks = append(kicks, k) }),
		casino.WithTransactionProvider(txtest.Passthrough{}),
		casino.WithDepartureRepository(casinotest.NewMemoryDepartureRepository()),
		casino.WithRoomRepository(roomRepo),
		casino.WithCharacterRepository(charRepo),
	)
	if err != nil {
		t.Fatal(err)
	}
	room, err := svc.CreateRoom(ctx, "leader", casino.CreateRoomRequest{
		Name: "CasinoHall", GameType: casino.GameTypeIndian, Speed: casino.SpeedNormal, MaxPlayers: 4, Rate: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.JoinRoom(ctx, room.Room.ID, "peer", ""); err != nil {
		t.Fatal(err)
	}

	// The replay succeeds and publishes nothing more.
	for range 2 {
		if err := svc.KickMember(ctx, room.Room.ID, "leader", "peer"); err != nil {
			t.Fatalf("KickMember: %v", err)
		}
	}
	if len(kicks) != 1 || kicks[0].OccurredAt.IsZero() {
		t.Fatalf("kicks = %+v, want one dated kick", kicks)
	}
	kicks[0].OccurredAt = time.Time{}
	if want := (placelog.Kick{Lobby: placelog.CasinoLobbyPlace, Room: placelog.Place{Kind: placelog.KindCasinoRoom, ID: room.Room.ID}, RoomName: "CasinoHall",
		LeaderID: "leader", LeaderName: "Alice", TargetID: "peer", TargetName: "Bob"}); kicks[0] != want {
		t.Fatalf("kick = %+v, want %+v", kicks[0], want)
	}
}

func TestCasino_PasswordVerifierContract(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	casinoRepo := newMockPrizeCasinoRepo()
	roomRepo := casinotest.NewMemoryRoomRepository()
	casinoRepo.accounts["leader"] = casino.Account{CharacterID: "leader", Coins: 500}
	casinoRepo.accounts["joiner"] = casino.Account{CharacterID: "joiner", Coins: 500}

	svc, err := casino.NewService(casinoRepo, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithDepartureRepository(casinotest.NewMemoryDepartureRepository()), casino.WithRoomRepository(roomRepo), casino.WithCharacterRepository(newInMemoryCharRepo("leader", "joiner", "spectator", "outsider", "outsider-spec")))
	if err != nil {
		t.Fatal(err)
	}

	// Over-length password propagates ErrPasswordTooLong without creating room.
	if _, err := svc.CreateRoom(ctx, "leader", casino.CreateRoomRequest{
		Name: "LongPw", GameType: casino.GameTypeIndian, Speed: casino.SpeedNormal, MaxPlayers: 4, Rate: 10, Password: strings.Repeat("a", 73),
	}); !errors.Is(err, coreplayer.ErrPasswordTooLong) {
		t.Fatalf("CreateRoom(>72 bytes) = %v, want ErrPasswordTooLong", err)
	}
	if list, err := svc.ListRooms(ctx); err != nil || len(list) != 0 {
		t.Fatalf("expected no room created on error, got %+v err=%v", list, err)
	}

	// Protected room keeps whitespace verbatim, stores bcrypt cost 12, and hides verifier in public JSON.
	created, err := svc.CreateRoom(ctx, "leader", casino.CreateRoomRequest{
		Name: "SecretCasino", GameType: casino.GameTypeIndian, Speed: casino.SpeedNormal, MaxPlayers: 4, Rate: 10, Password: " pw ", AllowSpectators: true,
	})
	if err != nil {
		t.Fatalf("CreateRoom(protected): %v", err)
	}
	if !strings.HasPrefix(created.Room.PasswordHash, "$2a$12$") && !strings.HasPrefix(created.Room.PasswordHash, "$2b$12$") {
		t.Fatalf("expected bcrypt cost 12 hash, got %q", created.Room.PasswordHash)
	}
	raw, err := json.Marshal(created)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "password_hash") || strings.Contains(string(raw), created.Room.PasswordHash) {
		t.Fatalf("public JSON exposed verifier: %s", raw)
	}

	for _, bad := range []string{"", "pw", "wrong", strings.Repeat("a", 73)} {
		if _, err := svc.JoinRoom(ctx, created.Room.ID, "joiner", bad); !errors.Is(err, casino.ErrInvalidPassword) {
			t.Fatalf("JoinRoom(%q) = %v, want ErrInvalidPassword", bad, err)
		}
		if _, err := svc.SpectateRoom(ctx, created.Room.ID, "spectator", bad); !errors.Is(err, casino.ErrInvalidPassword) {
			t.Fatalf("SpectateRoom(%q) = %v, want ErrInvalidPassword", bad, err)
		}
	}
	if _, err := svc.SpectateRoom(ctx, created.Room.ID, "spectator", " pw "); err != nil {
		t.Fatalf("SpectateRoom(exact spaced): %v", err)
	}
	if _, err := svc.JoinRoom(ctx, created.Room.ID, "joiner", " pw "); err != nil {
		t.Fatalf("JoinRoom(exact spaced): %v", err)
	}

	// Legacy SHA-256 and HasPassword=true with empty PasswordHash both fail closed.
	for _, brokenHash := range []string{strings.Repeat("a", 64), ""} {
		r := created.Room
		r.HasPassword = true
		r.PasswordHash = brokenHash
		if err := roomRepo.UpdateRoom(ctx, r); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.JoinRoom(ctx, r.ID, "outsider", ""); !errors.Is(err, casino.ErrInvalidPassword) {
			t.Fatalf("JoinRoom(broken hash=%q) = %v, want ErrInvalidPassword", brokenHash, err)
		}
		if _, err := svc.SpectateRoom(ctx, r.ID, "outsider-spec", ""); !errors.Is(err, casino.ErrInvalidPassword) {
			t.Fatalf("SpectateRoom(broken hash=%q) = %v, want ErrInvalidPassword", brokenHash, err)
		}
	}
}

func TestJoinRoom_FatigueGate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	setup := func(t *testing.T) (*casino.Service, *casinotest.MemoryRoomRepository, *inMemoryCharRepo, string) {
		t.Helper()
		accounts := newMockPrizeCasinoRepo()
		rooms := casinotest.NewMemoryRoomRepository()
		chars := newInMemoryCharRepo("leader", "guest")
		accounts.accounts["leader"] = casino.Account{CharacterID: "leader", Coins: 500}
		accounts.accounts["guest"] = casino.Account{CharacterID: "guest", Coins: 500}
		svc, err := casino.NewService(
			accounts, casinotest.WithStubs(),
			casino.WithTransactionProvider(txtest.Passthrough{}),
			casino.WithDepartureRepository(casinotest.NewMemoryDepartureRepository()),
			casino.WithRoomRepository(rooms),
			casino.WithCharacterRepository(chars),
		)
		if err != nil {
			t.Fatal(err)
		}
		room, err := svc.CreateRoom(ctx, "leader", casino.CreateRoomRequest{
			Name: "FatigueTable", GameType: casino.GameTypeIndian, Speed: casino.SpeedNormal, MaxPlayers: 4, Rate: 10, Password: "secret",
		})
		if err != nil {
			t.Fatal(err)
		}
		return svc, rooms, chars, room.Room.ID
	}

	t.Run("rejects exhausted character directly at service boundary", func(t *testing.T) {
		svc, rooms, chars, roomID := setup(t)
		for _, tired := range []int{100, 120} {
			chars.chars["guest"] = corecharacter.Character{ID: "guest", Name: "guest", Tired: tired}
			// Exhaustion takes precedence over wrong password and missing room (party2/lib/casino.cgi:383-407).
			for _, tc := range []struct {
				name, id, pass string
			}{
				{"matching password", roomID, "secret"},
				{"wrong password", roomID, "wrong"},
				{"missing room", "missing-room", ""},
			} {
				if _, err := svc.JoinRoom(ctx, tc.id, "guest", tc.pass); !errors.Is(err, casino.ErrCharacterExhausted) {
					t.Fatalf("tired=%d %s: got %v, want ErrCharacterExhausted", tired, tc.name, err)
				}
			}
		}
		members, err := rooms.ListMembers(ctx, roomID)
		if err != nil || len(members) != 1 {
			t.Fatalf("exhausted guest should not be admitted: members=%+v err=%v", members, err)
		}
	})

	t.Run("reads current fatigue after leave pushes tired to 100", func(t *testing.T) {
		svc, _, chars, roomID := setup(t)
		chars.chars["guest"] = corecharacter.Character{ID: "guest", Name: "guest", Tired: 99}
		if _, err := svc.JoinRoom(ctx, roomID, "guest", "secret"); err != nil {
			t.Fatalf("tired=99 should join: %v", err)
		}
		if _, err := svc.LeaveRoom(ctx, roomID, "guest"); err != nil {
			t.Fatalf("LeaveRoom: %v", err)
		}
		if got, _ := chars.FindByID(ctx, "guest"); got.Tired != 100 {
			t.Fatalf("expected LeaveRoom to raise Tired to 100, got %d", got.Tired)
		}
		if _, err := svc.JoinRoom(ctx, roomID, "guest", "secret"); !errors.Is(err, casino.ErrCharacterExhausted) {
			t.Fatalf("rejoin after reaching tired=100: got %v, want ErrCharacterExhausted", err)
		}
	})

	t.Run("fails closed when character repository or character is missing", func(t *testing.T) {
		svc, rooms, _, roomID := setup(t)
		if _, err := svc.JoinRoom(ctx, roomID, "unknown", "secret"); !errors.Is(err, corecharacter.ErrNotFound) {
			t.Fatalf("unknown character: got %v, want ErrNotFound", err)
		}
		noCharRepoSvc, err := casino.NewService(newMockPrizeCasinoRepo(), casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(rooms))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := noCharRepoSvc.JoinRoom(ctx, roomID, "guest", "secret"); err == nil {
			t.Fatal("expected error when character repository is not configured")
		}
	})
}

type stubFullnessResetter struct {
	calls []string
	err   error
}

func (s *stubFullnessResetter) ResetFullness(_ context.Context, characterID string) error {
	s.calls = append(s.calls, characterID)
	return s.err
}

func TestLeaveRoom_FullnessReset(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	newFixture := func(t *testing.T, resetter casino.FullnessResetter) (*casino.Service, *casinotest.MemoryRoomRepository, *inMemoryCharRepo, string) {
		t.Helper()
		casinoRepo := newMockPrizeCasinoRepo()
		casinoRepo.accounts["leader"] = casino.Account{CharacterID: "leader", Coins: 500}
		casinoRepo.accounts["guest"] = casino.Account{CharacterID: "guest", Coins: 500}
		rooms := casinotest.NewMemoryRoomRepository()
		chars := newInMemoryCharRepo("leader", "guest", "spectator")
		svc, err := casino.NewService(
			casinoRepo, casinotest.WithStubs(),
			casino.WithTransactionProvider(txtest.Passthrough{}),
			casino.WithDepartureRepository(casinotest.NewMemoryDepartureRepository()),
			casino.WithRoomRepository(rooms),
			casino.WithCharacterRepository(chars),
			casino.WithFullnessResetter(resetter),
		)
		if err != nil {
			t.Fatal(err)
		}
		room, err := svc.CreateRoom(ctx, "leader", casino.CreateRoomRequest{
			Name:            "FullnessRoom",
			GameType:        casino.GameTypeIndian,
			Speed:           casino.SpeedNormal,
			MaxPlayers:      4,
			Rate:            10,
			AllowSpectators: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		return svc, rooms, chars, room.Room.ID
	}

	t.Run("active participant departure resets fullness alongside fatigue", func(t *testing.T) {
		resetter := &stubFullnessResetter{}
		svc, _, chars, roomID := newFixture(t, resetter)
		if _, err := svc.JoinRoom(ctx, roomID, "guest", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.LeaveRoom(ctx, roomID, "guest"); err != nil {
			t.Fatalf("LeaveRoom: %v", err)
		}
		if len(resetter.calls) != 1 || resetter.calls[0] != "guest" {
			t.Fatalf("ResetFullness calls = %v, want [guest]", resetter.calls)
		}
		if ch, _ := chars.FindByID(ctx, "guest"); ch.Tired != 1 {
			t.Fatalf("guest tired = %d, want 1", ch.Tired)
		}
	})

	t.Run("spectator departure does not reset fullness or add fatigue", func(t *testing.T) {
		resetter := &stubFullnessResetter{}
		svc, _, chars, roomID := newFixture(t, resetter)
		if _, err := svc.SpectateRoom(ctx, roomID, "spectator", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.LeaveRoom(ctx, roomID, "spectator"); err != nil {
			t.Fatalf("LeaveRoom spectator: %v", err)
		}
		if len(resetter.calls) != 0 {
			t.Fatalf("ResetFullness calls = %v, want none", resetter.calls)
		}
		if ch, _ := chars.FindByID(ctx, "spectator"); ch.Tired != 0 {
			t.Fatalf("spectator tired = %d, want 0", ch.Tired)
		}
	})

	t.Run("kicked member does not reset fullness or add fatigue", func(t *testing.T) {
		resetter := &stubFullnessResetter{}
		svc, _, chars, roomID := newFixture(t, resetter)
		if _, err := svc.JoinRoom(ctx, roomID, "guest", ""); err != nil {
			t.Fatal(err)
		}
		if err := svc.KickMember(ctx, roomID, "leader", "guest"); err != nil {
			t.Fatalf("KickMember: %v", err)
		}
		if len(resetter.calls) != 0 {
			t.Fatalf("ResetFullness calls = %v, want none", resetter.calls)
		}
		if ch, _ := chars.FindByID(ctx, "guest"); ch.Tired != 0 {
			t.Fatalf("kicked guest tired = %d, want 0", ch.Tired)
		}
	})

	t.Run("fullness reset failure aborts departure before room publication", func(t *testing.T) {
		sentinel := errors.New("tavern fullness reset failed")
		resetter := &stubFullnessResetter{err: sentinel}
		svc, rooms, _, roomID := newFixture(t, resetter)
		if _, err := svc.JoinRoom(ctx, roomID, "guest", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.LeaveRoom(ctx, roomID, "guest"); !errors.Is(err, sentinel) || !errors.Is(err, casino.ErrDepartureRecovery) {
			t.Fatalf("LeaveRoom error = %v, want ErrDepartureRecovery wrapping sentinel", err)
		}
		if m, err := rooms.GetMember(ctx, roomID, "guest"); err != nil || m == nil {
			t.Fatalf("expected guest to remain in room on reset failure, member=%+v err=%v", m, err)
		}
	})
}
