package pvp_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/pvptest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type mockCharRepo struct {
	mu         sync.Mutex
	characters map[string]corecharacter.Character
}

func newMockCharRepo() *mockCharRepo {
	return &mockCharRepo{characters: make(map[string]corecharacter.Character)}
}

func (m *mockCharRepo) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.characters[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (m *mockCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return m.FindByID(ctx, id)
}

func (m *mockCharRepo) Update(_ context.Context, character corecharacter.Character) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.characters[character.ID] = character
	return nil
}

func (m *mockCharRepo) add(c corecharacter.Character) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.characters[c.ID] = c
}

func createTestCharacter(id, name string, money int) corecharacter.Character {
	char, _ := corecharacter.NewWithOptions(name, "job-01", "m", nil)
	char.ID = id
	char.Money = money
	char.Stats.HP = 100
	char.Stats.MaxHP = 100
	char.Stats.Attack = 20
	char.Stats.Defense = 20
	char.Stats.Agility = 20
	return char
}

func setupService() (*pvp.Service, *mockCharRepo, *memoryRoomRepository) {
	charRepo := newMockCharRepo()
	roomRepo := newMemoryRoomRepository()
	svc, _ := pvp.NewService(roomRepo, charRepo, pvptest.WithStubs(), pvp.WithTransitionRepository(pvptest.NewMemoryTransitionRepository()), pvp.WithTransactionProvider(txtest.Passthrough{}))
	return svc, charRepo, roomRepo
}

func TestColosseum_CreateRoom(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, charRepo, _ := setupService()

	hero := createTestCharacter("char-1", "Hero", 500)
	charRepo.add(hero)

	if _, err := svc.CreateRoom(ctx, hero.ID, pvp.CreateRoomRequest{Name: "TooMany", Bet: 100, MaxMembers: 4, TargetWins: 5}); !errors.Is(err, pvp.ErrInvalidTargetWins) {
		t.Fatalf("target 5: got %v, want ErrInvalidTargetWins", err)
	}
	detail, err := svc.CreateRoom(ctx, hero.ID, pvp.CreateRoomRequest{
		Name:       "ArenaGrandMatch",
		Bet:        100,
		MaxMembers: 4,
		TargetWins: 4,
		Speed:      18,
	})
	if err != nil {
		t.Fatalf("unexpected error creating room: %v", err)
	}

	if detail.Room.TargetWins != 4 {
		t.Fatalf("target wins = %d, want 4", detail.Room.TargetWins)
	}
	if detail.Room.Name != "ArenaGrandMatch" {
		t.Errorf("expected room name %q, got %q", "ArenaGrandMatch", detail.Room.Name)
	}
	if detail.Room.PrizePool != 100 {
		t.Errorf("expected initial prize pool 100, got %d", detail.Room.PrizePool)
	}
	if len(detail.Members) != 1 || !detail.Members[0].IsLeader {
		t.Fatalf("expected leader member, got %+v", detail.Members)
	}

	// Verify leader wallet deduction
	updatedHero, _ := charRepo.FindByID(ctx, hero.ID)
	if updatedHero.Money != 400 {
		t.Errorf("expected hero money 400 after 100G bet, got %d", updatedHero.Money)
	}

	// Invalid room names (empty, >50 runes, whitespace, fullwidth space, prohibited symbols, unsafe Unicode)
	for _, invalid := range []string{
		"",
		" ",
		" room",
		"room ",
		"room 1",
		"闘技　場",
		"room@1",
		"＠闘技場",
		"room/1",
		"room<1>",
		"room\x001",
		"room\u200B1",
		"room\u202E1",
		"Z\u20D0\u20D1\u20D2",
		strings.Repeat("あ", 51),
	} {
		if _, err := svc.CreateRoom(ctx, hero.ID, pvp.CreateRoomRequest{Name: invalid, Bet: 10}); !errors.Is(err, pvp.ErrInvalidRoomName) {
			t.Errorf("CreateRoom(%q) = %v, want ErrInvalidRoomName", invalid, err)
		}
	}

	// NFC normalization on valid room name (and decode_pt stripping)
	nfcHero := createTestCharacter("char-nfc", "NFCHero", 500)
	charRepo.add(nfcHero)
	nfcDetail, err := svc.CreateRoom(ctx, nfcHero.ID, pvp.CreateRoomRequest{Name: "か\u3099Ka\u0301", Bet: 10})
	if err != nil {
		t.Fatalf("CreateRoom NFC failed: %v", err)
	}
	if nfcDetail.Room.Name != "がKa" {
		t.Errorf("expected normalized room name %q, got %q", "がKa", nfcDetail.Room.Name)
	}

	// Speeds other than 3, 18 and 25 debit nothing (quest.cgi:551); 0 is the default.
	for _, speed := range []int{-1, 7, 12} {
		if _, err := svc.CreateRoom(ctx, hero.ID, pvp.CreateRoomRequest{Name: "Speedy", Bet: 10, Speed: speed}); !errors.Is(err, pvp.ErrInvalidSpeed) {
			t.Errorf("CreateRoom(speed %d) = %v, want ErrInvalidSpeed", speed, err)
		}
	}
	// Stages outside @stages or above job level + 2 debit nothing (quest.cgi:543–548).
	for _, stage := range []int{-1, 3, 28} {
		if _, err := svc.CreateRoom(ctx, hero.ID, pvp.CreateRoomRequest{Name: "Far", Bet: 10, Stage: stage}); !errors.Is(err, pvp.ErrInvalidStage) {
			t.Errorf("CreateRoom(stage %d) = %v, want ErrInvalidStage", stage, err)
		}
	}
	if nfcDetail.Room.Speed != pvp.DefaultSpeed {
		t.Errorf("default speed = %d", nfcDetail.Room.Speed)
	}
	if after, _ := charRepo.FindByID(ctx, hero.ID); after.Money != 400 {
		t.Errorf("invalid speed debited the bet: %d", after.Money)
	}

	// Invalid Bet < 10
	_, err = svc.CreateRoom(ctx, hero.ID, pvp.CreateRoomRequest{Name: "BadBet", Bet: 5})
	if !errors.Is(err, pvp.ErrInvalidBet) {
		t.Errorf("expected ErrInvalidBet, got %v", err)
	}

	// Insufficient funds
	poorChar := createTestCharacter("char-poor", "Poor", 10)
	charRepo.add(poorChar)
	_, err = svc.CreateRoom(ctx, poorChar.ID, pvp.CreateRoomRequest{Name: "RichMatch", Bet: 50})
	if !errors.Is(err, pvp.ErrInsufficientBetFunds) {
		t.Errorf("expected ErrInsufficientBetFunds, got %v", err)
	}
}

func TestColosseum_AdmissionRunLookupErrors(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, chars, rooms := setupService()
	leader := createTestCharacter("leader", "Leader", 500)
	applicant := createTestCharacter("applicant", "Applicant", 500)
	chars.add(leader)
	chars.add(applicant)
	room, err := svc.CreateRoom(ctx, leader.ID, pvp.CreateRoomRequest{Name: "Arena", Bet: 100})
	if err != nil {
		t.Fatal(err)
	}

	for name, lookupErr := range map[string]error{
		"lookup failure": errors.New("run lookup unavailable"),
		"active run":     runhost.ErrBusy,
	} {
		t.Run(name, func(t *testing.T) {
			svc.SetEntryCheck(func(context.Context, string) error { return lookupErr })
			for _, operation := range []struct {
				name string
				call func() (pvp.RoomDetail, error)
			}{
				{"create", func() (pvp.RoomDetail, error) {
					return svc.CreateRoom(ctx, applicant.ID, pvp.CreateRoomRequest{Name: "NewArena", Bet: 100})
				}},
				{"join", func() (pvp.RoomDetail, error) { return svc.JoinRoom(ctx, applicant.ID, room.Room.ID, "") }},
			} {
				t.Run(operation.name, func(t *testing.T) {
					_, err := operation.call()
					if !errors.Is(err, lookupErr) || errors.Is(err, pvp.ErrAlreadyInRoom) != (lookupErr == runhost.ErrBusy) {
						t.Fatalf("admission returned %v, want %v", err, lookupErr)
					}
					updated, err := chars.FindByID(ctx, applicant.ID)
					if err != nil || updated.Money != applicant.Money {
						t.Fatalf("wallet changed to %d: %v", updated.Money, err)
					}
					after, err := rooms.GetRoom(ctx, room.Room.ID)
					if err != nil || after.Room.PrizePool != room.Room.PrizePool || len(after.Members) != 1 {
						t.Fatalf("room state changed: %+v, %v", after, err)
					}
					if listed, err := rooms.ListRooms(ctx); err != nil || len(listed) != 1 {
						t.Fatalf("room list changed: %+v, %v", listed, err)
					}
					if roomID, err := rooms.GetCharacterRoom(ctx, applicant.ID); !errors.Is(err, pvp.ErrRoomNotFound) {
						t.Fatalf("applicant mapping changed: %q, %v", roomID, err)
					}
				})
			}
		})
	}
}

func TestColosseum_JoinAndLeaveRoom(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, charRepo, rooms := setupService()

	c1 := createTestCharacter("char-1", "Alice", 500)
	c2 := createTestCharacter("char-2", "Bob", 300)
	charRepo.add(c1)
	charRepo.add(c2)

	detail, err := svc.CreateRoom(ctx, c1.ID, pvp.CreateRoomRequest{
		Name:       "ColosseumDuel",
		Bet:        100,
		MaxMembers: 2,
		TargetWins: 1,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Join room
	detail, err = svc.JoinRoom(ctx, c2.ID, detail.Room.ID, "")
	if err != nil {
		t.Fatalf("unexpected join error: %v", err)
	}

	if len(detail.Members) != 2 {
		t.Fatalf("expected 2 members, got %d", len(detail.Members))
	}
	if detail.Room.PrizePool != 200 {
		t.Errorf("expected prize pool 200, got %d", detail.Room.PrizePool)
	}
	if detail.JoinBetPaid != 100 {
		t.Fatalf("fresh join bet = %d, want 100", detail.JoinBetPaid)
	}
	repeated, err := svc.JoinRoom(ctx, c2.ID, detail.Room.ID, "")
	if err != nil || repeated.JoinBetPaid != 0 {
		t.Fatalf("repeated join bet = %d, want 0, err=%v", repeated.JoinBetPaid, err)
	}

	updatedC2, _ := charRepo.FindByID(ctx, c2.ID)
	if updatedC2.Money != 200 {
		t.Errorf("expected Bob money 200, got %d", updatedC2.Money)
	}

	// Joining full room fails
	c3 := createTestCharacter("char-3", "Charlie", 500)
	charRepo.add(c3)
	_, err = svc.JoinRoom(ctx, c3.ID, detail.Room.ID, "")
	if !errors.Is(err, pvp.ErrRoomFull) {
		t.Errorf("expected ErrRoomFull, got %v", err)
	}

	// Non-leader leaves: bet refunded
	if _, err := svc.LeaveRoom(ctx, c2.ID, detail.Room.ID); err != nil {
		t.Fatalf("unexpected leave error: %v", err)
	}

	updatedC2, _ = charRepo.FindByID(ctx, c2.ID)
	if updatedC2.Money != 300 {
		t.Errorf("expected Bob money refunded to 300, got %d", updatedC2.Money)
	}

	updatedDetail, _ := rooms.GetRoom(ctx, detail.Room.ID)
	if len(updatedDetail.Members) != 1 {
		t.Errorf("expected 1 member remaining, got %d", len(updatedDetail.Members))
	}
	if updatedDetail.Room.PrizePool != 100 {
		t.Errorf("expected prize pool 100 after refund, got %d", updatedDetail.Room.PrizePool)
	}

	// Last remaining leader leaves first room: disbands & refunds Alice
	if _, err := svc.LeaveRoom(ctx, c1.ID, detail.Room.ID); err != nil {
		t.Fatalf("unexpected leader leave error: %v", err)
	}
	updatedC1, _ := charRepo.FindByID(ctx, c1.ID)
	if updatedC1.Money != 500 {
		t.Errorf("expected Alice money refunded to 500, got %d", updatedC1.Money)
	}
	_, err = rooms.GetRoom(ctx, detail.Room.ID)
	if !errors.Is(err, pvp.ErrRoomNotFound) {
		t.Errorf("expected ErrRoomNotFound after disband, got %v", err)
	}

	// Leader leaves while Bob remains: refunds only Alice, promotes Bob to leader.
	detail2, err := svc.CreateRoom(ctx, c1.ID, pvp.CreateRoomRequest{
		Name:       "HandoverRoom",
		Bet:        100,
		MaxMembers: 3,
		TargetWins: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.JoinRoom(ctx, c2.ID, detail2.Room.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.JoinRoom(ctx, c3.ID, detail2.Room.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.LeaveRoom(ctx, c1.ID, detail2.Room.ID); err != nil {
		t.Fatalf("unexpected leader handover leave error: %v", err)
	}
	updatedC1, _ = charRepo.FindByID(ctx, c1.ID)
	updatedC2, _ = charRepo.FindByID(ctx, c2.ID)
	updatedC3, _ := charRepo.FindByID(ctx, c3.ID)
	if updatedC1.Money != 500 || updatedC2.Money != 200 || updatedC3.Money != 400 {
		t.Fatalf("expected only Alice refunded to 500 (Bob=200, Charlie=400), got %d/%d/%d", updatedC1.Money, updatedC2.Money, updatedC3.Money)
	}
	handed, err := rooms.GetRoom(ctx, detail2.Room.ID)
	if err != nil {
		t.Fatal(err)
	}
	if handed.Room.LeaderCharacterID != c2.ID || handed.Room.LeaderName != c2.Name || handed.Room.PrizePool != 200 || len(handed.Members) != 2 || !handed.Members[0].IsLeader || handed.Members[0].CharacterID != c2.ID {
		t.Fatalf("expected Bob (%s) promoted to leader with 200G pool, got room=%+v members=%+v", c2.Name, handed.Room, handed.Members)
	}
	listed, err := svc.ListRooms(ctx)
	if err != nil || len(listed) != 1 || listed[0].LeaderCharacterID != c2.ID || listed[0].LeaderName != c2.Name || !slices.Equal(listed[0].MemberNames, []string{c2.Name, c3.Name}) {
		t.Fatalf("expected ListRooms to reflect new leader %s (%s), got %+v err=%v", c2.ID, c2.Name, listed, err)
	}
	outsider := createTestCharacter("outsider", "Outsider", 500)
	charRepo.add(outsider)
	if _, err := svc.LeaveRoom(ctx, outsider.ID, detail2.Room.ID); !errors.Is(err, pvp.ErrCharacterNotInRoom) {
		t.Fatalf("expected ErrCharacterNotInRoom for unrelated actor, got %v", err)
	}
	// Remaining members leave one by one until last member disbands the room
	if _, err := svc.LeaveRoom(ctx, c2.ID, detail2.Room.ID); err != nil {
		t.Fatal(err)
	}
	handed2, err := rooms.GetRoom(ctx, detail2.Room.ID)
	if err != nil || handed2.Room.LeaderCharacterID != c3.ID || handed2.Room.LeaderName != c3.Name {
		t.Fatalf("expected Charlie (%s) promoted to leader, got %+v err=%v", c3.Name, handed2.Room, err)
	}
	if _, err := svc.LeaveRoom(ctx, c3.ID, detail2.Room.ID); err != nil {
		t.Fatal(err)
	}
	_, err = rooms.GetRoom(ctx, detail2.Room.ID)
	if !errors.Is(err, pvp.ErrRoomNotFound) {
		t.Errorf("expected ErrRoomNotFound after final disband, got %v", err)
	}
}

func TestColosseum_SelectTeam(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, charRepo, _ := setupService()

	c1 := createTestCharacter("char-1", "Alice", 500)
	c2 := createTestCharacter("char-2", "Bob", 500)
	charRepo.add(c1)
	charRepo.add(c2)

	detail, _ := svc.CreateRoom(ctx, c1.ID, pvp.CreateRoomRequest{
		Name:       "TeamClash",
		Bet:        50,
		MaxMembers: 4,
		TargetWins: 2,
	})
	_, _ = svc.JoinRoom(ctx, c2.ID, detail.Room.ID, "")

	// Invalid color fails
	_, err := svc.SelectTeam(ctx, c1.ID, detail.Room.ID, "#111111")
	if !errors.Is(err, pvp.ErrInvalidTeamColor) {
		t.Errorf("expected ErrInvalidTeamColor, got %v", err)
	}

	if _, err := svc.SelectTeam(ctx, c1.ID, detail.Room.ID, pvp.ColorRed); err != nil {
		t.Fatal(err)
	}
	got, err := svc.SelectTeam(ctx, c2.ID, detail.Room.ID, pvp.ColorBlue)
	if err != nil || got.Members[1].TeamColor != pvp.ColorBlue {
		t.Fatalf("SelectTeam = %+v, %v", got.Members, err)
	}
}

func TestColosseum_PasswordVerifierContract(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, charRepo, roomRepo := setupService()

	c1 := createTestCharacter("char-1", "Alice", 500)
	c2 := createTestCharacter("char-2", "Bob", 500)
	c3 := createTestCharacter("char-3", "Carol", 500)
	charRepo.add(c1)
	charRepo.add(c2)
	charRepo.add(c3)

	// CR/LF-only password normalizes to unprotected room.
	openRoom, err := svc.CreateRoom(ctx, c1.ID, pvp.CreateRoomRequest{
		Name: "OpenPvP", Bet: 50, MaxMembers: 4, TargetWins: 1, Password: "\r\n",
	})
	if err != nil {
		t.Fatalf("CreateRoom(open): %v", err)
	}
	if openRoom.Room.PasswordHash != "" {
		t.Fatalf("expected empty PasswordHash, got %q", openRoom.Room.PasswordHash)
	}
	if _, err := svc.LeaveRoom(ctx, c1.ID, openRoom.Room.ID); err != nil {
		t.Fatal(err)
	}

	// Over-length password propagates error without deducting bet or creating room.
	if _, err := svc.CreateRoom(ctx, c1.ID, pvp.CreateRoomRequest{
		Name: "LongPwPvP", Bet: 50, MaxMembers: 4, TargetWins: 1, Password: strings.Repeat("a", 73),
	}); !errors.Is(err, coreplayer.ErrPasswordTooLong) {
		t.Fatalf("CreateRoom(>72 bytes) = %v, want ErrPasswordTooLong", err)
	}
	if got, _ := charRepo.FindByID(ctx, c1.ID); got.Money != 500 {
		t.Fatalf("bet deducted despite password error: money=%d", got.Money)
	}

	// Protected room uses bcrypt cost 12, strips CR/LF and surrounding spaces like every room kind, and hides verifier in public JSON.
	created, err := svc.CreateRoom(ctx, c1.ID, pvp.CreateRoomRequest{
		Name: "SecretPvP", Bet: 50, MaxMembers: 4, TargetWins: 1, Password: " pw\r\n ",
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

	// Blank or wrong input fails; the trimmed password matches with or without spaces.
	for _, bad := range []string{"", "  ", "wrong", strings.Repeat("a", 73)} {
		if _, err := svc.JoinRoom(ctx, c2.ID, created.Room.ID, bad); !errors.Is(err, pvp.ErrInvalidPassword) {
			t.Fatalf("JoinRoom(%q) = %v, want ErrInvalidPassword", bad, err)
		}
	}
	if !runhost.PasswordMatches(created.Room.PasswordHash, "pw") {
		t.Fatal("run host spectating rejects the room's own password")
	}
	joined, err := svc.JoinRoom(ctx, c2.ID, created.Room.ID, " pw ")
	if err != nil {
		t.Fatalf("JoinRoom(spaced): %v", err)
	}

	// Non-bcrypt stored verifier fails closed for new joiners while preserving room and bet refund on LeaveRoom.
	roomSnapshot := joined.Room
	roomSnapshot.PasswordHash = strings.Repeat("a", 64)
	if err := roomRepo.SaveRoom(ctx, roomSnapshot, joined.Members); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.JoinRoom(ctx, c3.ID, created.Room.ID, ""); !errors.Is(err, pvp.ErrInvalidPassword) {
		t.Fatalf("JoinRoom(legacy verifier) = %v, want ErrInvalidPassword", err)
	}
	leaveRes, err := svc.LeaveRoom(ctx, c1.ID, created.Room.ID)
	if err != nil || leaveRes.RefundedBet != 50 {
		t.Fatalf("LeaveRoom with legacy verifier = (%+v, %v), want refund 50", leaveRes, err)
	}
}

func TestNewService_RequiresDependencies(t *testing.T) {
	without := map[string]pvp.Option{
		"":                      pvptest.WithStubs(),
		"transaction provider":  pvp.WithTransactionProvider(nil),
		"transition repository": pvp.WithTransitionRepository(nil),
		"post-battle settler":   pvp.WithPostBattleSettler(nil),
		"participant builder":   pvp.WithParticipantBuilder(nil),
		"timer service":         pvp.WithTimerService(nil),
		"activity reader":       pvp.WithActivityReader(nil),
		"action wait writer":    pvp.WithActionWait(nil),
		"kick log publisher":    pvp.WithKickLog(nil),
		"leave log publisher":   pvp.WithLeaveLog(nil),
	}
	for missing, remove := range without {
		svc, err := pvp.NewService(newMemoryRoomRepository(), newMockCharRepo(),
			pvptest.WithStubs(), pvp.WithTransitionRepository(pvptest.NewMemoryTransitionRepository()), pvp.WithTransactionProvider(txtest.Passthrough{}), remove)
		if missing == "" {
			if err != nil || svc == nil {
				t.Fatalf("NewService with every dependency = %v, %v", svc, err)
			}
		} else if !errors.Is(err, pvp.ErrInvalidDependencies) || svc != nil {
			t.Errorf("NewService without %s = %v, %v", missing, svc, err)
		}
	}
}
