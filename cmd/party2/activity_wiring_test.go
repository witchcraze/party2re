package main

import (
	"net/http"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/id"
)

// The production composition records each owned command, and nothing else, as the
// acting character's gameplay save.
func TestGameplayActivityProductionWiring(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	_, _, token, hero := a.registerAccountViaHTTP(true)
	_, peerName, peerToken, peer := a.registerAccountViaHTTP(true)

	stored := func(id string) (at int64, baseline bool) {
		t.Helper()
		if err := a.db.QueryRowContext(t.Context(), `SELECT last_gameplay_at, is_baseline FROM character_activity WHERE character_id = ?`, id).Scan(&at, &baseline); err != nil {
			t.Fatal(err)
		}
		return at, baseline
	}
	const rollout = int64(1000)
	reset := func() {
		t.Helper()
		if _, err := a.db.ExecContext(t.Context(), `UPDATE character_activity SET last_gameplay_at = ?, is_baseline = TRUE WHERE character_id IN (?, ?)`, rollout, hero, peer); err != nil {
			t.Fatal(err)
		}
	}
	// assert checks which characters saved since the last reset, then resets.
	assert := func(step string, heroSaved, peerSaved bool) {
		t.Helper()
		for id, want := range map[string]bool{hero: heroSaved, peer: peerSaved} {
			at, baseline := stored(id)
			if saved := at > rollout && !baseline; saved != want || (!want && at != rollout) {
				t.Fatalf("%s: saved=%t (at=%d baseline=%t), want %t", step, saved, at, baseline, want)
			}
		}
		reset()
	}

	assert("creation", true, true)

	a.context(token, hero)
	a.command(token, hero, "nope", map[string]any{}, http.StatusNotFound)
	a.call(token, http.MethodPost, "/api/v1/characters/"+peer+"/actions", `{"action":"presence_refresh","params":{}}`, http.StatusForbidden, nil)
	a.call("invalid", http.MethodPost, "/api/v1/characters/"+hero+"/actions", `{"action":"presence_refresh","params":{}}`, http.StatusUnauthorized, nil)
	a.call(token, http.MethodGet, "/notifications", "", http.StatusOK, nil)
	assert("reads and refused requests", false, false)

	a.command(token, hero, "presence_refresh", map[string]any{}, http.StatusOK)
	assert("unchanged refresh", true, false)

	depot := a.visit(token, hero, "depot")
	assert("navigation", true, false)

	a.holdActionWait(hero)
	a.rejectedByWait(token, hero, "scene_enter", map[string]any{"destination": "bank"})
	assert("rejection while waiting", true, false)
	a.elapseActionWait(hero)

	a.offered(token, hero, depot, "depot_send_money", map[string]any{"amount": 1, "recipient_name": peerName}, http.StatusOK)
	assert("transfer", true, false)

	// しらべる shows the target's actual last save and no date for a baseline.
	inspect := func() *time.Time {
		t.Helper()
		var out struct {
			Result struct {
				LastUpdatedAt *time.Time `json:"last_updated_at"`
			} `json:"result"`
		}
		a.elapseActionWait(hero)
		a.call(token, http.MethodPost, "/api/v1/characters/"+hero+"/actions", `{"action":"player_inspect","params":{"target_character_name":"`+peerName+`"}}`, http.StatusOK, &out)
		return out.Result.LastUpdatedAt
	}
	if at := inspect(); at != nil {
		t.Fatalf("rollout baseline shown as a save: %v", at)
	}
	a.command(peerToken, peer, "presence_refresh", map[string]any{}, http.StatusOK)
	want, _ := stored(peer)
	if at := inspect(); at == nil || at.Unix() != want {
		t.Fatalf("last update = %v, want %d", at, want)
	}
}

// Entering a command from the guild room first commits the guild's own activity
// (RecordRoomPresence). That write must not carry the actor's save, which belongs
// to the command's transaction.
func TestGameplayActivityGuildRoomAtomicity(t *testing.T) {
	t.Parallel()
	a := newIsolatedScenarioApp(t)
	token, master := a.register()
	a.setGold(master, 5100)
	association := a.enter(token, master, a.context(token, master), "join_guild")
	room := a.offered(token, master, association, "guild_create", map[string]any{"name": "g" + id.New()[:7]}, http.StatusOK).Context
	if room.Scene.LocationID != "guild" {
		t.Fatalf("founder is in %s", room.Scene.LocationID)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := a.db.ExecContext(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	state := func() (notice string, saved, touched bool) {
		t.Helper()
		if err := a.db.QueryRowContext(t.Context(), `SELECT g.notice, NOT c.is_baseline, g.last_active_at > '2001-01-01'
			FROM guilds g, character_activity c WHERE g.leader_character_id = ? AND c.character_id = ?`, master, master).Scan(&notice, &saved, &touched); err != nil {
			t.Fatal(err)
		}
		return notice, saved, touched
	}
	initial, _, _ := state()
	announce := func(step string, status int, wantNotice string, wantSaved bool) {
		t.Helper()
		a.elapseActionWait(master)
		exec(`UPDATE character_activity SET last_gameplay_at = 1000, is_baseline = TRUE WHERE character_id = ?`, master)
		exec(`UPDATE guilds SET last_active_at = '2000-01-01' WHERE leader_character_id = ?`, master)
		a.offered(token, master, a.context(token, master), "guild_message", map[string]any{"message": "新しいお知らせ"}, status)
		notice, saved, touched := state()
		if notice != wantNotice || saved != wantSaved || !touched {
			t.Fatalf("%s: notice=%q saved=%t room touched=%t; want %q, %t, true", step, notice, saved, touched, wantNotice, wantSaved)
		}
	}

	exec(`CREATE TRIGGER fail_notice BEFORE UPDATE ON guilds FOR EACH ROW
		IF NEW.notice <> OLD.notice THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'notice failure'; END IF`)
	announce("failed command", http.StatusInternalServerError, initial, false)
	exec(`DROP TRIGGER fail_notice`)

	exec(`CREATE TRIGGER fail_save BEFORE UPDATE ON character_activity FOR EACH ROW
		IF NOT NEW.is_baseline THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'save failure'; END IF`)
	announce("failed save", http.StatusInternalServerError, initial, false)
	exec(`DROP TRIGGER fail_save`)

	announce("committed command", http.StatusOK, "新しいお知らせ", true)
}
