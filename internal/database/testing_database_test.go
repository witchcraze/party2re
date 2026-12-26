package database

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

func TestCreateTestDatabase(t *testing.T) {
	source := CreateTestDatabase(t, "players", "characters")
	ctx := context.Background()
	player, err := CreateTestPlayer(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	var sourceName string
	if err := source.QueryRowContext(ctx, "SELECT DATABASE()").Scan(&sourceName); err != nil {
		t.Fatal(err)
	}
	// Use owned source data so exact counts cannot race with other test packages.
	// Source credentials need not have access to the newly created database.
	adminCfg, err := mysql.ParseDSN(os.Getenv("PARTY2_TEST_DB_ADMIN_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	adminCfg.DBName = sourceName
	t.Setenv("PARTY2_DB_DSN", adminCfg.FormatDSN())
	var name string
	t.Run("schema only and foreign keys", func(t *testing.T) {
		// Reverse dependency order to check that schema copy is order-independent.
		db := CreateTestDatabase(t, "characters", "players")
		if err := db.QueryRowContext(ctx, "SELECT DATABASE()").Scan(&name); err != nil {
			t.Fatal(err)
		}
		if name == sourceName || !strings.HasPrefix(name, "party2_test_") {
			t.Fatalf("dedicated database = %q, source = %q", name, sourceName)
		}
		var tables, players, fkChecks int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE()").Scan(&tables); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM players").Scan(&players); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRowContext(ctx, "SELECT @@FOREIGN_KEY_CHECKS").Scan(&fkChecks); err != nil {
			t.Fatal(err)
		}
		if tables != 2 || players != 0 || fkChecks != 1 {
			t.Fatalf("tables=%d players=%d fkChecks=%d; want 2, 0, 1", tables, players, fkChecks)
		}
		var table, ddl string
		if err := db.QueryRowContext(ctx, "SHOW CREATE TABLE characters").Scan(&table, &ddl); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(ddl, "FOREIGN KEY (`player_id`) REFERENCES `players`") {
			t.Fatal("character owner foreign key was not copied")
		}
		if _, err := db.ExecContext(ctx, "DELETE FROM players"); err != nil {
			t.Fatal(err)
		}
	})
	var remaining int
	if err := source.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.schemata WHERE schema_name = ?", name).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("database %s was not dropped", name)
	}
	if err := source.QueryRowContext(ctx, "SELECT COUNT(*) FROM players WHERE id = ?", player.ID).Scan(&remaining); err != nil || remaining != 1 {
		t.Fatalf("source player changed: count=%d error=%v", remaining, err)
	}
	t.Run("empty table list", func(t *testing.T) {
		db := CreateTestDatabase(t)
		var tables int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE()").Scan(&tables); err != nil || tables != 0 {
			t.Fatalf("empty table list copied %d tables: %v", tables, err)
		}
	})
}

func TestCreateTestDatabasePropagatesClientFoundRows(t *testing.T) {
	sourceDSN := os.Getenv("PARTY2_DB_DSN")
	if sourceDSN == "" {
		t.Skip("PARTY2_DB_DSN is not configured")
	}
	adminDSN := os.Getenv("PARTY2_TEST_DB_ADMIN_DSN")
	if adminDSN == "" {
		t.Fatal("PARTY2_TEST_DB_ADMIN_DSN is required for dedicated database tests")
	}
	sourceCfg, err := mysql.ParseDSN(sourceDSN)
	if err != nil {
		t.Fatal(err)
	}
	adminCfg, err := mysql.ParseDSN(adminDSN)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		foundRows    bool
		wantAffected int64
	}{
		{foundRows: false, wantAffected: 0},
		{foundRows: true, wantAffected: 1},
	} {
		t.Run(fmt.Sprintf("clientFoundRows=%t", tc.foundRows), func(t *testing.T) {
			srcCopy := *sourceCfg
			srcCopy.ClientFoundRows = tc.foundRows
			t.Setenv("PARTY2_DB_DSN", srcCopy.FormatDSN())

			// Flip the admin DSN flag so passing requires propagation from PARTY2_DB_DSN.
			adminCopy := *adminCfg
			adminCopy.ClientFoundRows = !tc.foundRows
			t.Setenv("PARTY2_TEST_DB_ADMIN_DSN", adminCopy.FormatDSN())

			db := CreateTestDatabase(t, "players")
			ctx := context.Background()
			player, err := CreateTestPlayer(ctx, db)
			if err != nil {
				t.Fatal(err)
			}
			res, err := db.ExecContext(ctx, "UPDATE players SET last_ip = '' WHERE id = ?", player.ID)
			if err != nil {
				t.Fatal(err)
			}
			affected, err := res.RowsAffected()
			if err != nil {
				t.Fatal(err)
			}
			if affected != tc.wantAffected {
				t.Fatalf("RowsAffected() = %d, want %d (clientFoundRows=%t)", affected, tc.wantAffected, tc.foundRows)
			}
		})
	}
}

func TestCreateTestDatabaseSkipsWithoutDSN(t *testing.T) {
	t.Setenv("PARTY2_DB_DSN", "")
	returned := false
	t.Run("disabled", func(t *testing.T) {
		CreateTestDatabase(t, "players")
		returned = true
	})
	if returned {
		t.Fatal("DB-disabled fixture did not skip")
	}
}

func TestAcquireSchemaCopySlotBoundsConcurrencyAndHonorsCancellation(t *testing.T) {
	sem := make(chan struct{}, 2)

	release1, err := acquireSchemaCopySlot(t.Context(), sem)
	if err != nil {
		t.Fatalf("acquire slot 1: %v", err)
	}
	release2, err := acquireSchemaCopySlot(t.Context(), sem)
	if err != nil {
		t.Fatalf("acquire slot 2: %v", err)
	}

	// Releasing the same handle twice must not free another holder's slot.
	release1()
	release1()
	if got := len(sem); got != 1 {
		t.Fatalf("slots in use after duplicate release = %d, want 1", got)
	}
	release1, err = acquireSchemaCopySlot(t.Context(), sem)
	if err != nil {
		t.Fatalf("re-acquire slot 1: %v", err)
	}

	// Cancelled context fails immediately while all slots are held.
	cancelledCtx, cancelNow := context.WithCancel(t.Context())
	cancelNow()
	if _, err := acquireSchemaCopySlot(cancelledCtx, sem); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled acquire err = %v, want %v", err, context.Canceled)
	}

	// A blocked waiter exits promptly when its context is cancelled.
	waitCtx, cancelWait := context.WithCancel(t.Context())
	started := make(chan struct{})
	waitErr := make(chan error, 1)
	go func() {
		close(started)
		_, err := acquireSchemaCopySlot(waitCtx, sem)
		waitErr <- err
	}()
	<-started
	cancelWait()
	select {
	case err := <-waitErr:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("blocked waiter err = %v, want %v", err, context.Canceled)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("blocked waiter did not observe context cancellation")
	}

	release1()
	release2()
	if got := len(sem); got != 0 {
		t.Fatalf("slots in use after releases = %d, want 0", got)
	}

	// Cancelled context must fail deterministically even when slots are available.
	for range 20 {
		if _, err := acquireSchemaCopySlot(cancelledCtx, sem); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled acquire on free semaphore err = %v, want %v", err, context.Canceled)
		}
	}
	if got := len(sem); got != 0 {
		t.Fatalf("slots leaked after cancelled acquires on free semaphore = %d, want 0", got)
	}

	// Six concurrent callers share two slots: both slots are used, never more than two.
	const workers = 6
	var active, maxActive atomic.Int32
	var bothHeldOnce sync.Once
	bothHeld := make(chan struct{})
	releaseHolders := make(chan struct{})
	errCh := make(chan error, workers)
	var wg sync.WaitGroup

	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			release, err := acquireSchemaCopySlot(t.Context(), sem)
			if err != nil {
				errCh <- err
				return
			}
			defer release()
			cur := active.Add(1)
			for {
				prev := maxActive.Load()
				if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
					break
				}
			}
			if cur == 2 {
				bothHeldOnce.Do(func() { close(bothHeld) })
			}
			<-releaseHolders
			active.Add(-1)
		}()
	}

	select {
	case <-bothHeld:
	case <-time.After(2 * time.Second):
		close(releaseHolders)
		wg.Wait()
		t.Fatal("semaphore did not admit two concurrent holders")
	}
	close(releaseHolders)
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatalf("worker acquire failed: %v", err)
	}
	if got := maxActive.Load(); got != 2 {
		t.Fatalf("max concurrent holders = %d, want 2", got)
	}
	if got := len(sem); got != 0 {
		t.Fatalf("slots remaining after workers finished = %d, want 0", got)
	}
}

type recordingTB struct {
	testing.TB
	ctx      context.Context
	mu       sync.Mutex
	fatals   []string
	errors   []string
	cleanups []func()
}

func (r *recordingTB) Helper() {}

func (r *recordingTB) Context() context.Context {
	if r.ctx != nil {
		return r.ctx
	}
	return r.TB.Context()
}

func (r *recordingTB) Fatal(args ...any) {
	r.mu.Lock()
	r.fatals = append(r.fatals, fmt.Sprint(args...))
	r.mu.Unlock()
	runtime.Goexit()
}

func (r *recordingTB) Fatalf(format string, args ...any) {
	r.mu.Lock()
	r.fatals = append(r.fatals, fmt.Sprintf(format, args...))
	r.mu.Unlock()
	runtime.Goexit()
}

func (r *recordingTB) Error(args ...any) {
	r.mu.Lock()
	r.errors = append(r.errors, fmt.Sprint(args...))
	r.mu.Unlock()
}

func (r *recordingTB) Errorf(format string, args ...any) {
	r.mu.Lock()
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
	r.mu.Unlock()
}

func (r *recordingTB) Cleanup(fn func()) {
	r.mu.Lock()
	r.cleanups = append(r.cleanups, fn)
	r.mu.Unlock()
}

func (r *recordingTB) runCleanups() {
	for i := len(r.cleanups) - 1; i >= 0; i-- {
		r.cleanups[i]()
	}
}

func TestCreateTestDatabaseCleanupOnCopyFailure(t *testing.T) {
	if os.Getenv("PARTY2_DB_DSN") == "" {
		t.Skip("PARTY2_DB_DSN is not configured")
	}
	rec := &recordingTB{TB: t}
	done := make(chan struct{})
	go func() {
		defer close(done)
		CreateTestDatabase(rec, "players", "nonexistent_table_for_cleanup_test")
	}()
	<-done
	rec.runCleanups()

	if len(rec.fatals) != 1 || !strings.Contains(rec.fatals[0], "read schema nonexistent_table_for_cleanup_test") {
		t.Fatalf("fatals = %v, want single read schema failure", rec.fatals)
	}
	if len(rec.errors) != 0 {
		t.Fatalf("unexpected secondary/cleanup errors on failed copy: %v", rec.errors)
	}
	if len(rec.cleanups) == 0 {
		t.Fatal("expected cleanup hooks to drop the partially created database")
	}
	if got := len(testSchemaCopySem); got != 0 {
		t.Fatalf("schema copy slots leaked after failure = %d, want 0", got)
	}
}

func TestCreateTestDatabaseHonorsCancelledContext(t *testing.T) {
	if os.Getenv("PARTY2_DB_DSN") == "" {
		t.Skip("PARTY2_DB_DSN is not configured")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	rec := &recordingTB{TB: t, ctx: ctx}
	done := make(chan struct{})
	go func() {
		defer close(done)
		CreateTestDatabase(rec, "players")
	}()
	<-done
	rec.runCleanups()

	if len(rec.fatals) != 1 || !strings.Contains(rec.fatals[0], context.Canceled.Error()) {
		t.Fatalf("fatals = %v, want context canceled failure", rec.fatals)
	}
	if len(rec.errors) != 0 {
		t.Fatalf("unexpected cleanup errors on cancelled setup: %v", rec.errors)
	}
	if len(rec.cleanups) != 0 {
		t.Fatalf("expected no database creation or cleanups after cancelled slot wait, got %d", len(rec.cleanups))
	}
	if got := len(testSchemaCopySem); got != 0 {
		t.Fatalf("schema copy slots leaked after cancellation = %d, want 0", got)
	}
}
