package player_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/player"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type nopSessionRepo struct{}

func (n *nopSessionRepo) Save(context.Context, coreplayer.Session) error { return nil }
func (n *nopSessionRepo) FindByID(context.Context, string) (coreplayer.Session, error) {
	return coreplayer.Session{}, nil
}
func (n *nopSessionRepo) Revoke(context.Context, string) error               { return nil }
func (n *nopSessionRepo) DeleteByPlayerID(context.Context, string) error     { return nil }
func (n *nopSessionRepo) RevokeOthers(context.Context, string, string) error { return nil }

func registrationIsolatedDB(t *testing.T) (*sql.DB, *database.PlayerRepository) {
	t.Helper()
	db := database.CreateTestDatabase(t, []string{"characters", "character_activity", "character_presence_snapshots", "character_depots", "character_profiles", "guild_members", "guilds", "players", "system_maintenance", "player_api_tokens"}...)
	repo, err := database.NewPlayerRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	return db, repo
}

func TestPlayerRegistration_ConcurrentStress_MariaDB(t *testing.T) {
	db, playerRepo := registrationIsolatedDB(t)

	ctx := context.Background()
	initialCount, err := playerRepo.CountActive(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// We allow exactly M = 3 new players above current initialCount
	const allowedSlots = 3
	maxPlayers := initialCount + allowedSlots

	txProvider := database.NewTransactionProvider(db)
	repo, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	chars, err := character.NewService(repo, socialtest.Character(), character.WithTransactionProvider(txProvider), character.WithTransactionRunner(txtest.UnusedRunner{}))
	if err != nil {
		t.Fatal(err)
	}
	svc, err := player.NewService(
		playerRepo,
		&nopSessionRepo{}, player.WithStubs,
		player.WithTransactionProvider(txProvider),
		player.WithMaxPlayers(maxPlayers), player.WithCharacterService(chars),
	)
	if err != nil {
		t.Fatal(err)
	}

	cfg := testutil.ConcurrencyStressConfig{
		Workers:      6,
		OpsPerWorker: 2,
	}

	res := testutil.RunConcurrentStressTest(t, cfg, func(workerID, op int) error {
		username := fmt.Sprintf("w%dop%d", workerID, op)
		_, err := svc.Register(ctx, username, "stresspass12345", corecharacter.CreationOptions{JobID: "job-01", Gender: "m"})

		return err
	})

	if res.Deadlocks != 0 {
		t.Fatalf("expected 0 deadlocks, got %d", res.Deadlocks)
	}

	// Exactly allowedSlots registrations must succeed
	if res.Successes != int64(allowedSlots) {
		t.Fatalf("expected exactly %d successful registrations, got %d (failures: %d)", allowedSlots, res.Successes, res.Failures)
	}

	// All other attempts must fail
	expectedFailures := res.TotalOps - int64(allowedSlots)
	if res.Failures != expectedFailures {
		t.Fatalf("expected %d failures, got %d", expectedFailures, res.Failures)
	}

	// Final active count in MariaDB must equal maxPlayers exactly
	finalCount, err := playerRepo.CountActive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if finalCount != maxPlayers {
		t.Fatalf("expected final count %d, got %d", maxPlayers, finalCount)
	}
	var complete int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM players p
 JOIN characters c ON c.player_id = p.id
 JOIN character_depots d ON d.character_id = c.id
 JOIN character_activity a ON a.character_id = c.id WHERE a.is_baseline = FALSE`).Scan(&complete); err != nil || complete != allowedSlots {
		t.Fatalf("complete registrations = %d, want %d, err=%v", complete, allowedSlots, err)
	}
}

func TestPlayerRegistration_SystemPrincipalExcludedFromLimit_MariaDB(t *testing.T) {
	db, playerRepo := registrationIsolatedDB(t)

	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `INSERT INTO players (id, password_hash, created_at) VALUES ('system', 'system_hash', UTC_TIMESTAMP(6))`); err != nil {
		t.Fatalf("seed system principal: %v", err)
	}

	count, err := playerRepo.CountActive(ctx)
	if err != nil {
		t.Fatalf("CountActive() failed: %v", err)
	}
	if count != 0 {
		t.Fatalf("CountActive() with seeded system principal = %d, want 0", count)
	}

	txProvider := database.NewTransactionProvider(db)
	charRepo, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	chars, err := character.NewService(charRepo, socialtest.Character(), character.WithTransactionProvider(txProvider), character.WithTransactionRunner(txtest.UnusedRunner{}))
	if err != nil {
		t.Fatal(err)
	}
	svc, err := player.NewService(
		playerRepo,
		&nopSessionRepo{}, player.WithStubs,
		player.WithTransactionProvider(txProvider),
		player.WithMaxPlayers(1),
		player.WithCharacterService(chars),
	)
	if err != nil {
		t.Fatal(err)
	}

	opts := corecharacter.CreationOptions{JobID: "job-01", Gender: "m"}
	first, err := svc.Register(ctx, "alpha", "firstpass123456", opts)
	if err != nil {
		t.Fatalf("first registration failed with maxPlayers=1: %v", err)
	}

	count, err = playerRepo.CountActive(ctx)
	if err != nil {
		t.Fatalf("CountActive() after first registration failed: %v", err)
	}
	if count != 1 {
		t.Fatalf("CountActive() after first registration = %d, want 1", count)
	}

	if _, err := svc.Register(ctx, "beta", "secondpass12345", opts); !errors.Is(err, coreplayer.ErrRegistrationLimitReached) {
		t.Fatalf("second registration err = %v, want %v", err, coreplayer.ErrRegistrationLimitReached)
	}

	// Banning the first player frees the single slot without affecting the system principal.
	banAt := time.Now().UTC().Truncate(time.Microsecond)
	if err := playerRepo.UpdateBannedAt(ctx, first.ID, &banAt); err != nil {
		t.Fatalf("UpdateBannedAt() failed: %v", err)
	}
	if _, err := svc.Register(ctx, "beta", "secondpass12345", opts); err != nil {
		t.Fatalf("registration after banning first player failed: %v", err)
	}
	if _, err := svc.Register(ctx, "gamma", "thirdpass123456", opts); !errors.Is(err, coreplayer.ErrRegistrationLimitReached) {
		t.Fatalf("third registration err = %v, want %v", err, coreplayer.ErrRegistrationLimitReached)
	}

	if _, err := playerRepo.FindByID(ctx, "system"); err != nil {
		t.Fatalf("expected system principal to remain preserved: %v", err)
	}
}
