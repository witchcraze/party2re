package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/id"
)

type presenceList struct {
	ObservedAt  time.Time        `json:"observed_at"`
	OnlineCount int              `json:"online_count"`
	LoginLimit  int              `json:"login_limit"`
	Characters  []map[string]any `json:"characters"`
}

func (a *scenarioApp) presence() presenceList {
	a.t.Helper()
	var out presenceList
	a.call("", http.MethodGet, "/api/v1/presence", "", http.StatusOK, &out)
	if out.OnlineCount != len(out.Characters) || out.LoginLimit != 999 {
		a.t.Fatalf("count %d (limit %d) for %d rows", out.OnlineCount, out.LoginLimit, len(out.Characters))
	}
	return out
}

// find returns the character's public row, or nil when it is offline.
func (p presenceList) find(characterID string) map[string]any {
	for _, row := range p.Characters {
		if row["id"] == characterID {
			return row
		}
	}
	return nil
}

// forgetPresence makes the character look as if its last sampled save had expired.
func (a *scenarioApp) forgetPresence(characterID string) {
	a.t.Helper()
	for _, q := range []string{
		`DELETE FROM character_presence_snapshots WHERE character_id = ?`,
		`UPDATE character_activity SET presence_sampled_at = NULL WHERE character_id = ?`,
	} {
		if _, err := a.db.ExecContext(a.t.Context(), q, characterID); err != nil {
			a.t.Fatal(err)
		}
	}
}

// Observation discards rows table-wide, so this journey owns its database.
func TestPublicPresenceProductionWiring(t *testing.T) {
	t.Parallel()
	a := newIsolatedScenarioApp(t)
	a.adminKey = "presence-admin-" + id.New()[:8]
	a.restart()
	playerID, name, token, hero := a.registerAccountViaHTTP(false)
	peerToken, peer := a.register()
	actions := "/api/v1/characters/" + hero + "/actions"
	enter := func(token, body string, status int) {
		t.Helper()
		a.call(token, http.MethodPost, actions, `{"action":"presence_enter","params":`+body+`}`, status, nil)
	}

	a.forgetPresence(hero)
	a.forgetPresence(peer)
	if got := a.presence(); got.OnlineCount != 0 || got.Characters == nil || got.ObservedAt.Location() != time.UTC {
		t.Fatalf("idle list: %+v", got)
	}
	// Reads, refused requests and invalid messages publish nothing.
	a.context(token, hero)
	a.call(token, http.MethodGet, "/notifications", "", http.StatusOK, nil)
	enter("invalid", `{}`, http.StatusUnauthorized)
	enter(peerToken, `{"login_message":"hijack"}`, http.StatusForbidden)
	enter(token, `{"login_message":"a\nb"}`, http.StatusBadRequest)
	enter(token, `{"login_message":"a\uD800"}`, http.StatusBadRequest)
	if got := a.presence(); got.OnlineCount != 0 {
		t.Fatalf("published without a command: %+v", got)
	}

	// Entry publishes the verbatim message, and only whitelisted fields.
	const message = `<script>alert("1")</script>'; DROP TABLE x;-- が👋 `
	body, err := json.Marshal(map[string]string{"login_message": message})
	if err != nil {
		t.Fatal(err)
	}
	enter(token, string(body), http.StatusOK)
	row := a.presence().find(hero)
	keys := make([]string, 0, len(row))
	for k := range row {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, []string{"aura_effect", "color", "guild_id", "guild_name", "icon_url", "id", "login_message", "name"}) {
		t.Fatalf("public fields: %v", keys)
	}
	if row["login_message"] != message || row["name"] != name {
		t.Fatalf("published %+v", row)
	}

	// A PAT enters like a session; an omitted message is kept and "" clears it.
	var pat struct{ Token string }
	a.call(token, http.MethodPost, "/player/tokens", `{"name":"bot"}`, http.StatusCreated, &pat)
	for _, credential := range []string{token, pat.Token} {
		var owned struct{ ID string }
		a.call(credential, http.MethodGet, "/players/me/character", "", http.StatusOK, &owned)
		if owned.ID != hero {
			t.Fatalf("resolved character %q, want %q", owned.ID, hero)
		}
	}
	enter(pat.Token, `{}`, http.StatusOK)
	if row := a.presence().find(hero); row["login_message"] != message {
		t.Fatalf("omitted message: %+v", row)
	}
	enter(pat.Token, `{"login_message":""}`, http.StatusOK)
	if row := a.presence().find(hero); row["login_message"] != "" {
		t.Fatalf("cleared message: %+v", row)
	}

	// An ordinary command's save is sampled, for its actor only, even when rejected.
	a.forgetPresence(hero)
	a.holdActionWait(peer)
	a.rejectedByWait(peerToken, peer, "scene_enter", map[string]any{"destination": "bank"})
	if got := a.presence(); got.OnlineCount != 1 || got.find(peer) == nil {
		t.Fatalf("sampled command: %+v", got)
	}

	// Dead and sleeping characters still enter and reload without being recovered.
	if _, err := a.db.ExecContext(t.Context(), `UPDATE characters SET hp = 0, pending_wake = TRUE WHERE id = ?`, hero); err != nil {
		t.Fatal(err)
	}
	a.command(token, hero, "presence_refresh", map[string]any{}, http.StatusOK)
	if a.presence().find(hero) == nil {
		t.Fatal("reload was not sampled")
	}
	a.forgetPresence(hero)
	enter(token, `{}`, http.StatusOK)
	a.assertRowCount(`SELECT COUNT(*) FROM characters WHERE id = ? AND hp = 0 AND pending_wake`, hero, 1)

	// Logout keeps the recorded activity; a ban removes it at once.
	a.call(token, http.MethodDelete, "/sessions", "", http.StatusNoContent, nil)
	if a.presence().find(hero) == nil {
		t.Fatal("logout removed the snapshot")
	}
	a.callWithHeaders("", http.MethodPost, "/admin/players/"+playerID+"/ban", `{"reason":"test"}`, map[string]string{"X-Admin-Key": a.adminKey}, http.StatusOK, nil)
	if got := a.presence(); got.find(hero) != nil || got.find(peer) == nil {
		t.Fatalf("after ban: %+v", got)
	}
}

// Sleep counts the list before its own save is sampled (lib/home.cgi:182-188 runs
// before party.cgi:29), so the actor never raises its own multiplier.
func TestHomeSleepCountsBeforeItsOwnSample(t *testing.T) {
	t.Parallel()
	a := newIsolatedScenarioApp(t)
	repo, err := database.NewPresenceRepository(a.db)
	if err != nil {
		t.Fatal(err)
	}
	others, err := character.NewPresenceService(repo, database.NewTransactionProvider(a.db), nil)
	if err != nil {
		t.Fatal(err)
	}
	fill := func(online int) {
		t.Helper()
		for range online - a.presence().OnlineCount {
			c, err := database.CreateTestCharacter(t.Context(), a.db, "")
			if err != nil {
				t.Fatal(err)
			}
			if err := others.Enter(t.Context(), c.PlayerID, c.ID, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, tc := range []struct{ others, seconds int }{{19, 300}, {29, 600}} {
		token, actor := a.register()
		home := a.visit(token, actor, "home")
		a.forgetPresence(actor)
		fill(tc.others)
		var result struct {
			DurationSeconds int `json:"duration_seconds"`
		}
		slept := a.offered(token, actor, home, "home_sleep", nil, http.StatusOK)
		if err := json.Unmarshal(slept.Result, &result); err != nil {
			t.Fatal(err)
		}
		got := a.presence()
		if result.DurationSeconds != tc.seconds || got.OnlineCount != tc.others+1 || got.find(actor) == nil {
			t.Fatalf("%d others: duration %d, want %d; online afterwards %d", tc.others, result.DurationSeconds, tc.seconds, got.OnlineCount)
		}
	}
}
