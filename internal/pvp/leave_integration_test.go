package pvp_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/id"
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
	if !waits.waits[c2.ID].Equal(now.Add(pvp.KickActionWait)) {
		t.Fatalf("wait = %v, want %v", waits.waits[c2.ID], now.Add(pvp.KickActionWait))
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
