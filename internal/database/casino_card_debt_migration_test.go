package database

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCasinoCardDebtMigration(t *testing.T) {
	db := CreateTestDatabase(t)
	ctx := t.Context()
	exec := func(query string) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	apply := func(name string) {
		t.Helper()
		sql, err := os.ReadFile(filepath.Join("..", "..", "migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		for _, statement := range strings.Split(string(sql), ";") {
			if query := strings.TrimSpace(statement); query != "" {
				exec(query)
			}
		}
	}

	exec("CREATE TABLE schema_migrations (version VARCHAR(255) PRIMARY KEY)")
	exec("CREATE TABLE characters (id CHAR(32) PRIMARY KEY)")
	apply("017_casino.sql")
	exec("INSERT INTO characters (id) VALUES ('player')")
	exec("INSERT INTO casino_accounts (character_id, coins) VALUES ('player', 5)")
	const migration = "155_casino_card_bet_debt.sql"
	apply(migration)
	apply(migration)

	repo, err := NewCasinoRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	if acc, err := repo.GetAccount(ctx, "player"); err != nil || acc.Coins != 5 {
		t.Fatalf("migration changed existing balance: %+v, %v", acc, err)
	}
	if acc, err := repo.DebitCardBet(ctx, "player", 10); err != nil || acc.Coins != -5 {
		t.Fatalf("expected debt after migration: %+v, %v", acc, err)
	}
	const restoreCheck = "ALTER TABLE casino_accounts ADD CONSTRAINT chk_casino_accounts_coins CHECK (coins >= 0)"
	if _, err := db.ExecContext(ctx, restoreCheck); err == nil {
		t.Fatal("restored check accepted an existing negative balance")
	}
	if _, err := repo.AdjustCoins(ctx, "player", 5); err != nil {
		t.Fatal(err)
	}
	exec(restoreCheck)
	if _, err := repo.DebitCardBet(ctx, "player", 1); err == nil {
		t.Fatal("restored check accepted a new negative balance")
	}
	apply(migration)
	if acc, err := repo.DebitCardBet(ctx, "player", 1); err != nil || acc.Coins != -1 {
		t.Fatalf("forward migration did not restore support for debt: %+v, %v", acc, err)
	}

	exec("INSERT INTO characters (id) VALUES ('solvent')")
	exec("INSERT INTO casino_accounts (character_id, coins) VALUES ('solvent', 7)")
	apply("178_clear_casino_card_debt.sql")
	for id, want := range map[string]int64{"player": 0, "solvent": 7} {
		if acc, err := repo.GetAccount(ctx, id); err != nil || acc.Coins != want {
			t.Fatalf("%s after clearing debt: %+v, %v; want %d", id, acc, err, want)
		}
	}
}
