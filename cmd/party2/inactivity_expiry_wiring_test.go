package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	corescheduling "github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/scheduling"
)

// The production composition deletes nothing until it is enabled, even from a run
// reserved earlier, and then removes only expired accounts. Deletion by either path
// clears the character's Valkey state.
func TestInactivityExpiryProductionWiring(t *testing.T) {
	t.Setenv("PARTY2_INACTIVITY_DELETE_ENABLED", "")
	a := newIsolatedScenarioApp(t)
	queue := scheduling.NewService(scheduling.NewValkeyRepository(a.valkey))
	reserved := func() []corescheduling.ScheduledAction {
		t.Helper()
		actions, err := queue.FindPendingByActorID(t.Context(), "character:inactivity_expiry")
		if err != nil {
			t.Fatal(err)
		}
		return actions
	}
	run := func(id string) {
		t.Helper()
		a.worker.ProcessAction(t.Context(), corescheduling.ScheduledAction{ID: id, ActionType: character.ActionTypeInactivityExpiry,
			ActorID: "character:inactivity_expiry", ExecuteAt: time.Now(), State: corescheduling.StatePending})
	}
	owned := func(token, id string, want int) {
		t.Helper()
		a.call(token, http.MethodGet, "/characters/"+id, "", want, nil)
	}
	owner, _, token, idle := a.registerAccountViaHTTP(false)
	_, _, activeToken, active := a.registerAccountViaHTTP(false)
	if _, err := a.db.ExecContext(t.Context(), `UPDATE character_activity SET last_gameplay_at = last_gameplay_at - 31 * 86400`); err != nil {
		t.Fatal(err)
	}
	a.command(activeToken, active, "presence_refresh", map[string]any{}, http.StatusOK)

	if actions := reserved(); len(actions) != 0 {
		t.Fatalf("disabled deletion reserved %+v", actions)
	}
	run("stale")
	owned(token, idle, http.StatusOK)

	t.Setenv("PARTY2_INACTIVITY_DELETE_ENABLED", "true")
	t.Setenv("PARTY2_INACTIVITY_RETENTION_DAYS", "30")
	a.restart()
	if actions := reserved(); len(actions) != 1 || !strings.HasSuffix(actions[0].ExecuteAt.UTC().Format(time.RFC3339), "T15:00:00Z") {
		t.Fatalf("reservation = %+v, want the next JST midnight", actions)
	}
	owned(token, idle, http.StatusOK)
	stateKeys := func(id string) []string {
		return []string{"party2:costume:active:" + id, "party2:timer:sleep:" + id, "party2:timer:asleep:" + id, "party2:timer:dungeon_once:" + id, "party2:playercontext:navigation:" + id}
	}
	stored := func(id string) int64 {
		t.Helper()
		n, err := a.valkey.Do(t.Context(), a.valkey.B().Exists().Key(stateKeys(id)...).Build()).AsInt64()
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, id := range []string{idle, active} {
		for _, key := range stateKeys(id) {
			if err := a.valkey.Do(t.Context(), a.valkey.B().Set().Key(key).Value("{}").Build()).Error(); err != nil {
				t.Fatal(err)
			}
		}
	}
	run("due")
	owned(token, idle, http.StatusUnauthorized)
	a.assertRowCount(`SELECT COUNT(*) FROM players WHERE id = ?`, owner, 0)
	a.assertRowCount(`SELECT COUNT(*) FROM characters WHERE id = ?`, idle, 0)
	owned(activeToken, active, http.StatusOK)
	if gone, kept := stored(idle), stored(active); gone != 0 || kept != 5 {
		t.Fatalf("state keys after expiry = %d expired, %d active; want 0 and 5", gone, kept)
	}
	a.call(activeToken, http.MethodDelete, "/players/me", `{"password":"scenario-pass-1"}`, http.StatusOK, nil)
	if n := stored(active); n != 0 {
		t.Fatalf("%d state keys survived account deletion", n)
	}
}
