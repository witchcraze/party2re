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
// reserved earlier, and then removes only expired accounts.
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
	_, _, activeToken, active := a.registerAccountViaHTTP(true)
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
	run("due")
	owned(token, idle, http.StatusUnauthorized)
	a.assertRowCount(`SELECT COUNT(*) FROM players WHERE id = ?`, owner, 0)
	a.assertRowCount(`SELECT COUNT(*) FROM characters WHERE id = ?`, idle, 0)
	owned(activeToken, active, http.StatusOK)
}
