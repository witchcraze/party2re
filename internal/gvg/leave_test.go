package gvg_test

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/testutil/battletest"
	"github.com/witchcraze/party2re/internal/testutil/gvgtest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type failingDeleteCharRoomRepo struct {
	gvg.RoomRepository
	failDeleteCharRoom atomic.Bool
	err                error
}

func (r *failingDeleteCharRoomRepo) Unwrap() gvg.RoomRepository { return r.RoomRepository }

func (r *failingDeleteCharRoomRepo) DeleteCharacterRoom(ctx context.Context, characterID, roomID string) error {
	if r.failDeleteCharRoom.CompareAndSwap(true, false) {
		return r.err
	}
	return r.RoomRepository.DeleteCharacterRoom(ctx, characterID, roomID)
}

func setupTwoGuildRoom(t *testing.T, opts ...gvg.Option) (*gvg.Service, gvg.RoomRepository, *mockCharRepo, string) {
	t.Helper()
	return setupTwoGuildRoomWithRepo(t, gvg.NewMemoryRoomRepository(), opts...)
}

func setupTwoGuildRoomWithRepo(t *testing.T, roomRepo gvg.RoomRepository, opts ...gvg.Option) (*gvg.Service, gvg.RoomRepository, *mockCharRepo, string) {
	t.Helper()
	ctx := context.Background()
	guilds := newMockGuildRepo()
	chars := newMockCharRepo()

	c1 := createTestCharacter("c1", "Leader", 80, 0)
	c1.Stats.MaxHP, c1.Stats.MP, c1.Stats.MaxMP = 100, 30, 50
	c2 := createTestCharacter("c2", "Ally", 90, 0)
	c2.Stats.MaxHP, c2.Stats.MP, c2.Stats.MaxMP = 100, 20, 40
	c3 := createTestCharacter("c3", "Enemy", 100, 0)
	c3.Stats.MaxHP, c3.Stats.MP, c3.Stats.MaxMP = 100, 25, 40
	chars.characters["c1"], chars.characters["c2"], chars.characters["c3"] = c1, c2, c3

	guilds.guilds["g1"] = guild.Guild{ID: "g1", Name: "Crimson", Color: "#FF3333"}
	guilds.guilds["g2"] = guild.Guild{ID: "g2", Name: "Azure", Color: "#33CCFF"}
	guilds.charGuilds["c1"], guilds.charGuilds["c2"], guilds.charGuilds["c3"] = "g1", "g1", "g2"

	svc, err := gvg.NewService(roomRepo, guilds, chars, append([]gvg.Option{gvgtest.WithStubs(), gvg.WithTransactionProvider(txtest.Passthrough{})}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	detail, err := svc.CreateRoom(ctx, "c1", gvg.CreateRoomRequest{
		Name:       "TestWar",
		MaxMembers: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.JoinRoom(ctx, "c2", detail.Room.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.JoinRoom(ctx, "c3", detail.Room.ID, ""); err != nil {
		t.Fatal(err)
	}
	return svc, roomRepo, chars, detail.Room.ID
}

func TestRecruitingMutationsRecoverCommittedDeparture(t *testing.T) {
	for _, tc := range []struct {
		name, leader string
		members, gp  int
	}{
		{"join", "c2", 2, 1},
		{"leave", "c3", 1, 0},
		{"last member", "", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			claims := gvgtest.NewMemoryExitClaims()
			svc, rooms, _, roomID := setupTwoGuildRoom(t,
				gvg.WithExitClaimRepository(claims))
			if tc.name == "join" || tc.name == "last member" {
				if _, err := svc.LeaveRoom(ctx, "c3", roomID); err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "last member" {
				if _, err := svc.LeaveRoom(ctx, "c2", roomID); err != nil {
					t.Fatal(err)
				}
			}
			detail, err := rooms.GetRoom(ctx, roomID)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := claims.ClaimRoomExitForUpdate(ctx, roomID, "c1", detail.Members[0].JoinID); err != nil {
				t.Fatal(err)
			}

			switch tc.name {
			case "join", "last member":
				_, err = svc.JoinRoom(ctx, "c3", roomID, "")
			case "leave":
				// The recovered leave of c1 made c2 the leader; only c2's own leave is reported.
				var left gvg.LeaveResult
				if left, err = svc.LeaveRoom(ctx, "c2", roomID); left != (gvg.LeaveResult{RoomName: "TestWar", NewLeader: "Enemy"}) {
					t.Fatalf("leave result = %+v", left)
				}
			}
			if _, mapErr := rooms.GetCharacterRoom(ctx, "c1"); !errors.Is(mapErr, gvg.ErrRoomNotFound) {
				t.Fatalf("departed leader still mapped: %v", mapErr)
			}
			if tc.members == 0 {
				if !errors.Is(err, gvg.ErrRoomNotFound) {
					t.Fatalf("join after the last departure = %v", err)
				}
				if _, err := rooms.GetRoom(ctx, roomID); !errors.Is(err, gvg.ErrRoomNotFound) {
					t.Fatalf("room survived the last departure: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			// A later mutation's recovery also checks that the previous claim for c3 cannot remove the new join.
			if tc.name == "join" {
				if _, err := svc.KickMember(ctx, roomID, "c2", "c1"); !errors.Is(err, gvg.ErrCharacterNotInRoom) {
					t.Fatalf("recovery before a later kick = %v", err)
				}
			}
			actual, err := rooms.GetRoom(ctx, roomID)
			if err != nil || actual.Room.LeaderCharacterID != tc.leader || len(actual.Members) != tc.members || actual.Room.PrizePool != tc.gp {
				t.Fatalf("room after recovery: %+v err=%v", actual, err)
			}
		})
	}
}

func TestLeaveRoom_PreStartLeaderHandoverAndUnclampedGP(t *testing.T) {
	ctx := context.Background()
	settler := &battletest.Settler{}
	svc, rooms, _, roomID := setupTwoGuildRoom(t, gvg.WithPostBattleSettler(settler))

	// Initial 2 + c2(+1) + c3(+1) = 4 GP. Leader c1 leaves -> transfers leadership to c2, deducts 2 GP -> 2 GP.
	if left, err := svc.LeaveRoom(ctx, "c1", roomID); err != nil || left != (gvg.LeaveResult{RoomName: "TestWar", NewLeader: "Ally"}) {
		t.Fatalf("leader leave = %+v, %v", left, err)
	}
	if _, err := svc.GetCharacterRoom(ctx, "c1"); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatalf("expected c1 unmapped, got %v", err)
	}
	if reqs := settler.Requests(); len(reqs) != 1 || reqs[0].ExitFatigue != 1 || !slices.Equal(reqs[0].CharacterIDs, []string{"c1"}) ||
		reqs[0].BattleResult.RemainingHP["c1"] != 80 || reqs[0].BattleResult.RemainingMP["c1"] != 30 {
		t.Fatalf("pre-start exit settlements = %+v", reqs)
	}

	detail, err := rooms.GetRoom(ctx, roomID)
	if err != nil {
		t.Fatalf("room should remain open after leader handover: %v", err)
	}
	if detail.Room.LeaderCharacterID != "c2" || detail.Room.LeaderName != "Ally" || !detail.Members[0].IsLeader {
		t.Fatalf("leadership did not transfer to c2: %+v", detail)
	}
	if detail.Room.PrizePool != 2 {
		t.Fatalf("PrizePool = %d, want 2 (4 - 2)", detail.Room.PrizePool)
	}

	// Repeated join (+1) / leave (-2) drives PrizePool negative per legacy system.cgi:1357.
	for range 4 {
		if _, err := svc.JoinRoom(ctx, "c1", roomID, ""); err != nil {
			t.Fatalf("rejoin failed: %v", err)
		}
		if left, err := svc.LeaveRoom(ctx, "c1", roomID); err != nil || left != (gvg.LeaveResult{RoomName: "TestWar"}) {
			t.Fatalf("re-leave = %+v, %v", left, err)
		}
	}
	detail, err = rooms.GetRoom(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Room.PrizePool != -2 {
		t.Fatalf("PrizePool after 4 join/leave cycles = %d, want -2", detail.Room.PrizePool)
	}
}

func TestLeaveRoom_PendingDeliveryLocksCharacterBeforeHook(t *testing.T) {
	ctx := context.Background()
	settler := &battletest.Settler{}
	claims := gvgtest.NewMemoryExitClaims()
	roomRepo := gvg.NewMemoryRoomRepository()
	guilds := newMockGuildRepo()
	chars := newMockCharRepo()

	var events []string
	chars.findForUpdateHook = func() {
		events = append(events, "lock_character")
	}
	chars.characters["c1"] = createTestCharacter("c1", "Leader", 80, 0)
	chars.characters["c2"] = createTestCharacter("c2", "Enemy", 90, 0)
	guilds.guilds["g1"] = guild.Guild{ID: "g1", Name: "Crimson", Color: "#FF3333"}
	guilds.guilds["g2"] = guild.Guild{ID: "g2", Name: "Azure", Color: "#33CCFF"}
	guilds.charGuilds["c1"], guilds.charGuilds["c2"] = "g1", "g2"

	var failHook atomic.Bool
	failHook.Store(true)
	hook := func(_ context.Context, _ string) (*gvg.DeliveryOutcome, error) {
		events = append(events, "post_exit_hook")
		if failHook.CompareAndSwap(true, false) {
			return nil, errors.New("temporary tavern failure")
		}
		return &gvg.DeliveryOutcome{ItemName: "ok", Paid: true}, nil
	}

	svc, err := gvg.NewService(
		roomRepo, guilds, chars,
		gvgtest.WithStubs(),
		gvg.WithPostBattleSettler(settler),
		gvg.WithExitClaimRepository(claims),
		gvg.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatal(err)
	}
	svc.SetPostExitHook(hook)
	detail, err := svc.CreateRoom(ctx, "c1", gvg.CreateRoomRequest{Name: "LockOrder", MaxMembers: 2, TargetWins: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.JoinRoom(ctx, "c2", detail.Room.ID, ""); err != nil {
		t.Fatal(err)
	}

	// Simulate an already-claimed exit whose delivery_done is still false before retry.
	if _, err := svc.LeaveRoom(ctx, "c1", detail.Room.ID); err == nil {
		t.Fatal("expected first hook attempt to fail")
	}
	events = nil
	if _, err := svc.LeaveRoom(ctx, "c1", detail.Room.ID); err != nil {
		t.Fatalf("retry LeaveRoom failed: %v", err)
	}
	if len(events) != 2 || events[0] != "lock_character" || events[1] != "post_exit_hook" {
		t.Fatalf("expected Rank 2 character lock before postExitHook on pending delivery retry, got %v", events)
	}
}

func TestLeaveRoom_RejoinSameRoomAppliesNewExitSideEffectsAndRetryIdempotency(t *testing.T) {
	ctx := context.Background()
	settler := &battletest.Settler{}
	claims := gvgtest.NewMemoryExitClaims()
	roomRepo := &failingDeleteCharRoomRepo{
		RoomRepository: gvg.NewMemoryRoomRepository(),
		err:            errors.New("valkey unavailable"),
	}
	var hookCalls int
	hook := func(_ context.Context, _ string) (*gvg.DeliveryOutcome, error) {
		hookCalls++
		return &gvg.DeliveryOutcome{ItemName: "ok", Paid: true}, nil
	}

	guilds := newMockGuildRepo()
	chars := newMockCharRepo()
	chars.characters["c1"] = createTestCharacter("c1", "Leader", 80, 0)
	chars.characters["c2"] = createTestCharacter("c2", "Enemy", 90, 0)
	guilds.guilds["g1"] = guild.Guild{ID: "g1", Name: "Crimson", Color: "#FF3333"}
	guilds.guilds["g2"] = guild.Guild{ID: "g2", Name: "Azure", Color: "#33CCFF"}
	guilds.charGuilds["c1"], guilds.charGuilds["c2"] = "g1", "g2"

	svc, err := gvg.NewService(
		roomRepo, guilds, chars,
		gvgtest.WithStubs(),
		gvg.WithPostBattleSettler(settler),
		gvg.WithExitClaimRepository(claims),
		gvg.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatal(err)
	}
	svc.SetPostExitHook(hook)

	detail, err := svc.CreateRoom(ctx, "c1", gvg.CreateRoomRequest{Name: "RejoinTest", MaxMembers: 4, TargetWins: 1})
	if err != nil {
		t.Fatal(err)
	}
	firstJoinID := detail.Members[0].JoinID
	if firstJoinID == "" {
		t.Fatal("expected non-empty initial JoinID")
	}
	if _, err := svc.JoinRoom(ctx, "c2", detail.Room.ID, ""); err != nil {
		t.Fatal(err)
	}

	// 1st exit (pre-start).
	if _, err := svc.LeaveRoom(ctx, "c1", detail.Room.ID); err != nil {
		t.Fatalf("first leave failed: %v", err)
	}

	// Rejoin same room -> distinct JoinID.
	rejoined, err := svc.JoinRoom(ctx, "c1", detail.Room.ID, "")
	if err != nil {
		t.Fatalf("rejoin failed: %v", err)
	}
	var secondJoinID string
	for _, m := range rejoined.Members {
		if m.CharacterID == "c1" {
			secondJoinID = m.JoinID
		}
	}
	if secondJoinID == "" || secondJoinID == firstJoinID {
		t.Fatalf("expected fresh JoinID on rejoin, got %q (first %q)", secondJoinID, firstJoinID)
	}

	// The rejoined c1 leaves again with a transient Valkey failure and a retry.
	roomRepo.failDeleteCharRoom.Store(true)
	if _, err := svc.LeaveRoom(ctx, "c1", detail.Room.ID); err == nil {
		t.Fatal("expected transient Valkey DeleteCharacterRoom failure")
	}
	if _, err := svc.LeaveRoom(ctx, "c1", detail.Room.ID); err != nil {
		t.Fatalf("second leave retry failed: %v", err)
	}

	if len(settler.Requests()) != 2 {
		t.Fatalf("settler called %d times, want 2 (once per membership join)", len(settler.Requests()))
	}
	if hookCalls != 2 {
		t.Fatalf("postExitHook called %d times, want 2", hookCalls)
	}
	if settler.Requests()[0].ExitFatigue != 1 {
		t.Fatalf("1st exit request mismatch: %+v", settler.Requests()[0])
	}
	if settler.Requests()[1].ExitFatigue != 1 || settler.Requests()[1].BattleResult.RemainingHP["c1"] != 80 {
		t.Fatalf("2nd exit request mismatch: %+v", settler.Requests()[1])
	}
}

type faultRoomRepo struct {
	gvg.RoomRepository
	getCharErr error
	saveErr    error
	deleteErr  error
	admissions int
}

func (r *faultRoomRepo) Unwrap() gvg.RoomRepository { return r.RoomRepository }

func (r *faultRoomRepo) GetCharacterRoom(ctx context.Context, characterID string) (string, error) {
	if r.getCharErr != nil {
		return "", r.getCharErr
	}
	return r.RoomRepository.GetCharacterRoom(ctx, characterID)
}

func (r *faultRoomRepo) SaveRoom(ctx context.Context, room gvg.GvGRoom, members []gvg.GvGMember) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	return r.RoomRepository.SaveRoom(ctx, room, members)
}

func (r *faultRoomRepo) PublishAdmission(ctx context.Context, detail gvg.RoomDetail, member gvg.GvGMember) error {
	r.admissions++
	return r.RoomRepository.PublishAdmission(ctx, detail, member)
}

func (r *faultRoomRepo) DeleteRoom(ctx context.Context, id string) error {
	if r.deleteErr != nil {
		return r.deleteErr
	}
	return r.RoomRepository.DeleteRoom(ctx, id)
}

func TestAdmissionAbortsOnGetCharacterRoomError(t *testing.T) {
	ctx := context.Background()
	lookupErr := errors.New("valkey lookup timeout")
	base := gvg.NewMemoryRoomRepository()
	repo := &faultRoomRepo{RoomRepository: base, getCharErr: lookupErr}
	guilds := newMockGuildRepo()
	chars := newMockCharRepo()
	chars.characters["c1"] = createTestCharacter("c1", "Leader", 100, 0)
	chars.characters["c2"] = createTestCharacter("c2", "Joiner", 100, 0)
	guilds.guilds["g1"] = guild.Guild{ID: "g1", Name: "Crimson", Color: "#FF3333"}
	guilds.guilds["g2"] = guild.Guild{ID: "g2", Name: "Azure", Color: "#33CCFF"}
	guilds.charGuilds["c1"], guilds.charGuilds["c2"] = "g1", "g2"

	svc, err := gvg.NewService(repo, guilds, chars, gvgtest.WithStubs(), gvg.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svc.CreateRoom(ctx, "c1", gvg.CreateRoomRequest{Name: "ShouldAbort"}); !errors.Is(err, lookupErr) {
		t.Fatalf("CreateRoom error = %v, want %v", err, lookupErr)
	}
	if repo.admissions != 0 {
		t.Fatalf("CreateRoom published admissions on lookup failure: %d", repo.admissions)
	}

	// Valid room creation succeeds when GetCharacterRoom returns ErrRoomNotFound.
	repo.getCharErr = nil
	room, err := svc.CreateRoom(ctx, "c1", gvg.CreateRoomRequest{Name: "ValidRoom", MaxMembers: 4, TargetWins: 1})
	if err != nil {
		t.Fatalf("CreateRoom after recovery: %v", err)
	}
	repo.getCharErr = lookupErr
	if _, err := svc.JoinRoom(ctx, "c2", room.Room.ID, ""); !errors.Is(err, lookupErr) {
		t.Fatalf("JoinRoom error = %v, want %v", err, lookupErr)
	}
	if repo.admissions != 1 {
		t.Fatalf("expected only the successful creation to publish an admission, got %d", repo.admissions)
	}
}

func TestLeaveRoom_SaveFailurePreservesMappingAndBlocksSecondRoom(t *testing.T) {
	ctx := context.Background()
	base := gvg.NewMemoryRoomRepository()
	repo := &faultRoomRepo{RoomRepository: base}
	guilds := newMockGuildRepo()
	chars := newMockCharRepo()
	settler := &battletest.Settler{}
	claims := gvgtest.NewMemoryExitClaims()

	chars.characters["c1"] = createTestCharacter("c1", "Leader", 100, 0)
	chars.characters["c2"] = createTestCharacter("c2", "Member", 100, 0)
	guilds.guilds["g1"] = guild.Guild{ID: "g1", Name: "Crimson", Color: "#FF3333"}
	guilds.guilds["g2"] = guild.Guild{ID: "g2", Name: "Azure", Color: "#33CCFF"}
	guilds.charGuilds["c1"], guilds.charGuilds["c2"] = "g1", "g2"

	svc, err := gvg.NewService(
		repo, guilds, chars,
		gvgtest.WithStubs(),
		gvg.WithPostBattleSettler(settler),
		gvg.WithExitClaimRepository(claims),
		gvg.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatal(err)
	}

	room1, err := svc.CreateRoom(ctx, "c1", gvg.CreateRoomRequest{Name: "Room1", MaxMembers: 4, TargetWins: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.JoinRoom(ctx, "c2", room1.Room.ID, ""); err != nil {
		t.Fatal(err)
	}

	repo.saveErr = errors.New("valkey save failure")
	if _, err := svc.LeaveRoom(ctx, "c1", room1.Room.ID); err == nil {
		t.Fatal("expected SaveRoom failure on LeaveRoom")
	}
	repo.saveErr = nil

	// Mapping must remain intact so c1 cannot enter a second room while still in room1.
	if _, err := svc.CreateRoom(ctx, "c1", gvg.CreateRoomRequest{Name: "Room2"}); !errors.Is(err, gvg.ErrAlreadyInRoom) {
		t.Fatalf("CreateRoom while partial leave pending = %v, want ErrAlreadyInRoom", err)
	}

	// Retry LeaveRoom finishes room publication and mapping removal without repeating exit effects.
	if left, err := svc.LeaveRoom(ctx, "c1", room1.Room.ID); err != nil || left != (gvg.LeaveResult{RoomName: "Room1", NewLeader: "Member"}) {
		t.Fatalf("LeaveRoom retry = %+v, %v", left, err)
	}
	if len(settler.Requests()) != 1 {
		t.Fatalf("settler calls = %d, want 1", len(settler.Requests()))
	}
	detail, err := repo.GetRoom(ctx, room1.Room.ID)
	if err != nil {
		t.Fatalf("GetRoom failed: %v", err)
	}
	if detail.Room.LeaderCharacterID != "c2" || len(detail.Members) != 1 {
		t.Fatalf("unexpected room1 state after retry: %+v", detail)
	}
	if _, err := svc.GetCharacterRoom(ctx, "c1"); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatalf("expected c1 unmapped after retry, got %v", err)
	}
	if left, err := svc.LeaveRoom(ctx, "c2", room1.Room.ID); err != nil || left != (gvg.LeaveResult{}) {
		t.Fatalf("last leave = %+v, %v", left, err)
	}
}

func TestLeaveRoom_DeleteFailureAndMappingRetrySafety(t *testing.T) {
	ctx := context.Background()
	base := gvg.NewMemoryRoomRepository()
	delCharErr := errors.New("valkey delete char room failure")
	delCharWrap := &failingDeleteCharRoomRepo{RoomRepository: base, err: delCharErr}
	repo := &faultRoomRepo{RoomRepository: delCharWrap}
	guilds := newMockGuildRepo()
	chars := newMockCharRepo()
	settler := &battletest.Settler{}
	claims := gvgtest.NewMemoryExitClaims()

	chars.characters["c1"] = createTestCharacter("c1", "Leader", 100, 0)
	chars.characters["c2"] = createTestCharacter("c2", "Member", 100, 0)
	guilds.guilds["g1"] = guild.Guild{ID: "g1", Name: "Crimson", Color: "#FF3333"}
	guilds.guilds["g2"] = guild.Guild{ID: "g2", Name: "Azure", Color: "#33CCFF"}
	guilds.charGuilds["c1"], guilds.charGuilds["c2"] = "g1", "g2"

	svc, err := gvg.NewService(
		repo, guilds, chars,
		gvgtest.WithStubs(),
		gvg.WithPostBattleSettler(settler),
		gvg.WithExitClaimRepository(claims),
		gvg.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatal(err)
	}

	room1, err := svc.CreateRoom(ctx, "c1", gvg.CreateRoomRequest{Name: "Room1", MaxMembers: 4, TargetWins: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.JoinRoom(ctx, "c2", room1.Room.ID, ""); err != nil {
		t.Fatal(err)
	}

	// 1. DeleteCharacterRoom fails after SaveRoom removes c1; c2 also leaves (disbanding room1) before c1 retries.
	delCharWrap.failDeleteCharRoom.Store(true)
	if _, err := svc.LeaveRoom(ctx, "c1", room1.Room.ID); !errors.Is(err, delCharErr) {
		t.Fatalf("c1 LeaveRoom = %v, want %v", err, delCharErr)
	}
	// DeleteRoom fails for last member c2 -> mapping preserved -> retry succeeds.
	repo.deleteErr = errors.New("valkey delete room failure")
	if _, err := svc.LeaveRoom(ctx, "c2", room1.Room.ID); err == nil {
		t.Fatal("expected DeleteRoom failure")
	}
	repo.deleteErr = nil
	if _, err := svc.CreateRoom(ctx, "c2", gvg.CreateRoomRequest{Name: "Blocked"}); !errors.Is(err, gvg.ErrAlreadyInRoom) {
		t.Fatalf("c2 CreateRoom while DeleteRoom pending = %v, want ErrAlreadyInRoom", err)
	}
	if _, err := svc.LeaveRoom(ctx, "c2", room1.Room.ID); err != nil {
		t.Fatalf("c2 LeaveRoom retry failed: %v", err)
	}

	// Room1 is gone, c1 mapping still points to room1 -> c1 retry cleans mapping without ErrRoomNotFound.
	if _, err := svc.LeaveRoom(ctx, "c1", room1.Room.ID); err != nil {
		t.Fatalf("c1 LeaveRoom mapping retry after disband failed: %v", err)
	}
	if len(settler.Requests()) != 2 {
		t.Fatalf("settler calls = %d, want 2 (once each)", len(settler.Requests()))
	}

	// 2. c1 creates room2; stale DeleteCharacterRoom or LeaveRoom for room1 cannot delete room2's mapping.
	room2, err := svc.CreateRoom(ctx, "c1", gvg.CreateRoomRequest{Name: "Room2", MaxMembers: 4, TargetWins: 1})
	if err != nil {
		t.Fatalf("c1 CreateRoom(room2) failed: %v", err)
	}
	if err := base.DeleteCharacterRoom(ctx, "c1", room1.Room.ID); err != nil {
		t.Fatalf("stale DeleteCharacterRoom(room1): %v", err)
	}
	if _, err := svc.LeaveRoom(ctx, "c1", room1.Room.ID); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatalf("stale LeaveRoom(room1) = %v, want ErrRoomNotFound", err)
	}
	if got, err := base.GetCharacterRoom(ctx, "c1"); err != nil || got != room2.Room.ID {
		t.Fatalf("room2 mapping corrupted: got=%q err=%v want=%q", got, err, room2.Room.ID)
	}

	// 3. Last member DeleteCharacterRoom failure after DeleteRoom -> retry succeeds cleanly.
	delCharWrap.failDeleteCharRoom.Store(true)
	if _, err := svc.LeaveRoom(ctx, "c1", room2.Room.ID); !errors.Is(err, delCharErr) {
		t.Fatalf("c1 LeaveRoom(room2) = %v, want %v", err, delCharErr)
	}
	if _, err := svc.CreateRoom(ctx, "c1", gvg.CreateRoomRequest{Name: "Blocked3"}); !errors.Is(err, gvg.ErrAlreadyInRoom) {
		t.Fatalf("c1 CreateRoom while mapping cleanup pending = %v, want ErrAlreadyInRoom", err)
	}
	if _, err := svc.LeaveRoom(ctx, "c1", room2.Room.ID); err != nil {
		t.Fatalf("c1 LeaveRoom(room2) mapping retry failed: %v", err)
	}
	if _, err := svc.GetCharacterRoom(ctx, "c1"); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatalf("expected c1 unmapped, got %v", err)
	}
	if len(settler.Requests()) != 3 {
		t.Fatalf("settler calls = %d, want 3", len(settler.Requests()))
	}
}

func TestGvGLeaveRecoveryReporting(t *testing.T) {
	ctx := context.Background()

	newHarness := func(now time.Time) (*gvg.Service, *faultRoomRepo, *failingDeleteCharRoomRepo, string, *[]gvg.RecoveredLeave) {
		base := gvg.NewMemoryRoomRepository()
		delCharWrap := &failingDeleteCharRoomRepo{RoomRepository: base, err: errors.New("valkey delete char failure")}
		repo := &faultRoomRepo{RoomRepository: delCharWrap}
		guilds := newMockGuildRepo()
		chars := newMockCharRepo()

		c1 := createTestCharacter("c1", "Leader", 100, 0)
		c1.Color = "#FF3333"
		c2 := createTestCharacter("c2", "Ally", 100, 0)
		c2.Color = "#33CCFF"
		c3 := createTestCharacter("c3", "Enemy", 100, 0)
		c3.Color = "#33FF33"
		chars.characters["c1"], chars.characters["c2"], chars.characters["c3"] = c1, c2, c3
		guilds.guilds["g1"] = guild.Guild{ID: "g1", Name: "Crimson", Color: "#FF3333"}
		guilds.guilds["g2"] = guild.Guild{ID: "g2", Name: "Azure", Color: "#33CCFF"}
		guilds.charGuilds["c1"], guilds.charGuilds["c2"], guilds.charGuilds["c3"] = "g1", "g1", "g2"

		svc, err := gvg.NewService(
			repo, guilds, chars,
			gvgtest.WithStubs(),
			gvg.WithClock(func() time.Time { return now }),
			gvg.WithTransactionProvider(txtest.Passthrough{}),
		)
		if err != nil {
			t.Fatal(err)
		}
		var recovered []gvg.RecoveredLeave
		svc.SetRecoveredLeaveHook(func(_ context.Context, left gvg.RecoveredLeave) {
			recovered = append(recovered, left)
		})
		room, err := svc.CreateRoom(ctx, "c1", gvg.CreateRoomRequest{Name: "TestWar", MaxMembers: 4, TargetWins: 1})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.JoinRoom(ctx, "c2", room.Room.ID, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.JoinRoom(ctx, "c3", room.Room.ID, ""); err != nil {
			t.Fatal(err)
		}
		return svc, repo, delCharWrap, room.Room.ID, &recovered
	}

	t.Run("own retry after SaveRoom failure returns LeaveResult once without invoking hook", func(t *testing.T) {
		now := time.Unix(1_700_000_000, 0).UTC()
		svc, repo, _, roomID, recovered := newHarness(now)
		repo.saveErr = errors.New("save failure")
		if _, err := svc.LeaveRoom(ctx, "c1", roomID); err == nil {
			t.Fatal("expected SaveRoom failure")
		}
		repo.saveErr = nil

		res, err := svc.LeaveRoom(ctx, "c1", roomID)
		if err != nil || res != (gvg.LeaveResult{RoomName: "TestWar", NewLeader: "Ally"}) || len(*recovered) != 0 {
			t.Fatalf("own retry = %+v, %v, recovered=%+v", res, err, *recovered)
		}
		if _, err := svc.LeaveRoom(ctx, "c1", roomID); !errors.Is(err, gvg.ErrCharacterNotInRoom) || len(*recovered) != 0 {
			t.Fatalf("second retry = %v, recovered=%+v", err, *recovered)
		}
	})

	t.Run("another member's LeaveRoom recovers pending departure via hook while returning only its own result", func(t *testing.T) {
		now := time.Unix(1_700_000_000, 0).UTC()
		svc, repo, _, roomID, recovered := newHarness(now)
		repo.saveErr = errors.New("save failure")
		if _, err := svc.LeaveRoom(ctx, "c1", roomID); err == nil {
			t.Fatal("expected SaveRoom failure")
		}
		repo.saveErr = nil

		res, err := svc.LeaveRoom(ctx, "c2", roomID)
		if err != nil || res != (gvg.LeaveResult{RoomName: "TestWar", NewLeader: "Enemy"}) {
			t.Fatalf("c2 LeaveRoom = %+v, %v", res, err)
		}
		want := []gvg.RecoveredLeave{{
			RoomID:     roomID,
			RoomName:   "TestWar",
			ActorID:    "c1",
			ActorName:  "Leader",
			ActorColor: "#FF3333",
			NewLeader:  "Ally",
			OccurredAt: now,
		}}
		if !slices.Equal(*recovered, want) {
			t.Fatalf("recovered = %+v, want %+v", *recovered, want)
		}
		if err := svc.RenewRoom(ctx, roomID, "c3", nil); err != nil || len(*recovered) != 1 {
			t.Fatalf("RenewRoom after recovery: err=%v recovered=%+v", err, *recovered)
		}
	})

	t.Run("non-leader leave recovered by RenewRoom omits NewLeader", func(t *testing.T) {
		now := time.Unix(1_700_000_000, 0).UTC()
		svc, repo, _, roomID, recovered := newHarness(now)
		repo.saveErr = errors.New("save failure")
		if _, err := svc.LeaveRoom(ctx, "c2", roomID); err == nil {
			t.Fatal("expected SaveRoom failure")
		}
		repo.saveErr = nil

		if err := svc.RenewRoom(ctx, roomID, "c1", nil); err != nil {
			t.Fatalf("RenewRoom: %v", err)
		}
		want := []gvg.RecoveredLeave{{
			RoomID:     roomID,
			RoomName:   "TestWar",
			ActorID:    "c2",
			ActorName:  "Ally",
			ActorColor: "#33CCFF",
			OccurredAt: now,
		}}
		if !slices.Equal(*recovered, want) {
			t.Fatalf("recovered = %+v, want %+v", *recovered, want)
		}
	})

	t.Run("DeleteCharacterRoom failure after SaveRoom emits hook once and retry returns empty LeaveResult", func(t *testing.T) {
		now := time.Unix(1_700_000_000, 0).UTC()
		svc, _, delCharWrap, roomID, recovered := newHarness(now)
		delCharWrap.failDeleteCharRoom.Store(true)
		if _, err := svc.LeaveRoom(ctx, "c1", roomID); err == nil {
			t.Fatal("expected DeleteCharacterRoom failure")
		}
		want := []gvg.RecoveredLeave{{
			RoomID:     roomID,
			RoomName:   "TestWar",
			ActorID:    "c1",
			ActorName:  "Leader",
			ActorColor: "#FF3333",
			NewLeader:  "Ally",
			OccurredAt: now,
		}}
		if !slices.Equal(*recovered, want) {
			t.Fatalf("recovered after DeleteCharacterRoom failure = %+v, want %+v", *recovered, want)
		}
		retryRes, err := svc.LeaveRoom(ctx, "c1", roomID)
		if err != nil || retryRes != (gvg.LeaveResult{}) || len(*recovered) != 1 {
			t.Fatalf("retry after DeleteCharacterRoom failure = %+v, %v, recovered=%+v", retryRes, err, *recovered)
		}
	})

	t.Run("last-member disband recovery emits nothing", func(t *testing.T) {
		now := time.Unix(1_700_000_000, 0).UTC()
		svc, repo, _, roomID, recovered := newHarness(now)
		if _, err := svc.LeaveRoom(ctx, "c3", roomID); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.LeaveRoom(ctx, "c2", roomID); err != nil {
			t.Fatal(err)
		}
		repo.deleteErr = errors.New("delete failure")
		if _, err := svc.LeaveRoom(ctx, "c1", roomID); err == nil {
			t.Fatal("expected DeleteRoom failure")
		}
		repo.deleteErr = nil
		if res, err := svc.LeaveRoom(ctx, "c1", roomID); err != nil || res != (gvg.LeaveResult{}) || len(*recovered) != 0 {
			t.Fatalf("last-member retry = %+v, %v, recovered=%+v", res, err, *recovered)
		}
	})
}
