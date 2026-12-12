package main

import (
	"net/http"
	"testing"
	"time"
)

// The production composition records each owned command, and nothing else, as the
// acting character's gameplay save.
func TestGameplayActivityProductionWiring(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	token, hero := a.register()
	peerToken, peer := a.register()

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

	a.offered(token, hero, depot, "depot_send_money", map[string]any{"amount": 1, "recipient_character_id": peer}, http.StatusOK)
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
		a.call(token, http.MethodPost, "/api/v1/characters/"+hero+"/actions", `{"action":"player_inspect","params":{"target_character_id":"`+peer+`"}}`, http.StatusOK, &out)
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
