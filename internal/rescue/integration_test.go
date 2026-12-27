package rescue_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/rescue"
	"github.com/witchcraze/party2re/internal/testutil"
)

// Concurrent rescues of one stuck character share one committed record and add
// the penalty once to the existing sleep.
func TestRescueServiceIntegration_ConcurrentRescueAddsOnePenalty(t *testing.T) {
	if os.Getenv("PARTY2_DB_DSN") == "" || os.Getenv("PARTY2_VALKEY_ADDR") == "" {
		t.Skip("PARTY2_DB_DSN and PARTY2_VALKEY_ADDR are required")
	}

	ctx := context.Background()
	db := database.OpenTestDB(t)
	valkeyClient := testutil.OpenValkey(t)

	charRepo, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	rescueRepo, err := database.NewRescueRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	char, err := database.CreateTestCharacter(ctx, db, "RescueHero")
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, char)
	scene := playercontext.NewValkeyNavigationRepository(valkeyClient)
	timerSvc := timer.NewService(valkeyClient)
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		if _, err := db.ExecContext(cleanupCtx, `DELETE FROM rescue_records WHERE character_id = ?`, char.ID); err != nil {
			t.Errorf("cleanup DELETE rescue_records %s: %v", char.ID, err)
		}
		if err := timerSvc.ReleaseLock(cleanupCtx, timer.CategorySleep, char.ID); err != nil {
			t.Errorf("cleanup ReleaseLock sleep %s: %v", char.ID, err)
		}
		if err := scene.Clear(cleanupCtx, char.ID); err != nil {
			t.Errorf("cleanup scene %s: %v", char.ID, err)
		}
	})

	if err := timerSvc.SetLock(ctx, timer.CategorySleep, char.ID, time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := scene.Save(ctx, char.ID, playercontext.Selection{Destination: "bank"}); err != nil {
		t.Fatal(err)
	}

	svc := rescue.NewService(rescueRepo, charRepo, scene, timerSvc, database.NewTransactionProvider(db))
	now := time.Now().UTC()
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = svc.EmergencyRescue(ctx, char.ID, "stuck", now)
		}(i)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatalf("concurrent rescue failed: %v", err)
		}
	}

	if owed, err := rescueRepo.FindOwed(ctx, char.ID); !errors.Is(err, rescue.ErrNoRescueRecord) {
		t.Fatalf("still owed after the rescues: %+v, %v", owed, err)
	}
	rem, err := timerSvc.GetRemainingLock(ctx, timer.CategorySleep, char.ID)
	if err != nil || rem < time.Hour+590*time.Second || rem > time.Hour+600*time.Second {
		t.Fatalf("sleep remaining = %v (err %v), want existing hour + 600s once", rem, err)
	}
	if inTown, err := scene.InTown(ctx, char.ID); err != nil || !inTown {
		t.Fatalf("rescue left the character outside the town (err %v)", err)
	}
}
