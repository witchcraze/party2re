package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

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
// The character's name is unique and keeps only the first two characters of name: inserting a name again right after its
// character was deleted leaves shared locks on uq_characters_name that deadlock concurrent inserts.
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
		uniqueName := sanitizeTestName(name, 2, "Ch") + id.New()[:corecharacter.MaxNameLength-2]
		char, err = corecharacter.NewWithOptions(uniqueName, "job-01", "m", nil)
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

	var createdGuild guild.Guild
	var leaderChar corecharacter.Character
	err = RunInTx(ctx, db, func(txCtx context.Context) error {
		var err error
		leaderChar, err = CreateTestCharacterWithFunds(txCtx, db, safeGuildName, leaderMoney)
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
