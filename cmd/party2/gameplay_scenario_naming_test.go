package main

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/witchcraze/party2re/internal/character"
)

// The Naming Hall renames the login name too (name_change.cgi:130).
func TestGameplayScenario_RenameChangesLoginName(t *testing.T) {
	t.Parallel()
	a := newIsolatedScenarioApp(t)
	playerID, _, token, hero := a.registerNamedAccount("Hero", false)
	a.registerNamedAccount("Taken", false)
	login := func(name, password string, want int) {
		t.Helper()
		a.resetRateLimits(token)
		var session struct {
			PlayerID string `json:"player_id"`
		}
		a.call("", http.MethodPost, "/sessions", fmt.Sprintf(`{"username":%q,"password":%q}`, name, password), want, &session)
		if want == http.StatusCreated && session.PlayerID != playerID {
			t.Fatalf("%s logs in as player %s, want %s", name, session.PlayerID, playerID)
		}
	}
	const password = "scenario-pass-1"
	hall := a.visit(token, hero, "naming_hall")
	refuse := func(name string, gold, status int) {
		t.Helper()
		a.setGold(hero, gold)
		a.offered(token, hero, hall, "name_change", map[string]any{"name": name}, status)
		a.assertRowCount("SELECT COUNT(*) FROM characters WHERE name = 'Hero' AND id = ?", hero, 1)
		if got := a.money(hero); got != int64(gold) {
			t.Fatalf("refused rename to %q left %d G, want %d", name, got, gold)
		}
		login("Hero", password, http.StatusCreated)
	}
	refuse("が", character.NameChangeCost-1, http.StatusConflict)
	refuse("Taken", character.NameChangeCost, http.StatusConflict)
	refuse("0", character.NameChangeCost, http.StatusBadRequest)
	if _, err := a.db.ExecContext(t.Context(), "CREATE TRIGGER fail_rename BEFORE INSERT ON character_memories FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'injected rename failure'"); err != nil {
		t.Fatal(err)
	}
	refuse("が", character.NameChangeCost, http.StatusInternalServerError)
	login("が", password, http.StatusUnauthorized)
	if _, err := a.db.ExecContext(t.Context(), "DROP TRIGGER fail_rename"); err != nil {
		t.Fatal(err)
	}

	a.elapseActionWait(hero)
	a.offered(token, hero, hall, "name_change", map[string]any{"name": "が"}, http.StatusOK)
	a.context(token, hero) // the open session stays valid
	login("が", password, http.StatusCreated)
	login("か\u3099", password, http.StatusCreated) // NFC-equivalent input
	login("が", "wrong-password-123", http.StatusUnauthorized)
	login("か", password, http.StatusUnauthorized)
	login("Hero", password, http.StatusUnauthorized)
	a.resetRateLimits(token)
	if reused, _, _, _ := a.registerNamedAccount("Hero", false); reused == playerID {
		t.Fatal("the freed name must register a new account")
	}
}
