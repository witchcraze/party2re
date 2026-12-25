package pvp_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/testutil/pvptest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type recordingSettler struct {
	requests []battle.ApplyPostBattleRequest
	err      error
}

func (r *recordingSettler) ApplyPostBattleResult(_ context.Context, req battle.ApplyPostBattleRequest) (battle.ApplyPostBattleResponse, error) {
	if r.err != nil {
		return battle.ApplyPostBattleResponse{}, r.err
	}
	r.requests = append(r.requests, req)
	return battle.ApplyPostBattleResponse{}, nil
}

type recordingActionWait struct {
	waits map[string]time.Time
	err   error
}

func (r *recordingActionWait) ImposeActionWaitUntil(_ context.Context, characterID string, until time.Time) error {
	if r.err != nil {
		return r.err
	}
	if r.waits == nil {
		r.waits = make(map[string]time.Time)
	}
	r.waits[characterID] = until
	return nil
}

type failingRoomRepo struct {
	pvp.RoomRepository
	failDeleteRoom bool
	failDeleteChar bool
	failSaveRoom   bool
	beforeLock     func()
}

func (r *failingRoomRepo) WithRoomLock(ctx context.Context, roomID string, fn func(context.Context) error) error {
	if r.beforeLock != nil {
		fnBefore := r.beforeLock
		r.beforeLock = nil
		fnBefore()
	}
	return r.RoomRepository.WithRoomLock(ctx, roomID, fn)
}

func (r *failingRoomRepo) SaveRoom(ctx context.Context, room pvp.ColosseumRoom, members []pvp.RoomMember) error {
	if r.failSaveRoom {
		return errors.New("save room failure")
	}
	return r.RoomRepository.SaveRoom(ctx, room, members)
}

func (r *failingRoomRepo) DeleteRoom(ctx context.Context, id string) error {
	if r.failDeleteRoom {
		return errors.New("delete room failure")
	}
	return r.RoomRepository.DeleteRoom(ctx, id)
}

func (r *failingRoomRepo) DeleteCharacterRoom(ctx context.Context, characterID, roomID string) error {
	if r.failDeleteChar {
		return errors.New("delete character room failure")
	}
	return r.RoomRepository.DeleteCharacterRoom(ctx, characterID, roomID)
}

func TestPvPLeaveSideEffects(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("pre-start leave calls settler with round 0 fatigue and postExitHook", func(t *testing.T) {
		charRepo := newMockCharRepo()
		roomRepo := newMemoryRoomRepository()
		settler := &recordingSettler{}
		var hookCalls []string
		svc, err := pvp.NewService(
			roomRepo, charRepo,
			pvp.WithTransitionRepository(pvptest.NewMemoryTransitionRepository()),
			pvp.WithPostBattleSettler(settler),
			pvp.WithTransactionProvider(txtest.Passthrough{}),
		)
		if err != nil {
			t.Fatal(err)
		}
		svc.SetPostExitHook(func(_ context.Context, characterID string) (*pvp.DeliveryOutcome, error) {
			hookCalls = append(hookCalls, characterID)
			return &pvp.DeliveryOutcome{ItemName: "soup", Paid: true}, nil
		})
		c1 := createTestCharacter("c1", "Alice", 500)
		c1.Stats.HP, c1.Stats.MP, c1.Stats.MaxMP = 80, 12, 30
		charRepo.add(c1)

		room, err := svc.CreateRoom(ctx, c1.ID, pvp.CreateRoomRequest{Name: "PreStart", Bet: 50})
		if err != nil {
			t.Fatal(err)
		}
		res, err := svc.LeaveRoom(ctx, c1.ID, room.Room.ID)
		if err != nil {
			t.Fatalf("LeaveRoom: %v", err)
		}
		if res.RefundedBet != 50 || res.Delivery == nil || res.Delivery.ItemName != "soup" || !res.Delivery.Paid {
			t.Fatalf("LeaveRoom result = %+v", res)
		}
		if len(settler.requests) != 1 {
			t.Fatalf("settler calls = %d, want 1", len(settler.requests))
		}
		req := settler.requests[0]
		if req.ExitFatigue != 1 || !req.PreserveEarnedRewards {
			t.Fatalf("unexpected settler request: %+v", req)
		}
		if req.BattleResult.RemainingHP[c1.ID] != 80 || req.BattleResult.RemainingMP[c1.ID] != 12 {
			t.Fatalf("unexpected vitality copyback: HP=%v MP=%v", req.BattleResult.RemainingHP, req.BattleResult.RemainingMP)
		}
		if !slices.Equal(hookCalls, []string{c1.ID}) {
			t.Fatalf("postExitHook calls = %v", hookCalls)
		}
		got, _ := charRepo.FindByID(ctx, c1.ID)
		if got.Money != 500 {
			t.Fatalf("expected bet refunded to 500, got %d", got.Money)
		}
	})

	t.Run("reports the room and the new leader while members remain", func(t *testing.T) {
		charRepo := newMockCharRepo()
		svc, err := pvp.NewService(newMemoryRoomRepository(), charRepo,
			pvp.WithTransitionRepository(pvptest.NewMemoryTransitionRepository()), pvp.WithPostBattleSettler(&recordingSettler{}), pvp.WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatal(err)
		}
		for id, name := range map[string]string{"c1": "Alice", "c2": "Bob", "c3": "Carol"} {
			charRepo.add(createTestCharacter(id, name, 500))
		}
		room, err := svc.CreateRoom(ctx, "c1", pvp.CreateRoomRequest{Name: "Arena", Bet: 50, MaxMembers: 4})
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"c2", "c3"} {
			if _, err := svc.JoinRoom(ctx, id, room.Room.ID, ""); err != nil {
				t.Fatal(err)
			}
		}
		for _, want := range []struct {
			id  string
			res pvp.LeaveResult
		}{
			{"c1", pvp.LeaveResult{RefundedBet: 50, RoomName: "Arena", NewLeader: "Bob"}},
			{"c1", pvp.LeaveResult{}}, // Already applied.
			{"c3", pvp.LeaveResult{RefundedBet: 50, RoomName: "Arena"}},
			{"c2", pvp.LeaveResult{RefundedBet: 50}},
		} {
			if got, err := svc.LeaveRoom(ctx, want.id, room.Room.ID); err != nil || got != want.res {
				t.Fatalf("LeaveRoom(%s) = %+v, %v; want %+v", want.id, got, err, want.res)
			}
		}
	})

	t.Run("timeout and missing-room abandon do not apply exit fatigue or hooks", func(t *testing.T) {
		now := time.Unix(1_700_000_000, 0).UTC()
		charRepo := newMockCharRepo()
		roomRepo := newMemoryRoomRepository()
		settler := &recordingSettler{}
		hookCalls := 0
		timers := &stubTimerService{}
		svc, err := pvp.NewService(
			roomRepo, charRepo,
			pvp.WithTransitionRepository(pvptest.NewMemoryTransitionRepository()),
			pvp.WithPostBattleSettler(settler),
			pvp.WithTimerService(timers),
			pvp.WithClock(func() time.Time { return now }),
			pvp.WithTransactionProvider(txtest.Passthrough{}),
		)
		if err != nil {
			t.Fatal(err)
		}
		svc.SetPostExitHook(func(context.Context, string) (*pvp.DeliveryOutcome, error) { hookCalls++; return nil, nil })
		c1 := createTestCharacter("c1", "Alice", 500)
		charRepo.add(c1)
		room, _ := svc.CreateRoom(ctx, c1.ID, pvp.CreateRoomRequest{Name: "Lost", Bet: 50})
		_ = roomRepo.DeleteRoom(ctx, room.Room.ID)
		if _, err := svc.LeaveRoom(ctx, c1.ID, room.Room.ID); err != nil {
			t.Fatalf("abandonLostRoom: %v", err)
		}
		if len(settler.requests) != 0 || hookCalls != 0 {
			t.Fatalf("abandonLostRoom must not run exit side-effects: settler=%d hook=%d", len(settler.requests), hookCalls)
		}

		c2 := createTestCharacter("c2", "Bob", 500)
		charRepo.add(c2)
		room2, _ := svc.CreateRoom(ctx, c2.ID, pvp.CreateRoomRequest{Name: "Timeout", Bet: 50})
		now = now.Add(pvp.InactivityTimeout + time.Second)
		if _, err := svc.LeaveRoom(ctx, c2.ID, room2.Room.ID); err != nil {
			t.Fatalf("timeout LeaveRoom: %v", err)
		}
		if len(settler.requests) != 0 || hookCalls != 0 {
			t.Fatalf("timeout must not run exit side-effects: settler=%d hook=%d", len(settler.requests), hookCalls)
		}
	})
}

func TestPvPKickMember(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("leader kick removes target without bet refund or exit hooks and sets 60s wait", func(t *testing.T) {
		now := time.Unix(1_700_000_000, 0).UTC()
		charRepo := newMockCharRepo()
		roomRepo := newMemoryRoomRepository()
		settler := &recordingSettler{}
		waits := &recordingActionWait{}
		hookCalls := 0
		svc, err := pvp.NewService(
			roomRepo, charRepo,
			pvp.WithTransitionRepository(pvptest.NewMemoryTransitionRepository()),
			pvp.WithPostBattleSettler(settler),
			pvp.WithClock(func() time.Time { return now }),
			pvp.WithActionWait(waits),
			pvp.WithTransactionProvider(txtest.Passthrough{}),
		)
		if err != nil {
			t.Fatal(err)
		}
		svc.SetPostExitHook(func(context.Context, string) (*pvp.DeliveryOutcome, error) { hookCalls++; return nil, nil })
		leader := createTestCharacter("c1", "Alice", 500)
		peer := createTestCharacter("c2", "Bob", 500)
		outsider := createTestCharacter("c3", "Carol", 500)
		charRepo.add(leader)
		charRepo.add(peer)
		charRepo.add(outsider)

		room, _ := svc.CreateRoom(ctx, leader.ID, pvp.CreateRoomRequest{Name: "Lobby", Bet: 100})
		_, _ = svc.JoinRoom(ctx, peer.ID, room.Room.ID, "")

		if _, err := svc.KickMember(ctx, room.Room.ID, peer.ID, leader.ID); !errors.Is(err, pvp.ErrNotRoomLeader) {
			t.Fatalf("non-leader kick = %v, want ErrNotRoomLeader", err)
		}
		if _, err := svc.KickMember(ctx, room.Room.ID, leader.ID, leader.ID); !errors.Is(err, pvp.ErrCannotKickSelf) {
			t.Fatalf("self-kick = %v, want ErrCannotKickSelf", err)
		}
		if _, err := svc.KickMember(ctx, room.Room.ID, leader.ID, outsider.ID); !errors.Is(err, pvp.ErrCharacterNotInRoom) {
			t.Fatalf("outsider kick = %v, want ErrCharacterNotInRoom", err)
		}

		res, err := svc.KickMember(ctx, room.Room.ID, leader.ID, peer.ID)
		if err != nil {
			t.Fatalf("KickMember: %v", err)
		}
		if res.RoomName != "Lobby" || res.LeaderName != "Alice" || res.TargetName != "Bob" {
			t.Fatalf("KickResult = %+v, want RoomName=Lobby LeaderName=Alice TargetName=Bob", res)
		}

		gotPeer, _ := charRepo.FindByID(ctx, peer.ID)
		if gotPeer.Money != 400 || gotPeer.Tired != 0 {
			t.Fatalf("kicked peer must keep no refund and 0 fatigue, got money=%d tired=%d", gotPeer.Money, gotPeer.Tired)
		}
		if len(settler.requests) != 0 || hookCalls != 0 {
			t.Fatalf("kick must not trigger exit side-effects: settler=%d hook=%d", len(settler.requests), hookCalls)
		}
		if !waits.waits[peer.ID].Equal(now.Add(pvp.KickActionWait)) {
			t.Fatalf("peer wait = %v, want %v", waits.waits[peer.ID], now.Add(pvp.KickActionWait))
		}
		detail, err := roomRepo.GetRoom(ctx, room.Room.ID)
		if err != nil || len(detail.Members) != 1 || detail.Room.PrizePool != 200 {
			t.Fatalf("expected prize pool 200 and 1 member, got %+v err=%v", detail, err)
		}
		if claim, err := svc.GetCharacterClaim(ctx, peer.ID); err != nil || claim != "" {
			t.Fatalf("expected peer claim released, got %q err=%v", claim, err)
		}
		if _, err := svc.GetCharacterRoom(ctx, peer.ID); !errors.Is(err, pvp.ErrRoomNotFound) {
			t.Fatalf("expected peer GetCharacterRoom ErrRoomNotFound, got %v", err)
		}
		if _, err := svc.LeaveRoom(ctx, peer.ID, room.Room.ID); !errors.Is(err, pvp.ErrCharacterNotInRoom) {
			t.Fatalf("kicked peer LeaveRoom = %v, want ErrCharacterNotInRoom", err)
		}
	})

	t.Run("kick retry after a pending wait failure replays the target name", func(t *testing.T) {
		charRepo := newMockCharRepo()
		waits := &recordingActionWait{err: errors.New("wait store down")}
		svc, _ := pvp.NewService(
			newMemoryRoomRepository(), charRepo,
			pvp.WithTransitionRepository(pvptest.NewMemoryTransitionRepository()),
			pvp.WithActionWait(waits),
			pvp.WithTransactionProvider(txtest.Passthrough{}),
		)
		c1 := createTestCharacter("c1", "Alice", 500)
		c2 := createTestCharacter("c2", "Bob", 500)
		charRepo.add(c1)
		charRepo.add(c2)
		room, _ := svc.CreateRoom(ctx, c1.ID, pvp.CreateRoomRequest{Name: "Replay", Bet: 50})
		_, _ = svc.JoinRoom(ctx, c2.ID, room.Room.ID, "")
		if _, err := svc.KickMember(ctx, room.Room.ID, c1.ID, c2.ID); err == nil {
			t.Fatal("expected KickMember error when wait write fails")
		}
		waits.err = nil
		res, err := svc.KickMember(ctx, room.Room.ID, c1.ID, c2.ID)
		if err != nil || res.TargetName != "Bob" || res.RoomName != "Replay" {
			t.Fatalf("replayed KickMember = %+v, %v", res, err)
		}
	})

	t.Run("pending kick wait failure preserves claim and recovers via RecoverCharacterDeparture", func(t *testing.T) {
		now := time.Unix(1_700_000_000, 0).UTC()
		charRepo := newMockCharRepo()
		baseRooms := newMemoryRoomRepository()
		rooms := &failingRoomRepo{RoomRepository: baseRooms}
		waits := &recordingActionWait{err: errors.New("wait store down")}
		svc, _ := pvp.NewService(
			rooms, charRepo,
			pvp.WithTransitionRepository(pvptest.NewMemoryTransitionRepository()),
			pvp.WithClock(func() time.Time { return now }),
			pvp.WithActionWait(waits),
			pvp.WithTransactionProvider(txtest.Passthrough{}),
		)
		c1 := createTestCharacter("c1", "Alice", 500)
		c2 := createTestCharacter("c2", "Bob", 500)
		charRepo.add(c1)
		charRepo.add(c2)
		room, _ := svc.CreateRoom(ctx, c1.ID, pvp.CreateRoomRequest{Name: "Recover", Bet: 50})
		_, _ = svc.JoinRoom(ctx, c2.ID, room.Room.ID, "")

		if _, err := svc.KickMember(ctx, room.Room.ID, c1.ID, c2.ID); err == nil {
			t.Fatal("expected KickMember error when wait write fails")
		}
		if claim, err := svc.GetCharacterClaim(ctx, c2.ID); err != nil || claim != room.Room.ID {
			t.Fatalf("claim must remain reserved until wait write succeeds: %q %v", claim, err)
		}
		if pending, err := svc.HasPendingKickWait(ctx, c2.ID); err != nil || !pending {
			t.Fatalf("HasPendingKickWait = %v, %v; want true", pending, err)
		}
		// Simulate stale reverse mapping (DeleteCharacterRoom hadn't completed or raced): GetCharacterRoom must not fail membership mismatch.
		if _, err := svc.GetCharacterRoom(ctx, c2.ID); !errors.Is(err, pvp.ErrRoomNotFound) {
			t.Fatalf("GetCharacterRoom after SaveRoom = %v, want ErrRoomNotFound", err)
		}

		waits.err = nil
		if err := svc.RecoverCharacterDeparture(ctx, c2.ID); err != nil {
			t.Fatalf("RecoverCharacterDeparture: %v", err)
		}
		if !waits.waits[c2.ID].Equal(now.Add(pvp.KickActionWait)) {
			t.Fatalf("recovered wait = %v, want %v", waits.waits[c2.ID], now.Add(pvp.KickActionWait))
		}
		if claim, err := svc.GetCharacterClaim(ctx, c2.ID); err != nil || claim != "" {
			t.Fatalf("expected claim released after recovery, got %q err=%v", claim, err)
		}
	})
}

type stubTimerService struct{}

func (stubTimerService) ExtendLockUntil(context.Context, string, string, time.Time) error {
	return nil
}
func (stubTimerService) IsLocked(context.Context, string, string) (bool, error) { return false, nil }

func TestPvPLeaveRecoveryReporting(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	newHarness := func(now time.Time, extraOpts ...pvp.Option) (*pvp.Service, *failingRoomRepo, *mockCharRepo, *[]pvp.RecoveredLeave) {
		charRepo := newMockCharRepo()
		rooms := &failingRoomRepo{RoomRepository: newMemoryRoomRepository()}
		opts := append([]pvp.Option{
			pvp.WithTransactionProvider(txtest.Passthrough{}),
			pvp.WithTransitionRepository(pvptest.NewMemoryTransitionRepository()),
			pvp.WithPostBattleSettler(&recordingSettler{}),
			pvp.WithClock(func() time.Time { return now }),
		}, extraOpts...)
		svc, err := pvp.NewService(rooms, charRepo, opts...)
		if err != nil {
			t.Fatal(err)
		}
		var recovered []pvp.RecoveredLeave
		svc.SetRecoveredLeaveHook(func(_ context.Context, left pvp.RecoveredLeave) {
			recovered = append(recovered, left)
		})
		for id, pair := range map[string][2]string{
			"c1": {"Alice", "#FF3333"},
			"c2": {"Bob", "#33CCFF"},
			"c3": {"Carol", "#33FF33"},
		} {
			c := createTestCharacter(id, pair[0], 500)
			c.Color = pair[1]
			charRepo.add(c)
		}
		return svc, rooms, charRepo, &recovered
	}

	t.Run("own retry after SaveRoom failure returns LeaveResult once without invoking hook", func(t *testing.T) {
		now := time.Unix(1_700_000_000, 0).UTC()
		svc, rooms, _, recovered := newHarness(now)
		room, _ := svc.CreateRoom(ctx, "c1", pvp.CreateRoomRequest{Name: "Arena", Bet: 50, MaxMembers: 4})
		_, _ = svc.JoinRoom(ctx, "c2", room.Room.ID, "")

		rooms.failSaveRoom = true
		if _, err := svc.LeaveRoom(ctx, "c1", room.Room.ID); err == nil {
			t.Fatal("expected SaveRoom failure")
		}
		rooms.failSaveRoom = false

		res, err := svc.LeaveRoom(ctx, "c1", room.Room.ID)
		if err != nil || res != (pvp.LeaveResult{RoomName: "Arena", NewLeader: "Bob"}) {
			t.Fatalf("own retry = %+v, %v; want RoomName=Arena NewLeader=Bob", res, err)
		}
		if len(*recovered) != 0 {
			t.Fatalf("own retry must not invoke recovered hook: %+v", *recovered)
		}
		res2, err := svc.LeaveRoom(ctx, "c1", room.Room.ID)
		if err != nil || res2 != (pvp.LeaveResult{}) || len(*recovered) != 0 {
			t.Fatalf("second retry = %+v, %v, recovered=%+v", res2, err, *recovered)
		}
	})

	t.Run("another command recovery invokes hook once with leaver facts", func(t *testing.T) {
		now := time.Unix(1_700_000_000, 0).UTC()
		svc, rooms, _, recovered := newHarness(now)
		room, _ := svc.CreateRoom(ctx, "c1", pvp.CreateRoomRequest{Name: "Arena", Bet: 50, MaxMembers: 4})
		_, _ = svc.JoinRoom(ctx, "c2", room.Room.ID, "")
		_, _ = svc.JoinRoom(ctx, "c3", room.Room.ID, "")

		rooms.failSaveRoom = true
		if _, err := svc.LeaveRoom(ctx, "c1", room.Room.ID); err == nil {
			t.Fatal("expected SaveRoom failure")
		}
		rooms.failSaveRoom = false

		// c2 leaves while c3 stays; only c2's leave is in c2's LeaveResult, while c1's is reported via hook.
		res, err := svc.LeaveRoom(ctx, "c2", room.Room.ID)
		if err != nil || res != (pvp.LeaveResult{RefundedBet: 50, RoomName: "Arena", NewLeader: "Carol"}) {
			t.Fatalf("c2 LeaveRoom = %+v, %v", res, err)
		}
		want := []pvp.RecoveredLeave{{
			RoomID:     room.Room.ID,
			RoomName:   "Arena",
			ActorID:    "c1",
			ActorName:  "Alice",
			ActorColor: "#FF3333",
			NewLeader:  "Bob",
			OccurredAt: now,
		}}
		if !slices.Equal(*recovered, want) {
			t.Fatalf("recovered = %+v, want %+v", *recovered, want)
		}

		// Original leaver retry and further SelectTeam add nothing.
		if retryRes, err := svc.LeaveRoom(ctx, "c1", room.Room.ID); !errors.Is(err, pvp.ErrCharacterNotInRoom) || retryRes != (pvp.LeaveResult{}) {
			t.Fatalf("c1 retry = %+v, %v; want ErrCharacterNotInRoom", retryRes, err)
		}
		if _, err := svc.SelectTeam(ctx, "c3", room.Room.ID, pvp.ColorRed); err != nil {
			t.Fatalf("c3 SelectTeam: %v", err)
		}
		if len(*recovered) != 1 {
			t.Fatalf("hook called more than once: %+v", *recovered)
		}
	})

	t.Run("non-leader leave recovered by SelectTeam omits NewLeader", func(t *testing.T) {
		now := time.Unix(1_700_000_000, 0).UTC()
		svc, rooms, _, recovered := newHarness(now)
		room, _ := svc.CreateRoom(ctx, "c1", pvp.CreateRoomRequest{Name: "Arena", Bet: 50, MaxMembers: 4})
		_, _ = svc.JoinRoom(ctx, "c2", room.Room.ID, "")

		rooms.failSaveRoom = true
		if _, err := svc.LeaveRoom(ctx, "c2", room.Room.ID); err == nil {
			t.Fatal("expected SaveRoom failure")
		}
		rooms.failSaveRoom = false

		if _, err := svc.SelectTeam(ctx, "c1", room.Room.ID, pvp.ColorRed); err != nil {
			t.Fatalf("SelectTeam: %v", err)
		}
		want := []pvp.RecoveredLeave{{
			RoomID:     room.Room.ID,
			RoomName:   "Arena",
			ActorID:    "c2",
			ActorName:  "Bob",
			ActorColor: "#33CCFF",
			OccurredAt: now,
		}}
		if !slices.Equal(*recovered, want) {
			t.Fatalf("recovered = %+v, want %+v", *recovered, want)
		}
		if retryRes, err := svc.LeaveRoom(ctx, "c2", room.Room.ID); !errors.Is(err, pvp.ErrCharacterNotInRoom) || retryRes != (pvp.LeaveResult{}) || len(*recovered) != 1 {
			t.Fatalf("c2 retry after SelectTeam = %+v, %v, recovered=%+v", retryRes, err, *recovered)
		}
	})

	t.Run("last-member disband recovery reports nothing", func(t *testing.T) {
		now := time.Unix(1_700_000_000, 0).UTC()
		svc, rooms, _, recovered := newHarness(now)
		room, _ := svc.CreateRoom(ctx, "c1", pvp.CreateRoomRequest{Name: "Solo", Bet: 50, MaxMembers: 4})

		rooms.failDeleteRoom = true
		if _, err := svc.LeaveRoom(ctx, "c1", room.Room.ID); err == nil {
			t.Fatal("expected DeleteRoom failure")
		}
		rooms.failDeleteRoom = false

		res, err := svc.LeaveRoom(ctx, "c1", room.Room.ID)
		if err != nil || res != (pvp.LeaveResult{}) || len(*recovered) != 0 {
			t.Fatalf("disband retry = %+v, %v, recovered=%+v", res, err, *recovered)
		}
	})

	t.Run("Transition JSON round-trip preserves Leave", func(t *testing.T) {
		now := time.Unix(1_700_000_000, 0).UTC()
		orig := pvp.Transition{
			Version: 2,
			Kind:    pvp.TransitionLeave,
			ActorID: "c1",
			Leave: &pvp.RecoveredLeave{
				RoomID: "r1", RoomName: "Arena", ActorID: "c1", ActorName: "Alice", ActorColor: "#FF3333", NewLeader: "Bob", OccurredAt: now,
			},
		}
		raw, err := json.Marshal(orig)
		if err != nil {
			t.Fatal(err)
		}
		var decoded pvp.Transition
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
		if decoded.Leave == nil || *decoded.Leave != *orig.Leave {
			t.Fatalf("decoded Leave = %+v, want %+v", decoded.Leave, orig.Leave)
		}
	})

	t.Run("RecoverCharacterDeparture notifies when pending kick is replaced by pending leave before lock", func(t *testing.T) {
		now := time.Unix(1_700_000_000, 0).UTC()
		waits := &recordingActionWait{err: errors.New("wait down")}
		svc, rooms, _, recovered := newHarness(now, pvp.WithActionWait(waits))

		room, _ := svc.CreateRoom(ctx, "c1", pvp.CreateRoomRequest{Name: "Arena", Bet: 50, MaxMembers: 4})
		_, _ = svc.JoinRoom(ctx, "c2", room.Room.ID, "")
		_, _ = svc.JoinRoom(ctx, "c3", room.Room.ID, "")

		if _, err := svc.KickMember(ctx, room.Room.ID, "c1", "c2"); err == nil {
			t.Fatal("expected KickMember wait failure")
		}

		rooms.beforeLock = func() {
			waits.err = nil
			if _, err := svc.KickMember(ctx, room.Room.ID, "c1", "c2"); err != nil {
				t.Errorf("concurrent KickMember completion failed: %v", err)
			}
			rooms.failSaveRoom = true
			if _, err := svc.LeaveRoom(ctx, "c1", room.Room.ID); err == nil {
				t.Error("expected concurrent LeaveRoom SaveRoom failure")
			}
			rooms.failSaveRoom = false
		}

		if err := svc.RecoverCharacterDeparture(ctx, "c2"); err != nil {
			t.Fatalf("RecoverCharacterDeparture: %v", err)
		}
		want := []pvp.RecoveredLeave{{
			RoomID:     room.Room.ID,
			RoomName:   "Arena",
			ActorID:    "c1",
			ActorName:  "Alice",
			ActorColor: "#FF3333",
			NewLeader:  "Carol",
			OccurredAt: now,
		}}
		if !slices.Equal(*recovered, want) {
			t.Fatalf("recovered = %+v, want %+v", *recovered, want)
		}
		detail, err := rooms.GetRoom(ctx, room.Room.ID)
		if err != nil || len(detail.Members) != 1 || detail.Room.LeaderCharacterID != "c3" {
			t.Fatalf("unexpected room after recovery: %+v err=%v", detail, err)
		}
	})
}

func TestPvPKickRecoveryReporting(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	newHarness := func(initial time.Time) (*pvp.Service, *failingRoomRepo, *recordingActionWait, *time.Time, *[]pvp.RecoveredKick) {
		now := initial
		charRepo := newMockCharRepo()
		rooms := &failingRoomRepo{RoomRepository: newMemoryRoomRepository()}
		waits := &recordingActionWait{}
		svc, err := pvp.NewService(
			rooms, charRepo,
			pvp.WithTransitionRepository(pvptest.NewMemoryTransitionRepository()),
			pvp.WithTimerService(stubTimerService{}),
			pvp.WithClock(func() time.Time { return now }),
			pvp.WithActionWait(waits),
			pvp.WithTransactionProvider(txtest.Passthrough{}),
		)
		if err != nil {
			t.Fatal(err)
		}
		var recovered []pvp.RecoveredKick
		svc.SetRecoveredKickHook(func(_ context.Context, kicked pvp.RecoveredKick) {
			recovered = append(recovered, kicked)
		})
		for id, pair := range map[string][2]string{
			"c1": {"Alice", "#FF3333"},
			"c2": {"Bob", "#33CCFF"},
			"c3": {"Carol", "#33FF33"},
		} {
			c := createTestCharacter(id, pair[0], 500)
			c.Color = pair[1]
			charRepo.add(c)
		}
		return svc, rooms, waits, &now, &recovered
	}

	t.Run("own retry after wait failure returns KickResult once without invoking hook", func(t *testing.T) {
		start := time.Unix(1_700_000_000, 0).UTC()
		svc, _, waits, _, recovered := newHarness(start)
		room, _ := svc.CreateRoom(ctx, "c1", pvp.CreateRoomRequest{Name: "Arena", Bet: 50, MaxMembers: 4})
		_, _ = svc.JoinRoom(ctx, "c2", room.Room.ID, "")

		waits.err = errors.New("wait store down")
		if _, err := svc.KickMember(ctx, room.Room.ID, "c1", "c2"); err == nil {
			t.Fatal("expected KickMember wait failure")
		}
		waits.err = nil

		res, err := svc.KickMember(ctx, room.Room.ID, "c1", "c2")
		if err != nil || res != (pvp.KickResult{RoomName: "Arena", LeaderName: "Alice", TargetName: "Bob"}) {
			t.Fatalf("own retry = %+v, %v", res, err)
		}
		if len(*recovered) != 0 {
			t.Fatalf("own retry must not invoke recovered kick hook: %+v", *recovered)
		}
		if res2, err := svc.KickMember(ctx, room.Room.ID, "c1", "c2"); !errors.Is(err, pvp.ErrCharacterNotInRoom) || res2 != (pvp.KickResult{}) || len(*recovered) != 0 {
			t.Fatalf("second retry = %+v, %v, recovered=%+v", res2, err, *recovered)
		}
	})

	t.Run("RecoverCharacterDeparture invokes hook once with leader color and names", func(t *testing.T) {
		start := time.Unix(1_700_000_000, 0).UTC()
		svc, _, waits, _, recovered := newHarness(start)
		room, _ := svc.CreateRoom(ctx, "c1", pvp.CreateRoomRequest{Name: "Arena", Bet: 50, MaxMembers: 4})
		_, _ = svc.JoinRoom(ctx, "c2", room.Room.ID, "")

		waits.err = errors.New("wait store down")
		if _, err := svc.KickMember(ctx, room.Room.ID, "c1", "c2"); err == nil {
			t.Fatal("expected KickMember wait failure")
		}
		waits.err = nil

		if err := svc.RecoverCharacterDeparture(ctx, "c2"); err != nil {
			t.Fatalf("RecoverCharacterDeparture: %v", err)
		}
		want := []pvp.RecoveredKick{{
			RoomID:      room.Room.ID,
			RoomName:    "Arena",
			LeaderID:    "c1",
			LeaderName:  "Alice",
			LeaderColor: "#FF3333",
			TargetID:    "c2",
			TargetName:  "Bob",
			OccurredAt:  start,
		}}
		if !slices.Equal(*recovered, want) {
			t.Fatalf("recovered = %+v, want %+v", *recovered, want)
		}
		if _, err := svc.KickMember(ctx, room.Room.ID, "c1", "c2"); !errors.Is(err, pvp.ErrCharacterNotInRoom) || len(*recovered) != 1 {
			t.Fatalf("leader retry after recovery = %v, recovered=%+v", err, *recovered)
		}
	})

	t.Run("another room command recovery invokes hook once", func(t *testing.T) {
		start := time.Unix(1_700_000_000, 0).UTC()
		svc, rooms, _, _, recovered := newHarness(start)
		room, _ := svc.CreateRoom(ctx, "c1", pvp.CreateRoomRequest{Name: "Arena", Bet: 50, MaxMembers: 4})
		_, _ = svc.JoinRoom(ctx, "c2", room.Room.ID, "")
		_, _ = svc.JoinRoom(ctx, "c3", room.Room.ID, "")

		rooms.failSaveRoom = true
		if _, err := svc.KickMember(ctx, room.Room.ID, "c1", "c2"); err == nil {
			t.Fatal("expected KickMember SaveRoom failure")
		}
		rooms.failSaveRoom = false

		if _, err := svc.SelectTeam(ctx, "c3", room.Room.ID, pvp.ColorRed); err != nil {
			t.Fatalf("SelectTeam: %v", err)
		}
		want := []pvp.RecoveredKick{{
			RoomID:      room.Room.ID,
			RoomName:    "Arena",
			LeaderID:    "c1",
			LeaderName:  "Alice",
			LeaderColor: "#FF3333",
			TargetID:    "c2",
			TargetName:  "Bob",
			OccurredAt:  start,
		}}
		if !slices.Equal(*recovered, want) {
			t.Fatalf("recovered = %+v, want %+v", *recovered, want)
		}
		if _, err := svc.KickMember(ctx, room.Room.ID, "c1", "c2"); !errors.Is(err, pvp.ErrCharacterNotInRoom) || len(*recovered) != 1 {
			t.Fatalf("leader retry after SelectTeam = %v, recovered=%+v", err, *recovered)
		}
	})

	t.Run("kicking a different target recovers prior pending kick via hook", func(t *testing.T) {
		start := time.Unix(1_700_000_000, 0).UTC()
		svc, _, waits, _, recovered := newHarness(start)
		room, _ := svc.CreateRoom(ctx, "c1", pvp.CreateRoomRequest{Name: "Arena", Bet: 50, MaxMembers: 4})
		_, _ = svc.JoinRoom(ctx, "c2", room.Room.ID, "")
		_, _ = svc.JoinRoom(ctx, "c3", room.Room.ID, "")

		waits.err = errors.New("wait store down")
		if _, err := svc.KickMember(ctx, room.Room.ID, "c1", "c2"); err == nil {
			t.Fatal("expected KickMember wait failure")
		}
		waits.err = nil

		res, err := svc.KickMember(ctx, room.Room.ID, "c1", "c3")
		if err != nil || res.TargetName != "Carol" {
			t.Fatalf("KickMember(c3) = %+v, %v", res, err)
		}
		if len(*recovered) != 1 || (*recovered)[0].TargetID != "c2" {
			t.Fatalf("recovered = %+v, want single recovered kick for c2", *recovered)
		}
	})

	t.Run("timed-out pending kick does not invoke hook", func(t *testing.T) {
		start := time.Unix(1_700_000_000, 0).UTC()
		svc, _, waits, now, recovered := newHarness(start)
		room, _ := svc.CreateRoom(ctx, "c1", pvp.CreateRoomRequest{Name: "Arena", Bet: 50, MaxMembers: 4})
		_, _ = svc.JoinRoom(ctx, "c2", room.Room.ID, "")

		waits.err = errors.New("wait store down")
		if _, err := svc.KickMember(ctx, room.Room.ID, "c1", "c2"); err == nil {
			t.Fatal("expected KickMember wait failure")
		}
		waits.err = nil

		*now = start.Add(pvp.InactivityTimeout + time.Second)
		if err := svc.RecoverCharacterDeparture(ctx, "c2"); err != nil {
			t.Fatalf("RecoverCharacterDeparture after timeout: %v", err)
		}
		if len(*recovered) != 0 {
			t.Fatalf("timed-out kick must not invoke hook: %+v", *recovered)
		}
	})

	t.Run("Transition JSON round-trip preserves Kick", func(t *testing.T) {
		now := time.Unix(1_700_000_000, 0).UTC()
		orig := pvp.Transition{
			Version: 2,
			Kind:    pvp.TransitionKick,
			ActorID: "c1",
			Kick: &pvp.RecoveredKick{
				RoomID: "r1", RoomName: "Arena", LeaderID: "c1", LeaderName: "Alice", LeaderColor: "#FF3333", TargetID: "c2", TargetName: "Bob", OccurredAt: now,
			},
		}
		raw, err := json.Marshal(orig)
		if err != nil {
			t.Fatal(err)
		}
		var decoded pvp.Transition
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
		if decoded.Kick == nil || *decoded.Kick != *orig.Kick {
			t.Fatalf("decoded Kick = %+v, want %+v", decoded.Kick, orig.Kick)
		}
	})
}
