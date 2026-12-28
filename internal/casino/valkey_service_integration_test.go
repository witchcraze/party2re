package casino_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strconv"
	stdstrings "strings"
	"sync"
	"testing"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/casino"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/testutil/casinotest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
	"github.com/witchcraze/party2re/internal/testutil/valkeytest"
)

func newInMemoryValkeyClient() valkey.Client {
	var mu sync.Mutex
	strings := make(map[string]string)
	zsets := make(map[string]map[string]float64)

	return valkeytest.NewMockClient(valkeytest.WithDoHandler(func(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		if err := ctx.Err(); err != nil {
			return valkeytest.MakeErrorResult(err)
		}
		mu.Lock()
		defer mu.Unlock()
		args := cmd.Commands()
		switch args[0] {
		case "SET":
			isNX := false
			for _, arg := range args[3:] {
				if arg == "NX" {
					isNX = true
					break
				}
			}
			if isNX {
				if _, exists := strings[args[1]]; exists {
					return valkeytest.MakeNilResult()
				}
			}
			strings[args[1]] = args[2]
			return valkeytest.MakeOKResult()
		case "GET":
			val, ok := strings[args[1]]
			if !ok {
				return valkeytest.MakeNilResult()
			}
			return valkeytest.MakeStringResult(val)
		case "DEL":
			delete(strings, args[1])
			delete(zsets, args[1])
			return valkeytest.MakeOKResult()
		case "DELIFEQ":
			if len(args) == 3 {
				if val, ok := strings[args[1]]; ok && val == args[2] {
					delete(strings, args[1])
					return valkeytest.MakeIntResult(1)
				}
			}
			return valkeytest.MakeIntResult(0)
		case "EVAL", "EVALSHA":
			switch len(args) {
			case 5:
				key := args[3]
				cur, exists := strings[key]
				if !exists {
					return valkeytest.MakeIntResult(0)
				}
				if stdstrings.TrimSpace(cur) == "" {
					return valkeytest.MakeErrorResult(errors.New("ERR casino character room mapping is invalid"))
				}
				if cur == args[4] {
					delete(strings, key)
					return valkeytest.MakeIntResult(1)
				}
				return valkeytest.MakeIntResult(0)
			case 6:
				key := args[3]
				cur, exists := strings[key]
				if !exists {
					return valkeytest.MakeIntResult(0)
				}
				if stdstrings.TrimSpace(cur) == "" {
					return valkeytest.MakeErrorResult(errors.New("ERR casino character room mapping is invalid"))
				}
				if cur == args[4] {
					strings[key] = args[4]
					return valkeytest.MakeOKResult()
				}
				return valkeytest.MakeIntResult(0)
			case 7:
				key := args[3]
				cur, exists := strings[key]
				if exists && stdstrings.TrimSpace(cur) == "" {
					return valkeytest.MakeErrorResult(errors.New("ERR casino character room mapping is invalid"))
				}
				roomID := args[4]
				expectedPrev := args[5]
				if !exists || cur == roomID || (expectedPrev != "" && cur == expectedPrev) {
					strings[key] = roomID
					return valkeytest.MakeOKResult()
				}
				return valkeytest.MakeErrorResult(errors.New("ERR casino character already in room"))
			default:
				return valkeytest.MakeIntResult(1)
			}
		case "ZADD":
			key := args[1]
			var xx, gt bool
			idx := 2
			for idx < len(args) {
				switch args[idx] {
				case "XX":
					xx = true
					idx++
				case "GT":
					gt = true
					idx++
				default:
					goto zaddScore
				}
			}
		zaddScore:
			score, _ := strconv.ParseFloat(args[idx], 64)
			member := args[idx+1]
			if zsets[key] == nil {
				if xx {
					return valkeytest.MakeIntResult(0)
				}
				zsets[key] = make(map[string]float64)
			}
			cur, exists := zsets[key][member]
			if xx && !exists {
				return valkeytest.MakeIntResult(0)
			}
			if gt && exists && score <= cur {
				return valkeytest.MakeIntResult(0)
			}
			zsets[key][member] = score
			return valkeytest.MakeOKResult()
		case "ZREM":
			key := args[1]
			member := args[2]
			if zsets[key] != nil {
				delete(zsets[key], member)
			}
			return valkeytest.MakeOKResult()
		case "ZREVRANGEBYSCORE":
			key := args[1]
			minimum, _ := strconv.ParseFloat(args[3], 64)
			type item struct {
				m string
				s float64
			}
			var list []item
			for m, s := range zsets[key] {
				if s >= minimum {
					list = append(list, item{m, s})
				}
			}
			sort.Slice(list, func(i, j int) bool { return list[i].s > list[j].s })
			var res []string
			for _, it := range list {
				res = append(res, it.m)
			}
			return valkeytest.MakeStringSliceResult(res)
		case "ZRANGEBYSCORE":
			key := args[1]
			maxScore, _ := strconv.ParseFloat(args[3], 64)
			type item struct {
				m string
				s float64
			}
			var list []item
			for m, s := range zsets[key] {
				if s <= maxScore {
					list = append(list, item{m, s})
				}
			}
			sort.Slice(list, func(i, j int) bool {
				if list[i].s != list[j].s {
					return list[i].s < list[j].s
				}
				return list[i].m < list[j].m
			})
			offset, count := 0, len(list)
			for i := 4; i+2 < len(args); i++ {
				if args[i] == "LIMIT" {
					offset, _ = strconv.Atoi(args[i+1])
					count, _ = strconv.Atoi(args[i+2])
					break
				}
			}
			if offset >= len(list) || count <= 0 {
				return valkeytest.MakeStringSliceResult(nil)
			}
			end := min(offset+count, len(list))
			res := make([]string, 0, end-offset)
			for _, it := range list[offset:end] {
				res = append(res, it.m)
			}
			return valkeytest.MakeStringSliceResult(res)
		default:
			return valkeytest.MakeOKResult()
		}
	}))
}

func TestCasinoService_EndToEndWithValkeyRoomRepository(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	client := newInMemoryValkeyClient()
	valkeyRepo, err := casino.NewValkeyRoomRepository(client, casinotest.Nameless{})
	if err != nil {
		t.Fatalf("failed to create valkey room repo: %v", err)
	}

	casinoRepo := newMockPrizeCasinoRepo()
	charLeader := "char-lead"
	charGuest := "char-guest"
	casinoRepo.accounts[charLeader] = casino.Account{CharacterID: charLeader, Coins: 1000}
	casinoRepo.accounts[charGuest] = casino.Account{CharacterID: charGuest, Coins: 1000}

	svc, err := casino.NewService(casinoRepo, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithDepartureRepository(casinotest.NewMemoryDepartureRepository()), casino.WithRoomRepository(valkeyRepo), casino.WithCharacterRepository(newInMemoryCharRepo(charLeader, charGuest)))
	if err != nil {
		t.Fatalf("failed to create casino service: %v", err)
	}

	// 1. Create room
	created, err := svc.CreateRoom(ctx, charLeader, casino.CreateRoomRequest{
		Name:            "ValkeyIndianPoker",
		GameType:        casino.GameTypeIndian,
		Speed:           casino.SpeedNormal,
		MaxPlayers:      4,
		Rate:            10,
		Password:        "",
		AllowSpectators: true,
	})
	if err != nil {
		t.Fatalf("unexpected CreateRoom error: %v", err)
	}
	roomID := created.Room.ID

	// 2. Guest joins room
	joined, err := svc.JoinRoom(ctx, roomID, charGuest, "")
	if err != nil {
		t.Fatalf("unexpected JoinRoom error: %v", err)
	}
	if len(joined.Members) != 2 {
		t.Fatalf("expected 2 members in room, got %d", len(joined.Members))
	}

	// 3. List active rooms
	activeRooms, err := svc.ListRooms(ctx)
	if err != nil || len(activeRooms) != 1 {
		t.Fatalf("expected 1 active room in valkey, got %d (err=%v)", len(activeRooms), err)
	}

	// 4. Start Indian Poker
	started, err := svc.StartIndianPoker(ctx, roomID, charLeader)
	if err != nil {
		t.Fatalf("unexpected StartIndianPoker error: %v", err)
	}
	if started.Room.Round != 1 {
		t.Errorf("expected round 1, got %d", started.Room.Round)
	}

	// 5. Actions: Guest calls, Leader calls
	_, err = svc.PlayIndianPokerAction(ctx, roomID, charGuest, casino.ActionCall)
	if err != nil {
		t.Fatalf("unexpected Guest call error: %v", err)
	}
	showdown, err := svc.PlayIndianPokerAction(ctx, roomID, charLeader, casino.ActionShowdown)
	if err != nil {
		t.Fatalf("unexpected Leader showdown error: %v", err)
	}

	if showdown.Room.WinnerCharacterIDs == nil {
		t.Errorf("expected showdown winner to be determined")
	}

	// 6. Leave room (both members leave)
	if _, err := svc.LeaveRoom(ctx, roomID, charGuest); err != nil {
		t.Fatalf("unexpected Guest LeaveRoom error: %v", err)
	}
	if _, err := svc.LeaveRoom(ctx, roomID, charLeader); err != nil {
		t.Fatalf("unexpected Leader LeaveRoom error: %v", err)
	}

	// 7. Verify room is no longer in active rooms list
	postDisbandRooms, err := svc.ListRooms(ctx)
	if err != nil || len(postDisbandRooms) != 0 {
		t.Errorf("expected 0 active rooms after disband, got %d", len(postDisbandRooms))
	}
}

func TestValkeyService_ConcurrentIndianPokerTurns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	client := newInMemoryValkeyClient()
	valkeyRepo, err := casino.NewValkeyRoomRepository(client, casinotest.Nameless{})
	if err != nil {
		t.Fatalf("failed to create valkey room repo: %v", err)
	}

	casinoRepo := newMockPrizeCasinoRepo()
	players := []string{"char-p1", "char-p2", "char-p3", "char-p4"}
	for _, p := range players {
		_, _ = casinoRepo.AdjustCoins(ctx, p, 1000)
	}

	svc, err := casino.NewService(casinoRepo, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(valkeyRepo), casino.WithCharacterRepository(newInMemoryCharRepo(players...)))
	if err != nil {
		t.Fatalf("failed to create casino service: %v", err)
	}

	// 1. Create 4-player room
	created, err := svc.CreateRoom(ctx, players[0], casino.CreateRoomRequest{
		Name:            "ConcurrentIndianPoker",
		GameType:        casino.GameTypeIndian,
		Speed:           casino.SpeedFast,
		MaxPlayers:      4,
		Rate:            10,
		Password:        "",
		AllowSpectators: false,
	})
	if err != nil {
		t.Fatalf("unexpected CreateRoom error: %v", err)
	}
	roomID := created.Room.ID

	// 2. Remaining 3 players join room
	for _, p := range players[1:] {
		_, err := svc.JoinRoom(ctx, roomID, p, "")
		if err != nil {
			t.Fatalf("unexpected JoinRoom error for %s: %v", p, err)
		}
	}

	// 3. Start Indian Poker game (Round 1, initial bet 10)
	started, err := svc.StartIndianPoker(ctx, roomID, players[0])
	if err != nil {
		t.Fatalf("unexpected StartIndianPoker error: %v", err)
	}
	if started.Room.Round != 1 {
		t.Fatalf("expected round 1, got %d", started.Room.Round)
	}

	// 4. Concurrently submit turn actions (all 4 players Call simultaneously)
	var wg sync.WaitGroup
	errCh := make(chan error, len(players))

	for _, p := range players {
		wg.Add(1)
		go func(charID string) {
			defer wg.Done()
			_, actErr := svc.PlayIndianPokerAction(ctx, roomID, charID, casino.ActionCall)
			if actErr != nil {
				errCh <- actErr
			}
		}(p)
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Errorf("concurrent PlayIndianPokerAction error: %v", err)
	}

	// 5. Inspect resulting room state
	roomDetail, err := casino.RoomSnapshotForTest(svc, ctx, roomID, players[0])
	if err != nil {
		t.Fatalf("failed to get room detail: %v", err)
	}

	// In Indian Poker, when all 4 players call, each contributes Rate (10 coins).
	// Pot MUST be 40 (4 * 10) without any lost updates.
	expectedPot := int64(40)
	if roomDetail.Room.Pot != expectedPot {
		t.Errorf("expected Pot %d, got %d (lost update detected!)", expectedPot, roomDetail.Room.Pot)
	}

	// Verify all 4 players had exactly 10 coins deducted in account repo
	for _, p := range players {
		acc, _ := casinoRepo.GetAccount(ctx, p)
		if acc.Coins != 990 {
			t.Errorf("player %s: expected coins 990, got %d", p, acc.Coins)
		}
	}

	// When all active players call, the round should advance to Round 2
	if roomDetail.Room.Round != 2 {
		t.Errorf("expected Round 2 after all players called, got %d", roomDetail.Room.Round)
	}
}

func TestValkeyService_ConcurrentJoinsRespectMaxPlayers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	client := newInMemoryValkeyClient()
	valkeyRepo, err := casino.NewValkeyRoomRepository(client, casinotest.Nameless{})
	if err != nil {
		t.Fatalf("failed to create valkey room repo: %v", err)
	}

	casinoRepo := newMockPrizeCasinoRepo()
	leader := "char-lead-join"
	candidates := []string{"char-j1", "char-j2", "char-j3", "char-j4", "char-j5"}
	_, _ = casinoRepo.AdjustCoins(ctx, leader, 1000)
	for _, c := range candidates {
		_, _ = casinoRepo.AdjustCoins(ctx, c, 1000)
	}

	svc, err := casino.NewService(casinoRepo, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(valkeyRepo), casino.WithCharacterRepository(newInMemoryCharRepo(append([]string{leader}, candidates...)...)))
	if err != nil {
		t.Fatalf("failed to create casino service: %v", err)
	}

	// Max 3 players (1 leader + 2 joiners)
	created, err := svc.CreateRoom(ctx, leader, casino.CreateRoomRequest{
		Name:            "MaxPlayersRoom",
		GameType:        casino.GameTypeIndian,
		Speed:           casino.SpeedNormal,
		MaxPlayers:      3,
		Rate:            10,
		AllowSpectators: false,
	})
	if err != nil {
		t.Fatalf("unexpected CreateRoom error: %v", err)
	}
	roomID := created.Room.ID

	var wg sync.WaitGroup
	successCh := make(chan string, len(candidates))

	for _, c := range candidates {
		wg.Add(1)
		go func(charID string) {
			defer wg.Done()
			_, joinErr := svc.JoinRoom(ctx, roomID, charID, "")
			if joinErr == nil {
				successCh <- charID
			}
		}(c)
	}
	wg.Wait()
	close(successCh)

	joinedCount := 0
	for range successCh {
		joinedCount++
	}

	// Exactly 2 joiners should succeed (since leader was player 1, max is 3)
	if joinedCount != 2 {
		t.Errorf("expected exactly 2 successful joiners, got %d", joinedCount)
	}

	detail, err := casino.RoomSnapshotForTest(svc, ctx, roomID, leader)
	if err != nil {
		t.Fatalf("failed to get room detail: %v", err)
	}
	if len(detail.Members) != 3 {
		t.Errorf("expected room member count 3, got %d", len(detail.Members))
	}
}

func TestValkeyService_PasswordVerifierRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	client := newInMemoryValkeyClient()
	repo1, err := casino.NewValkeyRoomRepository(client, casinotest.Nameless{})
	if err != nil {
		t.Fatal(err)
	}
	repo2, err := casino.NewValkeyRoomRepository(client, casinotest.Nameless{})
	if err != nil {
		t.Fatal(err)
	}
	casinoRepo := newMockPrizeCasinoRepo()
	_, _ = casinoRepo.AdjustCoins(ctx, "leader", 1000)
	_, _ = casinoRepo.AdjustCoins(ctx, "joiner", 1000)

	charRepo := newInMemoryCharRepo("leader", "joiner", "spec")
	svc1, err := casino.NewService(casinoRepo, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(repo1), casino.WithCharacterRepository(charRepo))
	if err != nil {
		t.Fatal(err)
	}
	svc2, err := casino.NewService(casinoRepo, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(repo2), casino.WithCharacterRepository(charRepo))
	if err != nil {
		t.Fatal(err)
	}

	created, err := svc1.CreateRoom(ctx, "leader", casino.CreateRoomRequest{
		Name: "PwRoom", GameType: casino.GameTypeIndian, Speed: casino.SpeedNormal, MaxPlayers: 4, Rate: 10, Password: "secret", AllowSpectators: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !stdstrings.HasPrefix(created.Room.PasswordHash, "$2a$12$") && !stdstrings.HasPrefix(created.Room.PasswordHash, "$2b$12$") {
		t.Fatalf("expected bcrypt cost 12 hash, got %q", created.Room.PasswordHash)
	}

	if _, err := svc2.JoinRoom(ctx, created.Room.ID, "joiner", "wrong"); !errors.Is(err, casino.ErrInvalidPassword) {
		t.Fatalf("JoinRoom(wrong) = %v, want ErrInvalidPassword", err)
	}
	if _, err := svc2.SpectateRoom(ctx, created.Room.ID, "spec", "wrong"); !errors.Is(err, casino.ErrInvalidPassword) {
		t.Fatalf("SpectateRoom(wrong) = %v, want ErrInvalidPassword", err)
	}
	if _, err := svc2.SpectateRoom(ctx, created.Room.ID, "spec", "secret"); err != nil {
		t.Fatalf("SpectateRoom(secret): %v", err)
	}
	joined, err := svc2.JoinRoom(ctx, created.Room.ID, "joiner", "secret")
	if err != nil {
		t.Fatalf("JoinRoom(secret): %v", err)
	}
	raw, err := json.Marshal(joined)
	if err != nil {
		t.Fatal(err)
	}
	if stdstrings.Contains(string(raw), "password_hash") || stdstrings.Contains(string(raw), created.Room.PasswordHash) {
		t.Fatalf("public JSON exposed verifier: %s", raw)
	}
	rooms, err := svc2.ListRooms(ctx)
	if err != nil || len(rooms) != 1 || !rooms[0].HasPassword {
		t.Fatalf("ListRooms = %+v, err=%v", rooms, err)
	}
}

func TestValkeyService_DoppelStartingPlayerCountRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	client := newInMemoryValkeyClient()
	repo1, err := casino.NewValkeyRoomRepository(client, casinotest.Nameless{})
	if err != nil {
		t.Fatal(err)
	}
	repo2, err := casino.NewValkeyRoomRepository(client, casinotest.Nameless{})
	if err != nil {
		t.Fatal(err)
	}
	casinoRepo := newMockPrizeCasinoRepo()
	charRepo := &inMemoryCharRepo{chars: map[string]corecharacter.Character{}}
	for _, actor := range []string{"dp-p1", "dp-p2", "dp-p3", "dp-p4"} {
		charRepo.chars[actor] = corecharacter.Character{ID: actor, PlayerID: "owner-" + actor, Name: actor}
		casinoRepo.accounts[actor] = casino.Account{CharacterID: actor, Coins: 500}
	}

	departures := casinotest.NewMemoryDepartureRepository()
	svc1, err := casino.NewService(casinoRepo, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(repo1), casino.WithCharacterRepository(charRepo), casino.WithDepartureRepository(departures))
	if err != nil {
		t.Fatal(err)
	}
	svc2, err := casino.NewService(casinoRepo, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(repo2), casino.WithCharacterRepository(charRepo), casino.WithDepartureRepository(departures))
	if err != nil {
		t.Fatal(err)
	}

	created, err := svc1.CreateRoom(ctx, "dp-p1", casino.CreateRoomRequest{
		Name: "DoppelRoundTrip", GameType: casino.GameTypeDoppel, Speed: casino.SpeedFast, MaxPlayers: 4, Rate: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	roomID := created.Room.ID
	for _, p := range []string{"dp-p2", "dp-p3"} {
		if _, err := svc1.JoinRoom(ctx, roomID, p, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc1.StartDoppel(ctx, roomID, "dp-p1"); err != nil {
		t.Fatal(err)
	}

	assertBounds := func(svc *casino.Service, stage string) {
		t.Helper()
		view, err := svc.GetRoomView(ctx, roomID, "owner-dp-p1", "dp-p1")
		if err != nil {
			t.Fatalf("%s GetRoomView: %v", stage, err)
		}
		if view.Room.StartingPlayerCount != 3 || view.Room.CurrentBet != 10 {
			t.Fatalf("%s room = %+v, want StartingPlayerCount=3 CurrentBet=10", stage, view.Room)
		}
		controls, err := view.Controls("dp-p1", 500)
		if err != nil {
			t.Fatalf("%s Controls: %v", stage, err)
		}
		wantMarks := []string{"★", "●", "◆", "♪"}
		if !reflect.DeepEqual(controls.Actions, wantMarks) {
			t.Fatalf("%s actions = %v, want %v", stage, controls.Actions, wantMarks)
		}
		if _, err := svc.PlayDoppelAction(ctx, roomID, "dp-p1", 4); !errors.Is(err, casino.ErrInvalidDoppelMarkIndex) {
			t.Fatalf("%s mark 4 = %v, want ErrInvalidDoppelMarkIndex", stage, err)
		}
	}

	assertBounds(svc2, "after start")

	// Mid-game entrant keeps starting count fixed at 3.
	if _, err := svc2.JoinRoom(ctx, roomID, "dp-p4", ""); err != nil {
		t.Fatal(err)
	}
	assertBounds(svc1, "after mid-game join")

	// Mid-game departure keeps starting count fixed at 3.
	if _, err := svc2.LeaveRoom(ctx, roomID, "dp-p3"); err != nil {
		t.Fatal(err)
	}
	assertBounds(svc1, "after mid-game leave")

	if _, err := svc1.PlayDoppelAction(ctx, roomID, "dp-p1", 3); err != nil {
		t.Fatal(err)
	}
	if _, err := svc2.PlayDoppelAction(ctx, roomID, "dp-p2", 3); err != nil {
		t.Fatal(err)
	}

	afterShowdown, err := svc1.GetRoomView(ctx, roomID, "owner-dp-p1", "dp-p1")
	if err != nil {
		t.Fatal(err)
	}
	if afterShowdown.Room.Round != 0 || afterShowdown.Room.StartingPlayerCount != 0 || afterShowdown.Room.CurrentBet != 10 {
		t.Fatalf("after showdown room = %+v", afterShowdown.Room)
	}
	raw, err := json.Marshal(afterShowdown.Room)
	if err != nil {
		t.Fatal(err)
	}
	if stdstrings.Contains(string(raw), "starting_player_count") {
		t.Fatalf("expected starting_player_count omitted after showdown, got %s", raw)
	}
}
