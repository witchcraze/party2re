package gvg_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"testing"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/tavern"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/randomtest"
)

type testDetRNG struct{ gen random.Generator }

func (r testDetRNG) Intn(max int) (int, error) { return r.gen.Intn(max), nil }
func (r testDetRNG) Float64() float64          { return r.gen.Float64() }

// registerGuildCleanup deletes the guilds, then their leaders; each guild references its leader.
func registerGuildCleanup(t *testing.T, db *sql.DB, guildIDs []string, leaders ...corecharacter.Character) {
	t.Helper()
	database.RegisterCharacterCleanup(t, db, leaders...)
	t.Cleanup(func() {
		for _, gid := range guildIDs {
			if _, err := db.ExecContext(context.Background(), "DELETE FROM guilds WHERE id = ?", gid); err != nil {
				t.Errorf("cleanup DELETE guilds %s: %v", gid, err)
			}
		}
	})
}

func TestGvG_LeaveRoom_RejoinAfterPreStartExit_Integration(t *testing.T) {
	if os.Getenv("PARTY2_DB_DSN") == "" || os.Getenv("PARTY2_VALKEY_ADDR") == "" {
		t.Skip("PARTY2_DB_DSN and PARTY2_VALKEY_ADDR are required")
	}
	ctx := context.Background()
	db := database.OpenTestDB(t)
	client, err := valkey.NewClient(valkey.ClientOption{InitAddress: []string{os.Getenv("PARTY2_VALKEY_ADDR")}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)

	baseRooms, err := gvg.NewValkeyRoomRepository(client)
	if err != nil {
		t.Fatal(err)
	}
	roomRepo := &failingDeleteCharRoomRepo{RoomRepository: baseRooms, err: errors.New("valkey delete failure")}
	gvgRepo, err := database.NewGvGRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	guildRepo, err := database.NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	charRepo, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	invRepo, err := database.NewInventoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	equipRepo, err := database.NewEquipmentRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	tavernRepo, err := database.NewTavernRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	txProv := database.NewTransactionProvider(db)
	econSvc, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(txProv))
	if err != nil {
		t.Fatal(err)
	}
	history, err := database.NewCharacterJobRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	battleSvc := battle.NewService(
		battle.WithJobHistoryRepository(history),
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithTransactionRunner(econSvc),
		battle.WithTransactionProvider(txProv),
		battle.WithRandomSource(testDetRNG{gen: randomtest.NewDeterministic(1)}),
	)
	tavernCatalog, err := tavern.LoadDefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	tavernSvc, err := tavern.NewService(tavernCatalog, tavernRepo, charRepo, txProv)
	if err != nil {
		t.Fatal(err)
	}

	g1, c1, err := database.CreateTestGuildWithLeader(ctx, db, fmt.Sprintf("GvGRejoin1_%s", id.New()[:8]), 500)
	if err != nil {
		t.Fatal(err)
	}
	g2, c2, err := database.CreateTestGuildWithLeader(ctx, db, fmt.Sprintf("GvGRejoin2_%s", id.New()[:8]), 500)
	if err != nil {
		t.Fatal(err)
	}
	registerGuildCleanup(t, db, []string{g1.ID, g2.ID}, c1, c2)
	if _, err := db.ExecContext(ctx, "UPDATE guilds SET color = '#FF3333' WHERE id = ?", g1.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE guilds SET color = '#33CCFF' WHERE id = ?", g2.ID); err != nil {
		t.Fatal(err)
	}

	shoes, err := coreitem.NewInstance("item-105", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreateTestInventoryWithItems(ctx, db, c1.ID, []coreitem.Instance{shoes}); err != nil {
		t.Fatal(err)
	}
	if err := equipRepo.Save(ctx, coreequipment.Equipment{CharacterID: c1.ID, Slots: map[coreitem.Slot]string{coreitem.SlotAccessory: shoes.ID}}); err != nil {
		t.Fatal(err)
	}
	if _, err := tavernSvc.OrderMeal(ctx, c1.ID, "tavern_water"); err != nil {
		t.Fatal(err)
	}
	if _, err := tavernSvc.ReserveDelivery(ctx, c1.ID, "tavern_water"); err != nil {
		t.Fatal(err)
	}

	svc, err := gvg.NewService(
		roomRepo, guildRepo, charRepo,
		gvg.WithParticipantBuilder(battleSvc),
		gvg.WithPostBattleSettler(battleSvc),
		gvg.WithTransactionProvider(txProv),
		gvg.WithExitClaimRepository(gvgRepo),
	)
	if err != nil {
		t.Fatal(err)
	}
	svc.SetPostExitHook(func(ctx context.Context, characterID string) (*gvg.DeliveryOutcome, error) {
		if err := tavernSvc.ResetFullness(ctx, characterID); err != nil {
			return nil, err
		}
		res, err := tavernSvc.ClaimDelivery(ctx, characterID)
		if errors.Is(err, tavern.ErrNoActiveDelivery) {
			return nil, nil
		}
		return &gvg.DeliveryOutcome{ItemName: res.Item.Name, Paid: true}, err
	})

	detail, err := svc.CreateRoom(ctx, c1.ID, gvg.CreateRoomRequest{Name: "RejoinIntegration", MaxMembers: 2, TargetWins: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := baseRooms.DeleteRoom(context.Background(), detail.Room.ID); err != nil {
			t.Errorf("cleanup DeleteRoom %s: %v", detail.Room.ID, err)
		}
	})
	if _, err := svc.JoinRoom(ctx, c2.ID, detail.Room.ID, ""); err != nil {
		t.Fatal(err)
	}

	// 1st exit pre-start (c1).
	if _, err := svc.LeaveRoom(ctx, c1.ID, detail.Room.ID); err != nil {
		t.Fatalf("c1 pre-start LeaveRoom failed: %v", err)
	}
	afterFirstExit, err := charRepo.FindByID(ctx, c1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterFirstExit.Tired != 1 {
		t.Fatalf("after 1st pre-start exit Tired = %d, want 1", afterFirstExit.Tired)
	}

	// Reserve a new meal/delivery, rejoin the same room, then leave with a transient Valkey failure and a retry.
	if _, err := tavernSvc.OrderMeal(ctx, c1.ID, "tavern_water"); err != nil {
		t.Fatal(err)
	}
	if _, err := tavernSvc.ReserveDelivery(ctx, c1.ID, "tavern_water"); err != nil {
		t.Fatal(err)
	}
	c1BeforeRejoinExit, err := charRepo.FindByID(ctx, c1.ID)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svc.JoinRoom(ctx, c1.ID, detail.Room.ID, ""); err != nil {
		t.Fatalf("c1 rejoin failed: %v", err)
	}

	roomRepo.failDeleteCharRoom.Store(true)
	if _, err := svc.LeaveRoom(ctx, c1.ID, detail.Room.ID); err == nil {
		t.Fatal("expected Valkey DeleteCharacterRoom failure on 2nd exit")
	}
	if _, err := svc.LeaveRoom(ctx, c1.ID, detail.Room.ID); err != nil {
		t.Fatalf("c1 2nd LeaveRoom retry failed: %v", err)
	}

	afterSecondExit, err := charRepo.FindByID(ctx, c1.ID)
	if err != nil {
		t.Fatal(err)
	}
	// HP: join HP + 40 (delivery), Tired: 1 per round-0 exit, no round-0 exit bonus, Money: -20 (2nd delivery, not doubled).
	wantHP := min(afterSecondExit.Stats.MaxHP, c1BeforeRejoinExit.Stats.HP+40)
	if afterSecondExit.Stats.HP != wantHP || afterSecondExit.Stats.MP != c1BeforeRejoinExit.Stats.MP || afterSecondExit.Tired != 2 ||
		afterSecondExit.Experience != c1BeforeRejoinExit.Experience || afterSecondExit.Money != c1BeforeRejoinExit.Money-20 {
		t.Fatalf("c1 state after rejoin exit = %+v (before %+v, want HP=%d Tired=2)", afterSecondExit, c1BeforeRejoinExit, wantHP)
	}
	tStatus, err := tavernSvc.GetStatus(ctx, c1.ID)
	if err != nil || tStatus.IsFull {
		t.Fatalf("c1 fullness should be reset after rejoin exit: %+v err=%v", tStatus, err)
	}
}

type faultIntegrationRoomRepo struct {
	gvg.RoomRepository
	failSave          atomic.Bool
	failDeleteRoom    atomic.Bool
	failDeleteChar    atomic.Bool
	getCharErr        error
	saveErr           error
	deleteRoomErr     error
	deleteCharRoomErr error
}

func (r *faultIntegrationRoomRepo) Unwrap() gvg.RoomRepository { return r.RoomRepository }

func (r *faultIntegrationRoomRepo) GetCharacterRoom(ctx context.Context, characterID string) (string, error) {
	if r.getCharErr != nil {
		return "", r.getCharErr
	}
	return r.RoomRepository.GetCharacterRoom(ctx, characterID)
}

func (r *faultIntegrationRoomRepo) SaveRoom(ctx context.Context, room gvg.GvGRoom, members []gvg.GvGMember) error {
	if r.failSave.Load() {
		return r.saveErr
	}
	return r.RoomRepository.SaveRoom(ctx, room, members)
}

func (r *faultIntegrationRoomRepo) DeleteRoom(ctx context.Context, id string) error {
	if r.failDeleteRoom.Load() {
		return r.deleteRoomErr
	}
	return r.RoomRepository.DeleteRoom(ctx, id)
}

func (r *faultIntegrationRoomRepo) DeleteCharacterRoom(ctx context.Context, characterID, roomID string) error {
	if r.failDeleteChar.Load() {
		return r.deleteCharRoomErr
	}
	return r.RoomRepository.DeleteCharacterRoom(ctx, characterID, roomID)
}

func TestGvG_LeaveRoom_PartialPublicationRecoveryAndAdmissionGuard_Integration(t *testing.T) {
	if os.Getenv("PARTY2_DB_DSN") == "" || os.Getenv("PARTY2_VALKEY_ADDR") == "" {
		t.Skip("PARTY2_DB_DSN and PARTY2_VALKEY_ADDR are required")
	}
	ctx := context.Background()
	db := database.OpenTestDB(t)
	client, err := valkey.NewClient(valkey.ClientOption{InitAddress: []string{os.Getenv("PARTY2_VALKEY_ADDR")}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)

	baseRooms, err := gvg.NewValkeyRoomRepository(client)
	if err != nil {
		t.Fatal(err)
	}
	roomRepo := &faultIntegrationRoomRepo{
		RoomRepository:    baseRooms,
		saveErr:           errors.New("valkey save failure"),
		deleteRoomErr:     errors.New("valkey delete room failure"),
		deleteCharRoomErr: errors.New("valkey delete character room failure"),
	}
	gvgRepo, err := database.NewGvGRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	guildRepo, err := database.NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	charRepo, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	invRepo, err := database.NewInventoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	equipRepo, err := database.NewEquipmentRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	txProv := database.NewTransactionProvider(db)
	econSvc, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(txProv))
	if err != nil {
		t.Fatal(err)
	}
	history, err := database.NewCharacterJobRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	battleSvc := battle.NewService(
		battle.WithJobHistoryRepository(history),
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithTransactionRunner(econSvc),
		battle.WithTransactionProvider(txProv),
		battle.WithRandomSource(testDetRNG{gen: randomtest.NewDeterministic(1)}),
	)

	g1, c1, err := database.CreateTestGuildWithLeader(ctx, db, fmt.Sprintf("GvGRec1_%s", id.New()[:8]), 500)
	if err != nil {
		t.Fatal(err)
	}
	g2, c2, err := database.CreateTestGuildWithLeader(ctx, db, fmt.Sprintf("GvGRec2_%s", id.New()[:8]), 500)
	if err != nil {
		t.Fatal(err)
	}
	g3, c3, err := database.CreateTestGuildWithLeader(ctx, db, fmt.Sprintf("GvGRec3_%s", id.New()[:8]), 500)
	if err != nil {
		t.Fatal(err)
	}
	g4, c4, err := database.CreateTestGuildWithLeader(ctx, db, fmt.Sprintf("GvGRec4_%s", id.New()[:8]), 500)
	if err != nil {
		t.Fatal(err)
	}
	registerGuildCleanup(t, db, []string{g1.ID, g2.ID, g3.ID, g4.ID}, c1, c2, c3, c4)
	for _, gid := range []string{g1.ID, g3.ID, g4.ID} {
		if _, err := db.ExecContext(ctx, "UPDATE guilds SET color = '#FF3333' WHERE id = ?", gid); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, "UPDATE guilds SET color = '#33CCFF' WHERE id = ?", g2.ID); err != nil {
		t.Fatal(err)
	}

	claimRepo := &faultExitClaimRepo{ExitClaimRepository: gvgRepo}
	svc, err := gvg.NewService(
		roomRepo, guildRepo, charRepo,
		gvg.WithParticipantBuilder(battleSvc),
		gvg.WithPostBattleSettler(battleSvc),
		gvg.WithTransactionProvider(txProv),
		gvg.WithExitClaimRepository(claimRepo),
	)
	if err != nil {
		t.Fatal(err)
	}

	var roomIDs []string
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		for _, rid := range roomIDs {
			if err := baseRooms.DeleteRoom(cleanupCtx, rid); err != nil {
				t.Errorf("cleanup DeleteRoom %s: %v", rid, err)
			}
			for _, cid := range []string{c1.ID, c2.ID, c3.ID, c4.ID} {
				if err := baseRooms.DeleteCharacterRoom(cleanupCtx, cid, rid); err != nil {
					t.Errorf("cleanup DeleteCharacterRoom (%s, %s): %v", cid, rid, err)
				}
			}
		}
	})

	// 1. Lookup failure other than ErrRoomNotFound aborts CreateRoom and JoinRoom without writes.
	lookupErr := errors.New("valkey lookup failure")
	roomRepo.getCharErr = lookupErr
	if _, err := svc.CreateRoom(ctx, c1.ID, gvg.CreateRoomRequest{Name: "AbortedCreate"}); !errors.Is(err, lookupErr) {
		t.Fatalf("CreateRoom lookup error = %v, want %v", err, lookupErr)
	}
	roomRepo.getCharErr = nil

	room1, err := svc.CreateRoom(ctx, c1.ID, gvg.CreateRoomRequest{Name: "Room1", MaxMembers: 4, TargetWins: 2})
	if err != nil {
		t.Fatal(err)
	}
	roomIDs = append(roomIDs, room1.Room.ID)
	if _, err := svc.JoinRoom(ctx, c2.ID, room1.Room.ID, ""); err != nil {
		t.Fatal(err)
	}

	roomRepo.getCharErr = lookupErr
	if _, err := svc.JoinRoom(ctx, c3.ID, room1.Room.ID, ""); !errors.Is(err, lookupErr) {
		t.Fatalf("JoinRoom lookup error = %v, want %v", err, lookupErr)
	}
	roomRepo.getCharErr = nil
	if gotRoom1, err := baseRooms.GetRoom(ctx, room1.Room.ID); err != nil || len(gotRoom1.Members) != 2 {
		t.Fatalf("room1 mutated after aborted JoinRoom: %+v err=%v", gotRoom1, err)
	}
	if _, err := baseRooms.GetCharacterRoom(ctx, c3.ID); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatalf("c3 mapped after aborted JoinRoom: %v", err)
	}

	// Recruiting room 2 owned by c3.
	room2, err := svc.CreateRoom(ctx, c3.ID, gvg.CreateRoomRequest{Name: "Room2", MaxMembers: 4, TargetWins: 1})
	if err != nil {
		t.Fatal(err)
	}
	roomIDs = append(roomIDs, room2.Room.ID)

	if _, err := svc.JoinRoom(ctx, c4.ID, room1.Room.ID, ""); err != nil {
		t.Fatal(err)
	}

	// 2. Leader c1 leaves; SaveRoom fails after SQL side-effects commit.
	roomRepo.failSave.Store(true)
	if _, err := svc.LeaveRoom(ctx, c1.ID, room1.Room.ID); !errors.Is(err, roomRepo.saveErr) {
		t.Fatalf("c1 LeaveRoom expected SaveRoom failure, got %v", err)
	}
	// The next room mutation recovers the departure before its own checks.
	if _, err := svc.KickMember(ctx, room1.Room.ID, c2.ID, "missing"); !errors.Is(err, roomRepo.saveErr) {
		t.Fatalf("KickMember expected departure publication failure, got %v", err)
	}
	roomRepo.failSave.Store(false)

	// Mapping still points to room1; c1 cannot join room2 or create a new room.
	if mapped, err := baseRooms.GetCharacterRoom(ctx, c1.ID); err != nil || mapped != room1.Room.ID {
		t.Fatalf("c1 mapping after failed SaveRoom = %q err=%v, want %q", mapped, err, room1.Room.ID)
	}
	if _, err := svc.JoinRoom(ctx, c1.ID, room2.Room.ID, ""); !errors.Is(err, gvg.ErrAlreadyInRoom) {
		t.Fatalf("JoinRoom(room2) during partial leave = %v, want ErrAlreadyInRoom", err)
	}
	if _, err := svc.CreateRoom(ctx, c1.ID, gvg.CreateRoomRequest{Name: "Room3"}); !errors.Is(err, gvg.ErrAlreadyInRoom) {
		t.Fatalf("CreateRoom during partial leave = %v, want ErrAlreadyInRoom", err)
	}

	claimReadErr := errors.New("exit claim lookup failed")
	claimRepo.findErr = claimReadErr
	if _, err := svc.KickMember(ctx, room1.Room.ID, c2.ID, "missing"); !errors.Is(err, claimReadErr) {
		t.Fatalf("KickMember expected exit claim lookup failure, got %v", err)
	}
	claimRepo.findErr = nil
	if stale, err := baseRooms.GetRoom(ctx, room1.Room.ID); err != nil || len(stale.Members) != 3 || stale.Room.LeaderCharacterID != c1.ID {
		t.Fatalf("failed recovery changed the roster: %+v err=%v", stale, err)
	}

	// The departure is still unpublished. Old and new leader mutations race to recover it.
	stress := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(worker, _ int) error {
		if worker%2 == 0 {
			if _, err := svc.KickMember(ctx, room1.Room.ID, c1.ID, c4.ID); !errors.Is(err, gvg.ErrNotRoomLeader) {
				return fmt.Errorf("old leader kick: %v, want ErrNotRoomLeader", err)
			}
			return nil
		}
		if _, err := svc.KickMember(ctx, room1.Room.ID, c2.ID, "missing"); !errors.Is(err, gvg.ErrCharacterNotInRoom) {
			return fmt.Errorf("new leader kick: %v, want ErrCharacterNotInRoom", err)
		}
		return nil
	})
	if stress.Successes != stress.TotalOps {
		t.Fatalf("departure recovery stress: %+v", stress)
	}

	afterSave, err := baseRooms.GetRoom(ctx, room1.Room.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterSave.Members) != 2 || afterSave.Members[0].CharacterID != c2.ID || afterSave.Members[1].CharacterID != c4.ID ||
		!afterSave.Members[0].IsLeader || afterSave.Room.LeaderCharacterID != c2.ID {
		t.Fatalf("room1 leader transfer / removal mismatch: %+v", afterSave)
	}

	if _, err := baseRooms.GetCharacterRoom(ctx, c1.ID); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatalf("c1 mapping should be deleted after recovery, got %v", err)
	}
	updatedC1, err := charRepo.FindByID(ctx, c1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updatedC1.Tired != 1 {
		t.Fatalf("c1 after recovery: fatigue=%d, want 1 from a single exit", updatedC1.Tired)
	}

	// c1 joins room2; a stale LeaveRoom or DeleteCharacterRoom for room1 must not delete room2's mapping.
	if _, err := svc.JoinRoom(ctx, c1.ID, room2.Room.ID, ""); err != nil {
		t.Fatalf("c1 JoinRoom(room2) failed: %v", err)
	}
	if _, err := svc.LeaveRoom(ctx, c1.ID, room1.Room.ID); !errors.Is(err, gvg.ErrCharacterNotInRoom) {
		t.Fatalf("stale LeaveRoom(room1) = %v, want ErrCharacterNotInRoom", err)
	}
	if err := baseRooms.DeleteCharacterRoom(ctx, c1.ID, room1.Room.ID); err != nil {
		t.Fatalf("stale DeleteCharacterRoom(room1): %v", err)
	}
	if mapped, err := baseRooms.GetCharacterRoom(ctx, c1.ID); err != nil || mapped != room2.Room.ID {
		t.Fatalf("c1 room2 mapping overwritten by stale room1 cleanup: got=%q err=%v want=%q", mapped, err, room2.Room.ID)
	}

	// 3. Last member c2 leaves room1: fail DeleteRoom first, then fail DeleteCharacterRoom after DeleteRoom.
	if _, err := svc.LeaveRoom(ctx, c4.ID, room1.Room.ID); err != nil {
		t.Fatal(err)
	}
	roomRepo.failDeleteRoom.Store(true)
	if _, err := svc.LeaveRoom(ctx, c2.ID, room1.Room.ID); !errors.Is(err, roomRepo.deleteRoomErr) {
		t.Fatalf("c2 LeaveRoom expected DeleteRoom failure, got %v", err)
	}
	roomRepo.failDeleteRoom.Store(false)
	if _, err := svc.CreateRoom(ctx, c2.ID, gvg.CreateRoomRequest{Name: "Blocked"}); !errors.Is(err, gvg.ErrAlreadyInRoom) {
		t.Fatalf("c2 CreateRoom after failed DeleteRoom = %v, want ErrAlreadyInRoom", err)
	}

	roomRepo.failDeleteChar.Store(true)
	if _, err := svc.LeaveRoom(ctx, c2.ID, room1.Room.ID); !errors.Is(err, roomRepo.deleteCharRoomErr) {
		t.Fatalf("c2 LeaveRoom expected DeleteCharacterRoom failure, got %v", err)
	}
	roomRepo.failDeleteChar.Store(false)
	if _, err := baseRooms.GetRoom(ctx, room1.Room.ID); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatalf("room1 should be deleted before DeleteCharacterRoom, got %v", err)
	}
	if mapped, err := baseRooms.GetCharacterRoom(ctx, c2.ID); err != nil || mapped != room1.Room.ID {
		t.Fatalf("c2 mapping should still await cleanup: got=%q err=%v", mapped, err)
	}

	// Retry c2 LeaveRoom completes mapping cleanup; c2 can then join room2 and stale room1 leave leaves room2 intact.
	if _, err := svc.LeaveRoom(ctx, c2.ID, room1.Room.ID); err != nil {
		t.Fatalf("c2 LeaveRoom mapping retry failed: %v", err)
	}
	updatedC2, err := charRepo.FindByID(ctx, c2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updatedC2.Tired != 1 {
		t.Fatalf("c2 Tired = %d, want 1 (round-0 exit applied once)", updatedC2.Tired)
	}
	if _, err := svc.JoinRoom(ctx, c2.ID, room2.Room.ID, ""); err != nil {
		t.Fatalf("c2 JoinRoom(room2) failed: %v", err)
	}
	if _, err := svc.LeaveRoom(ctx, c2.ID, room1.Room.ID); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatalf("stale LeaveRoom(room1) after disband = %v, want ErrRoomNotFound", err)
	}
	if mapped, err := baseRooms.GetCharacterRoom(ctx, c2.ID); err != nil || mapped != room2.Room.ID {
		t.Fatalf("c2 room2 mapping corrupted: got=%q err=%v want=%q", mapped, err, room2.Room.ID)
	}
}

type faultExitClaimRepo struct {
	gvg.ExitClaimRepository
	findErr      error
	failMarkDone atomic.Bool
	markDoneErr  error
}

func (r *faultExitClaimRepo) FindRoomExitClaim(ctx context.Context, roomID, characterID, joinID string) (gvg.ExitClaimState, error) {
	if r.findErr != nil {
		return gvg.ExitClaimState{}, r.findErr
	}
	return r.ExitClaimRepository.FindRoomExitClaim(ctx, roomID, characterID, joinID)
}

func (r *faultExitClaimRepo) MarkExitDeliveryDone(ctx context.Context, roomID, characterID, joinID string) error {
	if r.failMarkDone.CompareAndSwap(true, false) {
		return r.markDoneErr
	}
	return r.ExitClaimRepository.MarkExitDeliveryDone(ctx, roomID, characterID, joinID)
}

func TestGvG_LeaveRoom_AtomicDeliveryClaimAndRetry_Integration(t *testing.T) {
	if os.Getenv("PARTY2_DB_DSN") == "" || os.Getenv("PARTY2_VALKEY_ADDR") == "" {
		t.Skip("PARTY2_DB_DSN and PARTY2_VALKEY_ADDR are required")
	}
	ctx := context.Background()
	db := database.OpenTestDB(t)
	client, err := valkey.NewClient(valkey.ClientOption{InitAddress: []string{os.Getenv("PARTY2_VALKEY_ADDR")}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)

	baseRooms, err := gvg.NewValkeyRoomRepository(client)
	if err != nil {
		t.Fatal(err)
	}
	roomRepo := &faultIntegrationRoomRepo{
		RoomRepository:    baseRooms,
		saveErr:           errors.New("valkey save failure"),
		deleteCharRoomErr: errors.New("valkey delete character room failure"),
	}
	gvgRepo, err := database.NewGvGRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	claimRepo := &faultExitClaimRepo{
		ExitClaimRepository: gvgRepo,
		markDoneErr:         errors.New("mark exit delivery done failure"),
	}
	guildRepo, err := database.NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	charRepo, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	invRepo, err := database.NewInventoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	equipRepo, err := database.NewEquipmentRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	tavernRepo, err := database.NewTavernRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	txProv := database.NewTransactionProvider(db)
	econSvc, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(txProv))
	if err != nil {
		t.Fatal(err)
	}
	history, err := database.NewCharacterJobRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	battleSvc := battle.NewService(
		battle.WithJobHistoryRepository(history),
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithTransactionRunner(econSvc),
		battle.WithTransactionProvider(txProv),
		battle.WithRandomSource(testDetRNG{gen: randomtest.NewDeterministic(1)}),
	)
	tavernCatalog, err := tavern.LoadDefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	tavernSvc, err := tavern.NewService(tavernCatalog, tavernRepo, charRepo, txProv)
	if err != nil {
		t.Fatal(err)
	}

	g1, c1, err := database.CreateTestGuildWithLeader(ctx, db, fmt.Sprintf("GvGAtomic1_%s", id.New()[:8]), 500)
	if err != nil {
		t.Fatal(err)
	}
	g2, c2, err := database.CreateTestGuildWithLeader(ctx, db, fmt.Sprintf("GvGAtomic2_%s", id.New()[:8]), 500)
	if err != nil {
		t.Fatal(err)
	}
	g3, c3, err := database.CreateTestGuildWithLeader(ctx, db, fmt.Sprintf("GvGAtomic3_%s", id.New()[:8]), 500)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		for _, gid := range []string{g1.ID, g2.ID, g3.ID} {
			if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guilds WHERE id = ?", gid); err != nil {
				t.Error(err)
			}
		}
		for _, ch := range []struct{ id, playerID string }{
			{c1.ID, c1.PlayerID},
			{c2.ID, c2.PlayerID},
			{c3.ID, c3.PlayerID},
		} {
			if err := charRepo.Delete(cleanupCtx, ch.id); err != nil {
				t.Error(err)
			}
			if _, err := db.ExecContext(cleanupCtx, "DELETE FROM players WHERE id = ?", ch.playerID); err != nil {
				t.Error(err)
			}
		}
	})
	for _, gid := range []string{g1.ID, g3.ID} {
		if _, err := db.ExecContext(ctx, "UPDATE guilds SET color = '#FF3333' WHERE id = ?", gid); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, "UPDATE guilds SET color = '#33CCFF' WHERE id = ?", g2.ID); err != nil {
		t.Fatal(err)
	}
	for _, cid := range []string{c1.ID, c2.ID, c3.ID} {
		if _, err := db.ExecContext(ctx, "UPDATE characters SET max_hp = 100, hp = 100 WHERE id = ?", cid); err != nil {
			t.Fatal(err)
		}
	}

	// c1 has standing delivery (20G, +40 HP) and fullness, with enough gold for multiple charges.
	if _, err := tavernSvc.OrderMeal(ctx, c1.ID, "tavern_water"); err != nil {
		t.Fatal(err)
	}
	if _, err := tavernSvc.ReserveDelivery(ctx, c1.ID, "tavern_water"); err != nil {
		t.Fatal(err)
	}
	c1Before, err := charRepo.FindByID(ctx, c1.ID)
	if err != nil {
		t.Fatal(err)
	}
	c1StatusBefore, err := tavernRepo.GetCharacterStatus(ctx, c1.ID)
	if err != nil {
		t.Fatal(err)
	}

	// c2 has an unaffordable standing delivery (400G meal, wallet 10G) and fullness.
	if _, err := tavernSvc.OrderMeal(ctx, c2.ID, "tavern_water"); err != nil {
		t.Fatal(err)
	}
	if _, err := tavernSvc.ReserveDelivery(ctx, c2.ID, "tavern_curry"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE characters SET money = 10 WHERE id = ?", c2.ID); err != nil {
		t.Fatal(err)
	}
	c2Before, err := charRepo.FindByID(ctx, c2.ID)
	if err != nil {
		t.Fatal(err)
	}
	c2StatusBefore, err := tavernRepo.GetCharacterStatus(ctx, c2.ID)
	if err != nil {
		t.Fatal(err)
	}

	// c3 has fullness and NO delivery reservation.
	if _, err := tavernSvc.OrderMeal(ctx, c3.ID, "tavern_water"); err != nil {
		t.Fatal(err)
	}

	svc, err := gvg.NewService(
		roomRepo, guildRepo, charRepo,
		gvg.WithParticipantBuilder(battleSvc),
		gvg.WithPostBattleSettler(battleSvc),
		gvg.WithTransactionProvider(txProv),
		gvg.WithExitClaimRepository(claimRepo),
	)
	if err != nil {
		t.Fatal(err)
	}
	svc.SetPostExitHook(func(ctx context.Context, characterID string) (*gvg.DeliveryOutcome, error) {
		if err := tavernSvc.ResetFullness(ctx, characterID); err != nil {
			return nil, err
		}
		res, err := tavernSvc.ClaimDelivery(ctx, characterID)
		if errors.Is(err, tavern.ErrNoActiveDelivery) {
			return nil, nil
		}
		if unpaid, ok := errors.AsType[tavern.UnaffordableDeliveryError](err); ok {
			return &gvg.DeliveryOutcome{ItemName: unpaid.ItemName}, nil
		}
		return &gvg.DeliveryOutcome{ItemName: res.Item.Name, Paid: true}, err
	})

	detail, err := svc.CreateRoom(ctx, c1.ID, gvg.CreateRoomRequest{Name: "AtomicDelivery", MaxMembers: 4, TargetWins: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		if err := baseRooms.DeleteRoom(cleanupCtx, detail.Room.ID); err != nil {
			t.Error(err)
		}
		for _, cid := range []string{c1.ID, c2.ID, c3.ID} {
			if err := baseRooms.DeleteCharacterRoom(cleanupCtx, cid, detail.Room.ID); err != nil {
				t.Error(err)
			}
		}
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM gvg_exit_claims WHERE room_id = ?", detail.Room.ID); err != nil {
			t.Error(err)
		}
	})
	if _, err := svc.JoinRoom(ctx, c2.ID, detail.Room.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.JoinRoom(ctx, c3.ID, detail.Room.ID, ""); err != nil {
		t.Fatal(err)
	}

	// 1. Fail MarkExitDeliveryDone for c1 -> whole SQL exit + delivery must roll back.
	claimRepo.failMarkDone.Store(true)
	if _, err := svc.LeaveRoom(ctx, c1.ID, detail.Room.ID); !errors.Is(err, claimRepo.markDoneErr) {
		t.Fatalf("c1 LeaveRoom expected MarkExitDeliveryDone error, got %v", err)
	}
	c1AfterFail, err := charRepo.FindByID(ctx, c1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if c1AfterFail.Money != c1Before.Money || c1AfterFail.Stats.HP != c1Before.Stats.HP || c1AfterFail.Tired != c1Before.Tired {
		t.Fatalf("c1 character mutated on MarkExitDeliveryDone failure: got=%+v before=%+v", c1AfterFail, c1Before)
	}
	c1StatusAfterFail, err := tavernRepo.GetCharacterStatus(ctx, c1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !c1StatusAfterFail.IsFull || c1StatusAfterFail.TotalMealsEaten != c1StatusBefore.TotalMealsEaten || c1StatusAfterFail.TotalGoldSpent != c1StatusBefore.TotalGoldSpent {
		t.Fatalf("c1 tavern status mutated on MarkExitDeliveryDone failure: got=%+v before=%+v", c1StatusAfterFail, c1StatusBefore)
	}
	var claimCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gvg_exit_claims WHERE room_id = ? AND character_id = ?`, detail.Room.ID, c1.ID).Scan(&claimCount); err != nil {
		t.Fatal(err)
	}
	if claimCount != 0 {
		t.Fatalf("expected 0 exit claims after rollback, got %d", claimCount)
	}

	// The retry commits delivery but leaves the roster stale. The next room mutation must
	// recover it before its own checks, and a failing reverse-mapping write still aborts it.
	roomRepo.failSave.Store(true)
	if _, err := svc.LeaveRoom(ctx, c1.ID, detail.Room.ID); !errors.Is(err, roomRepo.saveErr) {
		t.Fatalf("c1 LeaveRoom expected roster publication failure, got %v", err)
	}
	roomRepo.failSave.Store(false)
	roomRepo.failDeleteChar.Store(true)
	if _, err := svc.KickMember(ctx, detail.Room.ID, c2.ID, "missing"); !errors.Is(err, roomRepo.deleteCharRoomErr) {
		t.Fatalf("KickMember expected reverse-mapping failure, got %v", err)
	}
	roomRepo.failDeleteChar.Store(false)
	if _, err := svc.LeaveRoom(ctx, c1.ID, detail.Room.ID); err != nil {
		t.Fatalf("c1 LeaveRoom retry failed: %v", err)
	}
	c1AfterRetry, err := charRepo.FindByID(ctx, c1.ID)
	if err != nil {
		t.Fatal(err)
	}
	wantC1HP := min(c1Before.Stats.MaxHP, c1Before.Stats.HP+40)
	if c1AfterRetry.Money != c1Before.Money-20 || c1AfterRetry.Stats.HP != wantC1HP || c1AfterRetry.Stats.MP != c1Before.Stats.MP || c1AfterRetry.Tired != c1Before.Tired+1 {
		t.Fatalf("c1 state after retry = %+v (want Money=%d HP=%d, one round-0 exit)", c1AfterRetry, c1Before.Money-20, wantC1HP)
	}
	c1StatusAfterRetry, err := tavernRepo.GetCharacterStatus(ctx, c1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if c1StatusAfterRetry.IsFull || c1StatusAfterRetry.TotalMealsEaten != c1StatusBefore.TotalMealsEaten+1 || c1StatusAfterRetry.TotalGoldSpent != c1StatusBefore.TotalGoldSpent+20 {
		t.Fatalf("c1 tavern status after retry = %+v (before=%+v)", c1StatusAfterRetry, c1StatusBefore)
	}
	var c1DeliveryDone bool
	if err := db.QueryRowContext(ctx, `SELECT delivery_done FROM gvg_exit_claims WHERE room_id = ? AND character_id = ? AND join_id = ?`, detail.Room.ID, c1.ID, detail.Members[0].JoinID).Scan(&c1DeliveryDone); err != nil {
		t.Fatal(err)
	}
	if !c1DeliveryDone {
		t.Fatal("expected c1 delivery_done = true")
	}

	// 2. Unaffordable delivery for c2 + Valkey failure -> marks delivery_done=true, so funding before retry does NOT charge.
	roomRepo.failDeleteChar.Store(true)
	if _, err := svc.LeaveRoom(ctx, c2.ID, detail.Room.ID); !errors.Is(err, roomRepo.deleteCharRoomErr) {
		t.Fatalf("c2 LeaveRoom expected Valkey failure, got %v", err)
	}
	roomRepo.failDeleteChar.Store(false)
	if _, err := db.ExecContext(ctx, "UPDATE characters SET money = 1000 WHERE id = ?", c2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.LeaveRoom(ctx, c2.ID, detail.Room.ID); err != nil {
		t.Fatalf("c2 LeaveRoom retry failed: %v", err)
	}
	c2After, err := charRepo.FindByID(ctx, c2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if c2After.Money != 1000 || c2After.Stats.HP != c2Before.Stats.HP || c2After.Stats.MP != c2Before.Stats.MP || c2After.Tired != c2Before.Tired+1 {
		t.Fatalf("c2 state after unaffordable retry = %+v", c2After)
	}
	c2StatusAfter, err := tavernRepo.GetCharacterStatus(ctx, c2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if c2StatusAfter.IsFull || c2StatusAfter.TotalMealsEaten != c2StatusBefore.TotalMealsEaten || c2StatusAfter.TotalGoldSpent != c2StatusBefore.TotalGoldSpent {
		t.Fatalf("c2 tavern status changed on unaffordable order: %+v", c2StatusAfter)
	}
	if _, err := tavernSvc.GetDelivery(ctx, c2.ID); err != nil {
		t.Fatalf("expected c2 standing delivery preserved, got %v", err)
	}

	// 3. No active delivery for c3 + Valkey failure -> marks delivery_done=true and resets fullness.
	roomRepo.failDeleteChar.Store(true)
	if _, err := svc.LeaveRoom(ctx, c3.ID, detail.Room.ID); !errors.Is(err, roomRepo.deleteCharRoomErr) {
		t.Fatalf("c3 LeaveRoom expected Valkey failure, got %v", err)
	}
	roomRepo.failDeleteChar.Store(false)
	if _, err := svc.LeaveRoom(ctx, c3.ID, detail.Room.ID); err != nil {
		t.Fatalf("c3 LeaveRoom retry failed: %v", err)
	}
	c3StatusAfter, err := tavernRepo.GetCharacterStatus(ctx, c3.ID)
	if err != nil {
		t.Fatal(err)
	}
	if c3StatusAfter.IsFull {
		t.Fatalf("expected c3 fullness reset: %+v", c3StatusAfter)
	}

	// 4. A departure from another room settles the standing order again.
	room2, err := svc.CreateRoom(ctx, c2.ID, gvg.CreateRoomRequest{Name: "AtomicRejoin", MaxMembers: 2, TargetWins: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		if err := baseRooms.DeleteRoom(cleanupCtx, room2.Room.ID); err != nil {
			t.Error(err)
		}
		for _, cid := range []string{c1.ID, c2.ID} {
			if err := baseRooms.DeleteCharacterRoom(cleanupCtx, cid, room2.Room.ID); err != nil {
				t.Error(err)
			}
		}
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM gvg_exit_claims WHERE room_id = ?", room2.Room.ID); err != nil {
			t.Error(err)
		}
	})
	if _, err := svc.JoinRoom(ctx, c1.ID, room2.Room.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.LeaveRoom(ctx, c1.ID, room2.Room.ID); err != nil {
		t.Fatalf("c1 second room LeaveRoom failed: %v", err)
	}
	c1AfterSecond, err := charRepo.FindByID(ctx, c1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if c1AfterSecond.Money != c1Before.Money-40 {
		t.Fatalf("expected standing order to settle once per room departure: Money=%d want=%d", c1AfterSecond.Money, c1Before.Money-40)
	}
}
