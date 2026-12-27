package pvp_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/battletest"
	"github.com/witchcraze/party2re/internal/testutil/pvptest"
)

func registerPvPCharacterCleanup(t *testing.T, db *sql.DB, store *database.PvPTransitionRepository, baseRooms *pvp.ValkeyRoomRepository, chars ...corecharacter.Character) {
	t.Helper()
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		charRepo, err := database.NewCharacterRepository(db)
		if err != nil {
			t.Errorf("cleanup NewCharacterRepository: %v", err)
		}
		playerRepo, err := database.NewPlayerRepository(db)
		if err != nil {
			t.Errorf("cleanup NewPlayerRepository: %v", err)
		}
		for _, c := range chars {
			rid, err := store.FindCharacterClaim(cleanupCtx, c.ID)
			if err != nil {
				t.Errorf("cleanup FindCharacterClaim %s: %v", c.ID, err)
			} else if rid != "" {
				if err := baseRooms.DeleteRoom(cleanupCtx, rid); err != nil {
					t.Errorf("cleanup DeleteRoom %s: %v", rid, err)
				}
				if err := baseRooms.DeleteCharacterRoom(cleanupCtx, c.ID, rid); err != nil {
					t.Errorf("cleanup DeleteCharacterRoom (%s, %s): %v", c.ID, rid, err)
				}
			}
			if charRepo != nil {
				if err := charRepo.Delete(cleanupCtx, c.ID); err != nil {
					t.Errorf("cleanup delete character %s: %v", c.ID, err)
				}
			}
			if playerRepo != nil {
				if err := playerRepo.Delete(cleanupCtx, c.PlayerID); err != nil {
					t.Errorf("cleanup delete player %s: %v", c.PlayerID, err)
				}
			}
		}
	})
}

func TestPvPKickIntegration(t *testing.T) {
	t.Parallel()
	if os.Getenv("PARTY2_DB_DSN") == "" || os.Getenv("PARTY2_VALKEY_ADDR") == "" {
		t.Skip("PARTY2_DB_DSN and PARTY2_VALKEY_ADDR are required")
	}
	ctx := context.Background()
	db := database.OpenTestDB(t)
	client := testutil.OpenIsolatedValkey(t, "party2:test:pvp:")

	chars, _ := database.NewCharacterRepository(db)
	store, _ := database.NewPvPTransitionRepository(db)
	baseRooms, _ := pvp.NewValkeyRoomRepository(client)
	rooms := &transitionRooms{RoomRepository: baseRooms}

	now := time.Unix(1_700_000_000, 0).UTC()
	waits := &recordingActionWait{err: errors.New("injected wait failure")}
	settler := &battletest.Settler{}
	svc, err := pvp.NewService(
		rooms, chars,
		pvptest.WithStubs(),
		pvp.WithPostBattleSettler(settler),
		pvp.WithTransitionRepository(store),
		pvp.WithClock(func() time.Time { return now }),
		pvp.WithActionWait(waits),
		pvp.WithTransactionProvider(database.NewTransactionProvider(db)),
	)
	if err != nil {
		t.Fatal(err)
	}

	c1, err := database.CreateTestCharacterWithFunds(ctx, db, "K"+id.New()[:7], 500)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := database.CreateTestCharacterWithFunds(ctx, db, "T"+id.New()[:7], 500)
	if err != nil {
		t.Fatal(err)
	}
	registerPvPCharacterCleanup(t, db, store, baseRooms, c1, c2)

	room, err := svc.CreateRoom(ctx, c1.ID, pvp.CreateRoomRequest{Name: "KickTest", Bet: 100})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := db.ExecContext(context.Background(), "DELETE FROM pvp_room_transitions WHERE room_id = ?", room.Room.ID); err != nil {
			t.Errorf("cleanup DELETE pvp_room_transitions %s: %v", room.Room.ID, err)
		}
	})
	if _, err := svc.JoinRoom(ctx, c2.ID, room.Room.ID, ""); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.KickMember(ctx, room.Room.ID, c1.ID, c2.ID); err == nil {
		t.Fatal("expected KickMember error when wait write fails")
	}
	if claim, err := svc.GetCharacterClaim(ctx, c2.ID); err != nil || claim != room.Room.ID {
		t.Fatalf("claim must remain reserved until wait succeeds: %q %v", claim, err)
	}

	waits.err = nil
	if err := svc.RecoverCharacterDeparture(ctx, c2.ID); err != nil {
		t.Fatalf("RecoverCharacterDeparture: %v", err)
	}
	if !waits.waits[c2.ID].Equal(now.Add(timer.DefaultKickWait)) {
		t.Fatalf("wait = %v, want %v", waits.waits[c2.ID], now.Add(timer.DefaultKickWait))
	}
	if claim, err := svc.GetCharacterClaim(ctx, c2.ID); err != nil || claim != "" {
		t.Fatalf("expected claim released after recovery, got %q err=%v", claim, err)
	}
	gotC2, _ := chars.FindByID(ctx, c2.ID)
	if reqs := settler.Requests(); gotC2.Money != 400 || len(reqs) != 0 {
		t.Fatalf("kicked c2 money=%d, want 400; settlements %+v, want none", gotC2.Money, reqs)
	}
	detail, err := rooms.GetRoom(ctx, room.Room.ID)
	if err != nil || detail.Room.PrizePool != 200 || len(detail.Members) != 1 {
		t.Fatalf("unexpected room after kick: %+v err=%v", detail, err)
	}
}

// lapsedLockTransitions completes the transition through another call just
// before the first acknowledgement, as when the room lock's lease runs out.
type lapsedLockTransitions struct {
	pvp.TransitionRepository
	rival func(roomID string)
}

func (r *lapsedLockTransitions) AcknowledgeTransition(ctx context.Context, roomID string, version int) (bool, error) {
	if rival := r.rival; rival != nil {
		r.rival = nil
		rival(roomID)
	}
	return r.TransitionRepository.AcknowledgeTransition(ctx, roomID, version)
}

func TestPvPDeparturesPublishedOnceAfterRoomLockLapses(t *testing.T) {
	if os.Getenv("PARTY2_DB_DSN") == "" || os.Getenv("PARTY2_VALKEY_ADDR") == "" {
		t.Skip("PARTY2_DB_DSN and PARTY2_VALKEY_ADDR are required")
	}
	ctx := t.Context()
	db := database.OpenTestDB(t)
	client := testutil.OpenIsolatedValkey(t, "party2:test:pvp:")
	chars, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	store, err := database.NewPvPTransitionRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	rooms, err := pvp.NewValkeyRoomRepository(client)
	if err != nil {
		t.Fatal(err)
	}
	transitions := &lapsedLockTransitions{TransitionRepository: store}
	var kicks []placelog.Kick
	var leaves []placelog.Leave
	svc, err := pvp.NewService(rooms, chars, pvptest.WithStubs(), pvp.WithTransitionRepository(transitions),
		pvp.WithKickLog(func(_ context.Context, k placelog.Kick) { kicks = append(kicks, k) }),
		pvp.WithLeaveLog(func(_ context.Context, l placelog.Leave) { leaves = append(leaves, l) }),
		pvp.WithTransactionProvider(database.NewTransactionProvider(db)))
	if err != nil {
		t.Fatal(err)
	}
	var members []corecharacter.Character
	for range 3 {
		c, err := database.CreateTestCharacterWithFunds(ctx, db, "L"+id.New()[:7], 500)
		if err != nil {
			t.Fatal(err)
		}
		members = append(members, c)
	}
	registerPvPCharacterCleanup(t, db, store, rooms, members...)
	room, err := svc.CreateRoom(ctx, members[0].ID, pvp.CreateRoomRequest{Name: "Lapse", Bet: 100})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := db.ExecContext(context.Background(), "DELETE FROM pvp_room_transitions WHERE room_id = ?", room.Room.ID); err != nil {
			t.Error(err)
		}
	})
	for _, member := range members[1:] {
		if _, err := svc.JoinRoom(ctx, member.ID, room.Room.ID, ""); err != nil {
			t.Fatal(err)
		}
	}
	overtake := func(finish func() error) {
		transitions.rival = func(roomID string) {
			if err := client.Do(ctx, client.B().Del().Key(pvp.DefaultRoomLockKeyPrefix+roomID).Build()).Error(); err != nil {
				t.Fatal(err)
			}
			if err := finish(); err != nil {
				t.Fatal(err)
			}
		}
	}
	overtake(func() error { return svc.RecoverCharacterDeparture(ctx, members[1].ID) })
	// The kick still succeeds for the leader whose publication was overtaken.
	if res, err := svc.KickMember(ctx, room.Room.ID, members[0].ID, members[1].ID); err != nil || res.TargetName != members[1].Name {
		t.Fatalf("overtaken kick = %+v, %v", res, err)
	}
	if len(kicks) != 1 || kicks[0].TargetID != members[1].ID {
		t.Fatalf("published %+v, want the kick once", kicks)
	}

	leave := func() error {
		res, err := svc.LeaveRoom(ctx, members[0].ID, room.Room.ID)
		if err == nil && !res.RoomKept {
			t.Errorf("leave = %+v, want the room kept", res)
		}
		return err
	}
	overtake(leave) // The leaver's own retry finishes first.
	if err := leave(); err != nil {
		t.Fatalf("overtaken leave: %v", err)
	}
	if len(leaves) != 1 || leaves[0].ActorID != members[0].ID || leaves[0].NewLeader != members[2].Name {
		t.Fatalf("published %+v, want the leave once", leaves)
	}
}
