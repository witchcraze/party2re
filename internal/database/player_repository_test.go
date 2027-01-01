package database

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
)

func TestNewPlayerRepositoryNilDB(t *testing.T) {
	repo, err := NewPlayerRepository(nil)
	if err == nil || repo != nil {
		t.Fatalf("NewPlayerRepository(nil) = (%v, %v), want error", repo, err)
	}
}

func TestPlayerRepositorySaveAndFind(t *testing.T) {
	db := OpenTestDB(t)

	repository, err := NewPlayerRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	char, err := CreateTestCharacter(context.Background(), db, "Login")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, char)
	player, err := coreplayer.New("unstored", "securepassword123", now)
	if err != nil {
		t.Fatal(err)
	}

	if err := repository.Save(context.Background(), player); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	t.Cleanup(func() {
		if delErr := repository.Delete(context.Background(), player.ID); delErr != nil {
			t.Errorf("cleanup Delete %s: %v", player.ID, delErr)
		}
	})

	// FindByID
	gotByID, err := repository.FindByID(context.Background(), player.ID)
	if err != nil {
		t.Fatalf("FindByID() error = %v", err)
	}
	if gotByID.ID != player.ID || gotByID.Username != "" || gotByID.PasswordHash != player.PasswordHash || !gotByID.CreatedAt.Equal(player.CreatedAt) {
		t.Fatalf("FindByID() = %#v, want %#v", gotByID, player)
	}

	// FindByUsername resolves the character's name
	gotByName, err := repository.FindByUsername(context.Background(), char.Name)
	if err != nil {
		t.Fatalf("FindByUsername() error = %v", err)
	}
	if gotByName.ID != char.PlayerID || gotByName.Username != char.Name {
		t.Fatalf("FindByUsername() = %#v, want player %s named %s", gotByName, char.PlayerID, char.Name)
	}

	// FindByID not found
	if _, err := repository.FindByID(context.Background(), "nonexistent_player_id"); !errors.Is(err, ErrPlayerNotFound) {
		t.Fatalf("FindByID(nonexistent) error = %v, want %v", err, ErrPlayerNotFound)
	}

	// FindByUsername not found
	if _, err := repository.FindByUsername(context.Background(), "nonexistent_username"); !errors.Is(err, ErrPlayerNotFound) {
		t.Fatalf("FindByUsername(nonexistent) error = %v, want %v", err, ErrPlayerNotFound)
	}

	// Delete player
	if err := repository.Delete(context.Background(), player.ID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}

	// Ensure player is deleted
	if _, err := repository.FindByID(context.Background(), player.ID); !errors.Is(err, ErrPlayerNotFound) {
		t.Fatalf("FindByID() after Delete() = %v, want %v", err, ErrPlayerNotFound)
	}
}

func TestPlayerRepositoryListAndBan(t *testing.T) {
	db := OpenTestDB(t)

	repository, err := NewPlayerRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	prefix := "listtest_" + time.Now().Format("150405_")
	now := time.Now().UTC().Truncate(time.Microsecond)

	p1, _ := coreplayer.New(prefix+"zeta", "pass", now)
	p1.LastIP = "10.0.0.2"
	p2, _ := coreplayer.New(prefix+"alpha", "pass", now.Add(time.Second))
	p2.LastIP = "10.0.0.1"

	if err := repository.Save(ctx, p1); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Delete(ctx, p1.ID); err != nil {
			t.Errorf("cleanup Delete %s: %v", p1.ID, err)
		}
	}()
	if err := repository.Save(ctx, p2); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Delete(ctx, p2.ID); err != nil {
			t.Errorf("cleanup Delete %s: %v", p2.ID, err)
		}
	}()

	// Test UpdateLastLogin
	newIP := "192.168.1.100"
	loginTime := now.Add(2 * time.Second)
	if err := repository.UpdateLastLogin(ctx, p1.ID, newIP, loginTime); err != nil {
		t.Fatalf("UpdateLastLogin() failed: %v", err)
	}
	gotP1, err := repository.FindByID(ctx, p1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotP1.LastIP != newIP {
		t.Errorf("expected LastIP %q, got %q", newIP, gotP1.LastIP)
	}

	// Test UpdateBannedAt
	banTime := now.Add(3 * time.Second)
	if err := repository.UpdateBannedAt(ctx, p1.ID, &banTime); err != nil {
		t.Fatalf("UpdateBannedAt() failed: %v", err)
	}
	gotP1Banned, err := repository.FindByID(ctx, p1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !gotP1Banned.IsBanned() {
		t.Fatal("expected player to be banned")
	}

	// Non-existent player ban
	if err := repository.UpdateBannedAt(ctx, "nonexistent-id", &banTime); !errors.Is(err, ErrPlayerNotFound) {
		t.Fatalf("expected ErrPlayerNotFound for nonexistent player, got %v", err)
	}

	// Test List sorts
	for _, sortType := range []string{"name", "updated_at", "addr", "invalid"} {
		list, err := repository.List(ctx, sortType)
		if err != nil {
			t.Fatalf("List(%s) failed: %v", sortType, err)
		}
		if len(list) < 2 {
			t.Fatalf("expected at least 2 players in list, got %d", len(list))
		}
	}
}

func playerIsolatedDB(t *testing.T) (*sql.DB, *PlayerRepository) {
	t.Helper()
	db := CreateTestDatabase(t, []string{"players", "system_maintenance", "player_api_tokens"}...)
	repo, err := NewPlayerRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	return db, repo
}

func TestPlayerRepositoryCountActiveAndLock(t *testing.T) {
	db, repository := playerIsolatedDB(t)

	ctx := context.Background()
	// Seed the reserved non-playable system principal as migration 015 does.
	if _, err := db.ExecContext(ctx, `INSERT INTO players (id, password_hash, created_at) VALUES ('system', 'system_hash', UTC_TIMESTAMP(6))`); err != nil {
		t.Fatalf("seed system principal: %v", err)
	}
	var systemCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM players WHERE id = 'system'`).Scan(&systemCount); err != nil || systemCount != 1 {
		t.Fatalf("expected seeded system principal row, count=%d err=%v", systemCount, err)
	}

	initialCount, err := repository.CountActive(ctx)
	if err != nil {
		t.Fatalf("CountActive() initial failed: %v", err)
	}
	if initialCount != 0 {
		t.Fatalf("CountActive() with only system principal = %d, want 0", initialCount)
	}

	prefix := "counttest_" + time.Now().Format("150405_")
	now := time.Now().UTC().Truncate(time.Microsecond)
	p, err := coreplayer.New(prefix+"user", "password123", now)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Save new player -> count increments
	if err := repository.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Delete(ctx, p.ID); err != nil {
			t.Errorf("cleanup Delete %s: %v", p.ID, err)
		}
	}()

	afterSaveCount, err := repository.CountActive(ctx)
	if err != nil {
		t.Fatalf("CountActive() after save failed: %v", err)
	}
	if afterSaveCount != initialCount+1 {
		t.Fatalf("expected active count %d, got %d", initialCount+1, afterSaveCount)
	}

	// 2. Soft-ban player -> count decrements (slot naturally recovered)
	banTime := now.Add(time.Second)
	if err := repository.UpdateBannedAt(ctx, p.ID, &banTime); err != nil {
		t.Fatalf("UpdateBannedAt() failed: %v", err)
	}

	afterBanCount, err := repository.CountActive(ctx)
	if err != nil {
		t.Fatalf("CountActive() after ban failed: %v", err)
	}
	if afterBanCount != initialCount {
		t.Fatalf("expected active count after soft-ban to revert to %d, got %d", initialCount, afterBanCount)
	}

	// 3. Unban player -> count increments back
	if err := repository.UpdateBannedAt(ctx, p.ID, nil); err != nil {
		t.Fatalf("UpdateBannedAt(nil) failed: %v", err)
	}

	afterUnbanCount, err := repository.CountActive(ctx)
	if err != nil {
		t.Fatalf("CountActive() after unban failed: %v", err)
	}
	if afterUnbanCount != initialCount+1 {
		t.Fatalf("expected active count after unban to be %d, got %d", initialCount+1, afterUnbanCount)
	}

	// 4. Delete player -> count decrements back to initial
	if err := repository.Delete(ctx, p.ID); err != nil {
		t.Fatalf("Delete() failed: %v", err)
	}

	afterDeleteCount, err := repository.CountActive(ctx)
	if err != nil {
		t.Fatalf("CountActive() after delete failed: %v", err)
	}
	if afterDeleteCount != initialCount {
		t.Fatalf("expected active count after delete to revert to %d, got %d", initialCount, afterDeleteCount)
	}

	// 5. Verify LockRegistrationForUpdate under ambient transaction
	err = RunInTx(ctx, db, func(txCtx context.Context) error {
		if err := repository.LockRegistrationForUpdate(txCtx); err != nil {
			return err
		}
		c, err := repository.CountActive(txCtx)
		if err != nil {
			return err
		}
		if c != initialCount {
			t.Errorf("expected count inside tx %d, got %d", initialCount, c)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("RunInTx with LockRegistrationForUpdate failed: %v", err)
	}

	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM players WHERE id = 'system'`).Scan(&systemCount); err != nil || systemCount != 1 {
		t.Fatalf("expected system principal to remain preserved, count=%d err=%v", systemCount, err)
	}
}

func TestPlayerRepositoryUpdatePasswordHash(t *testing.T) {
	db := OpenTestDB(t)
	repository, err := NewPlayerRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	p, err := coreplayer.New("pwtest_"+time.Now().Format("150405.000000"), "pass", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Delete(ctx, p.ID); err != nil {
			t.Errorf("cleanup Delete %s: %v", p.ID, err)
		}
	}()

	if err := repository.UpdatePasswordHash(ctx, p.ID, "replaced-hash"); err != nil {
		t.Fatal(err)
	}
	got, err := repository.FindByID(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.PasswordHash != "replaced-hash" {
		t.Fatalf("PasswordHash = %q", got.PasswordHash)
	}
	if err := repository.UpdatePasswordHash(ctx, "nonexistent-id", "x"); !errors.Is(err, ErrPlayerNotFound) {
		t.Fatalf("unknown player err = %v, want ErrPlayerNotFound", err)
	}
}

func TestPlayerRepositoryListExcludesSystemPrincipal(t *testing.T) {
	db := CreateTestDatabase(t, "players", "characters", "character_depots", "character_activity", "player_api_tokens")
	repository, err := NewPlayerRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	charRepo, err := NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `INSERT INTO players (id, password_hash, created_at) VALUES ('system', 'system_hash', UTC_TIMESTAMP(6))`); err != nil {
		t.Fatalf("seed system principal: %v", err)
	}

	sorts := []string{"addr", "name", "updated_at", "ldate", "", "invalid"}
	for _, sort := range sorts {
		list, err := repository.List(ctx, sort)
		if err != nil {
			t.Fatalf("List(%q) with only system principal failed: %v", sort, err)
		}
		if len(list) != 0 {
			t.Fatalf("List(%q) with only system principal = %d rows, want 0", sort, len(list))
		}
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	p1, err := coreplayer.New("alpha", "pass12345678901", now)
	if err != nil {
		t.Fatal(err)
	}
	p1.LastIP = "10.0.0.2"
	p1.UpdatedAt = now.Add(time.Second)

	p2, err := coreplayer.New("beta", "pass12345678901", now)
	if err != nil {
		t.Fatal(err)
	}
	p2.LastIP = "10.0.0.1"
	p2.UpdatedAt = now

	for _, p := range []coreplayer.Player{p1, p2} {
		if err := repository.Save(ctx, p); err != nil {
			t.Fatalf("Save(%s) failed: %v", p.ID, err)
		}
		c, err := corecharacter.NewWithOptions(p.Username, "job-01", "m", nil)
		if err != nil {
			t.Fatal(err)
		}
		c.PlayerID = p.ID
		if err := charRepo.Save(ctx, c); err != nil {
			t.Fatalf("charRepo.Save(%s) failed: %v", c.Name, err)
		}
	}

	for _, sort := range sorts {
		list, err := repository.List(ctx, sort)
		if err != nil {
			t.Fatalf("List(%q) failed: %v", sort, err)
		}
		if len(list) != 2 {
			t.Fatalf("List(%q) = %d players, want 2", sort, len(list))
		}
		for _, p := range list {
			if p.ID == "system" {
				t.Fatalf("List(%q) unexpectedly included system principal", sort)
			}
		}
		var wantIDs []string
		switch sort {
		case "name", "updated_at", "ldate":
			wantIDs = []string{p1.ID, p2.ID}
		default:
			wantIDs = []string{p2.ID, p1.ID}
		}
		if list[0].ID != wantIDs[0] || list[1].ID != wantIDs[1] {
			t.Fatalf("List(%q) order = [%s, %s], want [%s, %s]", sort, list[0].ID, list[1].ID, wantIDs[0], wantIDs[1])
		}
	}

	var systemCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM players WHERE id = 'system'`).Scan(&systemCount); err != nil || systemCount != 1 {
		t.Fatalf("expected system principal to remain preserved, count=%d err=%v", systemCount, err)
	}
}

func TestPlayerRepositoryProtectsSystemPrincipalMutations(t *testing.T) {
	db := CreateTestDatabase(t, "players", "characters", "player_api_tokens")
	repository, err := NewPlayerRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `INSERT INTO players (id, password_hash, created_at) VALUES (?, 'system_hash', UTC_TIMESTAMP(6))`, coreplayer.SystemPlayerID); err != nil {
		t.Fatalf("seed system principal: %v", err)
	}

	banTime := time.Now().UTC().Truncate(time.Microsecond)
	for _, targetID := range []string{coreplayer.SystemPlayerID, "SYSTEM", " system "} {
		if err := repository.UpdatePasswordHash(ctx, targetID, "new-hash"); !errors.Is(err, ErrPlayerNotFound) {
			t.Fatalf("UpdatePasswordHash(%q) = %v, want ErrPlayerNotFound", targetID, err)
		}
		if err := repository.UpdateBannedAt(ctx, targetID, &banTime); !errors.Is(err, ErrPlayerNotFound) {
			t.Fatalf("UpdateBannedAt(%q) = %v, want ErrPlayerNotFound", targetID, err)
		}
		if err := repository.UpdateLastLogin(ctx, targetID, "127.0.0.1", banTime); err != nil {
			t.Fatalf("UpdateLastLogin(%q) = %v, want nil", targetID, err)
		}
		if err := repository.Delete(ctx, targetID); err != nil {
			t.Fatalf("Delete(%q) = %v, want nil", targetID, err)
		}
	}

	got, err := repository.FindByID(ctx, coreplayer.SystemPlayerID)
	if err != nil {
		t.Fatalf("FindByID(system) after blocked mutations: %v", err)
	}
	if got.PasswordHash != "system_hash" {
		t.Fatalf("system password_hash = %q, want system_hash", got.PasswordHash)
	}
	if got.BannedAt != nil {
		t.Fatalf("system banned_at = %v, want nil", got.BannedAt)
	}
	if got.LastIP != "" {
		t.Fatalf("system last_ip = %q, want empty", got.LastIP)
	}
}

func TestPlayerRepositoryListSortLdate(t *testing.T) {
	db := CreateTestDatabase(t, "players", "characters", "character_depots", "character_activity", "player_api_tokens")
	// Pin a single connection so SET SESSION time_zone applies to List queries below.
	db.SetMaxOpenConns(1)

	repository, err := NewPlayerRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	charRepo, err := NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	mustSavePlayer := func(name, ip string, updatedAt time.Time) coreplayer.Player {
		t.Helper()
		p, err := coreplayer.New(name, "pass12345678901", base)
		if err != nil {
			t.Fatal(err)
		}
		p.LastIP = ip
		p.UpdatedAt = updatedAt
		if err := repository.Save(ctx, p); err != nil {
			t.Fatalf("Save(%s): %v", name, err)
		}
		return p
	}
	mustSaveCharacter := func(p coreplayer.Player) corecharacter.Character {
		t.Helper()
		c, err := corecharacter.NewWithOptions(p.Username, "job-01", "m", nil)
		if err != nil {
			t.Fatal(err)
		}
		c.PlayerID = p.ID
		if err := charRepo.Save(ctx, c); err != nil {
			t.Fatalf("charRepo.Save(%s): %v", p.Username, err)
		}
		return c
	}

	// 1. Oldest updated_at, newest real gameplay save (+3h).
	pSavedNewest := mustSavePlayer("delta", "10.0.0.4", base.Add(-4*time.Hour))
	cSavedNewest := mustSaveCharacter(pSavedNewest)
	savedNewestAt := base.Add(3 * time.Hour)
	if _, err := db.ExecContext(ctx, `INSERT INTO character_activity (character_id, last_gameplay_at) VALUES (?, ?)`, cSavedNewest.ID, savedNewestAt.Unix()); err != nil {
		t.Fatal(err)
	}

	// 2. Character-less account: falls back to updated_at (+2h).
	pCharless := mustSavePlayer("charless", "10.0.0.3", base.Add(2*time.Hour))

	// 3. Character without a stored save: falls back to updated_at (+1h).
	pUnsaved := mustSavePlayer("bravo", "10.0.0.2", base.Add(1*time.Hour))
	mustSaveCharacter(pUnsaved)

	// 4. Newest updated_at (+5h, e.g. recent login), but oldest real gameplay save (-1h).
	pSavedOlder := mustSavePlayer("alpha", "10.0.0.1", base.Add(5*time.Hour))
	cSavedOlder := mustSaveCharacter(pSavedOlder)
	savedOlderAt := base.Add(-1 * time.Hour)
	if _, err := db.ExecContext(ctx, `INSERT INTO character_activity (character_id, last_gameplay_at) VALUES (?, ?)`, cSavedOlder.ID, savedOlderAt.Unix()); err != nil {
		t.Fatal(err)
	}

	checkLdate := func(label string) {
		t.Helper()
		list, err := repository.List(ctx, "ldate")
		if err != nil {
			t.Fatalf("%s: List(ldate) failed: %v", label, err)
		}
		wantOrder := []string{pSavedNewest.ID, pCharless.ID, pUnsaved.ID, pSavedOlder.ID}
		if len(list) != len(wantOrder) {
			t.Fatalf("%s: got %d players, want %d", label, len(list), len(wantOrder))
		}
		for i, wantID := range wantOrder {
			if list[i].ID != wantID {
				t.Fatalf("%s: index %d = %s, want %s (full order: %v)", label, i, list[i].ID, wantID, []string{list[0].ID, list[1].ID, list[2].ID, list[3].ID})
			}
		}
		if list[0].LastSavedAt == nil || !list[0].LastSavedAt.Equal(savedNewestAt) {
			t.Errorf("%s: savedNewest LastSavedAt = %v, want %v", label, list[0].LastSavedAt, savedNewestAt)
		}
		if list[1].LastSavedAt != nil {
			t.Errorf("%s: charless LastSavedAt = %v, want nil", label, list[1].LastSavedAt)
		}
		if list[2].LastSavedAt != nil {
			t.Errorf("%s: unsaved LastSavedAt = %v, want nil", label, list[2].LastSavedAt)
		}
		if list[3].LastSavedAt == nil || !list[3].LastSavedAt.Equal(savedOlderAt) {
			t.Errorf("%s: savedOlder LastSavedAt = %v, want %v", label, list[3].LastSavedAt, savedOlderAt)
		}
	}

	checkLdate("default session timezone")

	// Verify fallback conversion is independent of the MySQL session time zone.
	if _, err := db.ExecContext(ctx, `SET SESSION time_zone = '+09:00'`); err != nil {
		t.Fatalf("SET SESSION time_zone: %v", err)
	}
	checkLdate("+09:00 session timezone")

	// Verify sort=updated_at still orders by players.updated_at DESC.
	byUpdated, err := repository.List(ctx, "updated_at")
	if err != nil {
		t.Fatalf("List(updated_at) failed: %v", err)
	}
	wantUpdated := []string{pSavedOlder.ID, pCharless.ID, pUnsaved.ID, pSavedNewest.ID}
	for i, wantID := range wantUpdated {
		if byUpdated[i].ID != wantID {
			t.Fatalf("updated_at index %d = %s, want %s", i, byUpdated[i].ID, wantID)
		}
	}

	// Verify sort=addr and sort=name remain unchanged.
	byAddr, err := repository.List(ctx, "addr")
	if err != nil {
		t.Fatalf("List(addr) failed: %v", err)
	}
	wantAddr := []string{pSavedOlder.ID, pUnsaved.ID, pCharless.ID, pSavedNewest.ID}
	for i, wantID := range wantAddr {
		if byAddr[i].ID != wantID {
			t.Fatalf("addr index %d = %s, want %s", i, byAddr[i].ID, wantID)
		}
	}

	byName, err := repository.List(ctx, "name")
	if err != nil {
		t.Fatalf("List(name) failed: %v", err)
	}
	// Character-less player has empty username "", sorting before "alpha", "bravo", "delta".
	wantName := []string{pCharless.ID, pSavedOlder.ID, pUnsaved.ID, pSavedNewest.ID}
	for i, wantID := range wantName {
		if byName[i].ID != wantID {
			t.Fatalf("name index %d = %s, want %s", i, byName[i].ID, wantID)
		}
	}
}

func TestPlayerRepositoryThemeBelongsToTheAccount(t *testing.T) {
	db, ctx := OpenTestDB(t), context.Background()
	repo, err := NewPlayerRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	var ids, players []string
	for _, name := range []string{"Themed", "Plain"} {
		c, err := CreateTestCharacter(ctx, db, name)
		if err != nil {
			t.Fatal(err)
		}
		RegisterCharacterCleanup(t, db, c)
		ids, players = append(ids, c.ID), append(players, c.PlayerID)
	}
	login := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := repo.UpdateLastLogin(ctx, players[0], "", login); err != nil {
		t.Fatal(err)
	}
	for _, chosen := range []string{"lantern", "lantern", "@default"} {
		if err := repo.SetTheme(ctx, ids[0], chosen); err != nil {
			t.Fatal(err)
		}
		for i, want := range []string{chosen, ""} {
			if got, err := repo.Theme(ctx, ids[i]); err != nil || got != want {
				t.Errorf("character %d has %q, %v, want %q", i, got, err, want)
			}
		}
	}
	// The administrator reads updated_at as the last login.
	if p, err := repo.FindByID(ctx, players[0]); err != nil || !p.UpdatedAt.Equal(login) {
		t.Errorf("updated_at = %v, %v, want the last login", p.UpdatedAt, err)
	}
	if _, err := repo.Theme(ctx, "missing"); !errors.Is(err, ErrPlayerNotFound) {
		t.Errorf("no such character: %v", err)
	}
}
