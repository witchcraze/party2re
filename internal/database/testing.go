package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/witchcraze/party2re/internal/id"
)

// OpenTestDB opens the shared database selected by PARTY2_DB_DSN and closes it
// after fixture cleanup. Missing configuration skips; opening errors fail.
func OpenTestDB(t testing.TB) *sql.DB { //lint:ignore production-deadcode shared database setup for external test packages
	t.Helper()
	if os.Getenv("PARTY2_DB_DSN") == "" {
		t.Skip("PARTY2_DB_DSN is not configured")
	}
	cfg, err := ConfigFromEnvironment()
	if err != nil {
		t.Fatalf("config test database: %v", err)
	}
	db, err := OpenWithConfig(cfg)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close test database: %v", err)
		}
	})
	return db
}

const (
	testSchemaDDLTimeout    = 60 * time.Second
	maxConcurrentSchemaCopy = 2
)

// testSchemaCopySem bounds concurrent dedicated-database DDL within a test binary
// so parallel tests do not saturate MariaDB's data dictionary and expire each
// other's setup deadlines.
var testSchemaCopySem = make(chan struct{}, maxConcurrentSchemaCopy)

func acquireSchemaCopySlot(ctx context.Context, sem chan struct{}) (func(), error) { //lint:ignore production-deadcode shared database setup for external test packages
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case sem <- struct{}{}:
		var once sync.Once
		return func() { once.Do(func() { <-sem }) }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// CreateTestDatabase copies only the requested table definitions into a dedicated
// database and drops it on cleanup. It skips without PARTY2_DB_DSN, but requires
// PARTY2_TEST_DB_ADMIN_DSN when DB tests are enabled; it never uses the shared DB
// for writes. An empty table list creates an empty database.
func CreateTestDatabase(t testing.TB, tables ...string) *sql.DB { //lint:ignore production-deadcode shared database setup for external test packages
	t.Helper()
	if os.Getenv("PARTY2_DB_DSN") == "" {
		t.Skip("PARTY2_DB_DSN is not configured")
	}
	adminDSN := os.Getenv("PARTY2_TEST_DB_ADMIN_DSN")
	if adminDSN == "" {
		t.Fatal("PARTY2_TEST_DB_ADMIN_DSN is required for dedicated database tests")
	}
	cfg, err := mysql.ParseDSN(adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	sourceCfg, err := ConfigFromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	sourceParsed, err := mysql.ParseDSN(sourceCfg.DSN)
	if err != nil {
		t.Fatal(err)
	}
	release, err := acquireSchemaCopySlot(t.Context(), testSchemaCopySem)
	if err != nil {
		t.Fatalf("wait for schema copy slot: %v", err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(t.Context(), testSchemaDDLTimeout)
	defer cancel()

	adminCfg := DefaultConfig(adminDSN)
	adminCfg.MaxOpenConns = 1
	adminCfg.MaxIdleConns = 1
	admin, err := OpenWithConfig(adminCfg)
	if err != nil {
		t.Fatal(err)
	}
	admin.SetMaxIdleConns(0)
	t.Cleanup(func() {
		if err := admin.Close(); err != nil {
			t.Error(err)
		}
	})
	name := "party2_test_" + id.New()
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE `"+name+"`"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		releaseDrop, err := acquireSchemaCopySlot(context.Background(), testSchemaCopySem)
		if err != nil {
			t.Errorf("wait for schema drop slot: %v", err)
			return
		}
		defer releaseDrop()
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), testSchemaDDLTimeout)
		defer cleanupCancel()
		if _, err := admin.ExecContext(cleanupCtx, "DROP DATABASE `"+name+"`"); err != nil {
			t.Error(err)
		}
	})
	cfg.DBName = name
	cfg.ParseTime = true
	cfg.ClientFoundRows = sourceParsed.ClientFoundRows
	db, err := OpenWithConfig(DefaultConfig(cfg.FormatDSN()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	if len(tables) == 0 {
		return db
	}
	sourceCfg.MaxOpenConns = 1
	sourceCfg.MaxIdleConns = 1
	source, err := OpenWithConfig(sourceCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := source.Close(); err != nil {
			t.Error(err)
		}
	}()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	setupComplete := false
	defer func() {
		if !setupComplete {
			// Setup failed before FOREIGN_KEY_CHECKS=1 was restored (for example on a
			// deadline-cancelled connection); discard the connection instead of querying it.
			_ = conn.Raw(func(any) error { return driver.ErrBadConn }) //lint:ignore error-swallow marks connection bad so the pool discards it
		}
		if err := conn.Close(); err != nil && (setupComplete || (!errors.Is(err, driver.ErrBadConn) && !errors.Is(err, sql.ErrConnDone))) {
			t.Error(err)
		}
	}()
	// FK checks are session-local; keep all DDL and restoration on this connection.
	if _, err := conn.ExecContext(ctx, "SET FOREIGN_KEY_CHECKS=0"); err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		var tableName, ddl string
		if err := source.QueryRowContext(ctx, "SHOW CREATE TABLE `"+strings.ReplaceAll(table, "`", "``")+"`").Scan(&tableName, &ddl); err != nil {
			t.Fatalf("read schema %s: %v", table, err)
		}
		if _, err := conn.ExecContext(ctx, ddl); err != nil {
			t.Fatalf("copy %s: %v", table, err)
		}
	}
	restoreCtx, restoreCancel := context.WithTimeout(t.Context(), testSchemaDDLTimeout)
	defer restoreCancel()
	if _, err := conn.ExecContext(restoreCtx, "SET FOREIGN_KEY_CHECKS=1"); err != nil {
		t.Fatalf("restore foreign key checks: %v", err)
	}
	setupComplete = true
	return db
}
