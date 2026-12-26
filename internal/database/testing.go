package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"github.com/go-sql-driver/mysql"
	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/testutil"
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

// Re-export concurrency stress testing harness from testutil for database package tests.
type ConcurrencyStressConfig = testutil.ConcurrencyStressConfig
type ConcurrencyStressResult = testutil.ConcurrencyStressResult

var (
	GetStressConfig         = testutil.GetStressConfig
	RunConcurrentStressTest = testutil.RunConcurrentStressTest
	RunRace                 = testutil.RunRace
	RunRace2                = testutil.RunRace2
	IsDeadlockError         = testutil.IsDeadlockError
)

// sanitizeTestName ensures the name obeys domain length and character constraints (<= maxLen runes, no whitespace).
// If empty or whitespace-only, a default name with a unique suffix is generated.
// If overly long, it is safely truncated to maxLen Unicode code points (runes).
func sanitizeTestName(name string, maxLen int, defaultPrefix string) string { //lint:ignore production-deadcode shared database setup for external test packages
	var b strings.Builder
	for _, r := range name {
		if !unicode.IsSpace(r) && r != '\u3000' {
			b.WriteRune(r)
		}
	}
	cleaned := b.String()
	if cleaned == "" {
		suffix := id.New()
		suffixRunes := []rune(suffix)
		if len(suffixRunes) > 8 {
			suffixRunes = suffixRunes[:8]
		}
		prefixRunes := []rune(defaultPrefix)
		if len(prefixRunes)+1+len(suffixRunes) > maxLen {
			prefixLen := maxLen - (1 + len(suffixRunes))
			if prefixLen < 1 {
				if len(suffixRunes) > maxLen {
					return string(suffixRunes[:maxLen])
				}
				return string(suffixRunes)
			}
			prefixRunes = prefixRunes[:prefixLen]
		}
		return fmt.Sprintf("%s_%s", string(prefixRunes), string(suffixRunes))
	}
	runes := []rune(cleaned)
	if len(runes) > maxLen {
		return string(runes[:maxLen])
	}
	return cleaned
}

// testPlayerPassword is the password of every factory-created player.
const testPlayerPassword = "testpassword123"

// testPlayerTemplate hashes testPlayerPassword once: bcrypt at production cost dominated fixture setup.
var testPlayerTemplate = sync.OnceValues(func() (coreplayer.Player, error) {
	return coreplayer.New("template", testPlayerPassword, time.Now())
})

// CreateTestPlayer creates and persists a player without a character, so it has no login name.
func CreateTestPlayer(ctx context.Context, db *sql.DB) (coreplayer.Player, error) { //lint:ignore production-deadcode shared database setup for external test packages
	p, err := testPlayerTemplate()
	if err != nil {
		return coreplayer.Player{}, err
	}
	now := time.Now().UTC()
	p.ID, p.Username, p.CreatedAt, p.UpdatedAt = id.New(), "", now, now
	repo, err := NewPlayerRepository(db)
	if err != nil {
		return coreplayer.Player{}, err
	}
	if err := repo.Save(ctx, p); err != nil {
		return coreplayer.Player{}, err
	}
	return p, nil
}

// CreateTestCharacter creates and persists a character owned by a newly created test player.
func CreateTestCharacter(ctx context.Context, db *sql.DB, name string) (corecharacter.Character, error) { //lint:ignore production-deadcode shared database setup for external test packages
	return CreateTestCharacterWithFunds(ctx, db, name, corecharacter.InitialMoney)
}

// CreateTestCharacterWithFunds creates and persists a character with specified initial funds.
// Automatically ensures the name adheres to the <= 8 char constraint.
// If the sanitized label is taken, retries with a fresh eight-character name.
func CreateTestCharacterWithFunds(ctx context.Context, db *sql.DB, name string, money int) (corecharacter.Character, error) { //lint:ignore production-deadcode shared database setup for external test packages
	repo, err := NewCharacterRepository(db)
	if err != nil {
		return corecharacter.Character{}, err
	}
	var char corecharacter.Character
	err = RunInTx(ctx, db, func(txCtx context.Context) error {
		p, err := CreateTestPlayer(txCtx, db)
		if err != nil {
			return err
		}
		safeName := sanitizeTestName(name, corecharacter.MaxNameLength, "Char")
		char, err = corecharacter.NewWithOptions(safeName, "job-01", "m", nil)
		if err != nil {
			return err
		}
		char.PlayerID = p.ID
		char.Money = money
		for attempt := 0; attempt < 3; attempt++ {
			err = repo.Save(txCtx, char)
			if err == nil {
				return nil
			}
			if !errors.Is(err, character.ErrNameAlreadyTaken) {
				return err
			}
			char.Name = id.New()[:corecharacter.MaxNameLength]
		}
		return err
	})
	if err != nil {
		return corecharacter.Character{}, err
	}
	return char, nil
}

// CreateTestGuildWithLeader creates and persists a guild with an associated leader character.
func CreateTestGuildWithLeader(ctx context.Context, db *sql.DB, guildName string, leaderMoney int) (guild.Guild, corecharacter.Character, error) { //lint:ignore production-deadcode shared database setup for external test packages
	guildRepo, err := NewGuildRepository(db)
	if err != nil {
		return guild.Guild{}, corecharacter.Character{}, err
	}
	safeGuildName := sanitizeTestName(guildName, guild.MaxNameLength, "Gld")
	leaderName := sanitizeTestName(safeGuildName+"_Ldr", corecharacter.MaxNameLength, "Ldr")

	var createdGuild guild.Guild
	var leaderChar corecharacter.Character
	err = RunInTx(ctx, db, func(txCtx context.Context) error {
		var err error
		leaderChar, err = CreateTestCharacterWithFunds(txCtx, db, leaderName, leaderMoney)
		if err != nil {
			return err
		}

		now := time.Now().UTC()
		testGuild := guild.Guild{
			ID:                id.New(),
			Name:              safeGuildName,
			LeaderCharacterID: leaderChar.ID,
			Points:            0,
			Notice:            "Test Guild Notice",
			Color:             guild.DefaultColor,
			CreatedAt:         now,
			UpdatedAt:         now,
		}
		creatorMember := guild.Member{
			GuildID:     testGuild.ID,
			CharacterID: leaderChar.ID,
			Role:        guild.RoleLeader,
			Title:       guild.DefaultTitleLeader,
			JoinedAt:    now,
		}

		createdGuild, _, _, err = guildRepo.CreateGuild(txCtx, testGuild, creatorMember, 0)
		return err
	})
	if err != nil {
		return guild.Guild{}, corecharacter.Character{}, err
	}
	return createdGuild, leaderChar, nil
}

// CreateTestInventoryWithItems creates and persists an inventory populated with items for a character.
func CreateTestInventoryWithItems(ctx context.Context, db *sql.DB, charID string, items []coreitem.Instance) (coreinventory.Inventory, error) { //lint:ignore production-deadcode shared database setup for external test packages
	inv, err := coreinventory.New(charID)
	if err != nil {
		return coreinventory.Inventory{}, err
	}
	for _, it := range items {
		if err := inv.Add(it); err != nil {
			return coreinventory.Inventory{}, err
		}
	}
	invRepo, err := NewInventoryRepository(db)
	if err != nil {
		return coreinventory.Inventory{}, err
	}
	if err := invRepo.Save(ctx, inv); err != nil {
		return coreinventory.Inventory{}, err
	}
	return inv, nil
}

// CreateTestDepot creates and persists a depot with initial exDepot and items for a character.
func CreateTestDepot(ctx context.Context, db *sql.DB, charID string, exDepot int, items []coreitem.Instance) (depot.Depot, error) { //lint:ignore production-deadcode shared database setup for external test packages
	dep, err := depot.NewDepotWithCapacity(charID, 0, 0, 0)
	if err != nil {
		return depot.Depot{}, err
	}
	dep.ExDepot = exDepot
	dep.Capacity = depot.CalculateCapacity(0, exDepot, 0)
	for _, it := range items {
		if err := dep.AddItem(it); err != nil {
			return depot.Depot{}, err
		}
	}
	depotRepo, err := NewDepotRepository(db)
	if err != nil {
		return depot.Depot{}, err
	}
	if err := depotRepo.Save(ctx, dep); err != nil {
		return depot.Depot{}, err
	}
	return dep, nil
}

// RegisterCharacterCleanup registers a t.Cleanup hook that deletes the specified test
// characters (with their auto-created depots and feature rows) via CharacterRepository.Delete,
// then deletes any owning test players that no longer have remaining characters.
// Callers must register db.Close() via t.Cleanup before calling this helper so db remains open.
func RegisterCharacterCleanup(t testing.TB, db *sql.DB, chars ...corecharacter.Character) { //lint:ignore production-deadcode shared database setup for external test packages
	t.Helper()
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		charRepo, err := NewCharacterRepository(db)
		if err != nil {
			t.Errorf("cleanup NewCharacterRepository: %v", err)
			return
		}
		playerRepo, err := NewPlayerRepository(db)
		if err != nil {
			t.Errorf("cleanup NewPlayerRepository: %v", err)
			return
		}

		seenPlayers := make(map[string]struct{})
		var playerIDs []string
		for _, c := range chars {
			if c.ID == "" {
				continue
			}
			pid := c.PlayerID
			if pid == "" {
				stored, err := charRepo.FindByID(cleanupCtx, c.ID)
				if err != nil && !errors.Is(err, corecharacter.ErrNotFound) {
					t.Errorf("cleanup FindByID %s: %v", c.ID, err)
				} else if err == nil {
					pid = stored.PlayerID
				}
			}
			if err := charRepo.Delete(cleanupCtx, c.ID); err != nil {
				t.Errorf("cleanup delete character %s: %v", c.ID, err)
				continue
			}
			if pid != "" {
				if _, seen := seenPlayers[pid]; !seen {
					seenPlayers[pid] = struct{}{}
					playerIDs = append(playerIDs, pid)
				}
			}
		}

		for _, pid := range playerIDs {
			_, err := charRepo.FindByPlayerID(cleanupCtx, pid)
			if err == nil {
				continue
			}
			if !errors.Is(err, corecharacter.ErrNotFound) {
				t.Errorf("cleanup FindByPlayerID %s: %v", pid, err)
				continue
			}
			if err := playerRepo.Delete(cleanupCtx, pid); err != nil {
				t.Errorf("cleanup delete player %s: %v", pid, err)
			}
		}
	})
}

// RegisterRunCleanup registers a t.Cleanup hook that deletes the specified runs,
// including empty coordination rows, with their enrollment, recipient and receipt rows.
func RegisterRunCleanup(t testing.TB, db *sql.DB, runIDs ...string) { //lint:ignore production-deadcode shared database setup for external test packages
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		for _, runID := range runIDs {
			for _, table := range []string{"run_receipts", "run_recipients", "run_enrollments", "runs"} {
				if _, err := db.ExecContext(ctx, "DELETE FROM "+table+" WHERE run_id = ?", runID); err != nil {
					t.Errorf("cleanup DELETE %s %s: %v", table, runID, err)
				}
			}
		}
	})
}
