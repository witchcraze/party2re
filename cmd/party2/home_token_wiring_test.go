package main

import (
	"encoding/json"
	"net/http"
	"testing"

	coreplayer "github.com/witchcraze/party2re/internal/core/player"
)

// issueToken issues the player's token at home and returns its secret.
func (a *scenarioApp) issueToken(session, hero string) string {
	a.t.Helper()
	var issued struct{ Secret string }
	if err := json.Unmarshal(a.offered(session, hero, a.visit(session, hero, "home"), "home_token_issue", nil, http.StatusOK).Result, &issued); err != nil || issued.Secret == "" {
		a.t.Fatalf("issued %+v: %v", issued, err)
	}
	return issued.Secret
}

// The login session controls the player's one token, wherever the agent takes the character.
func TestHomeTokenProductionWiring(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	session, hero := a.register()
	metadata := func(credential string, status int) (held bool) {
		t.Helper()
		var got struct{ Token *struct{} }
		a.call(credential, http.MethodGet, "/player/token", "", status, &got)
		return got.Token != nil
	}
	if metadata(session, http.StatusOK) {
		t.Fatal("a new player holds a token")
	}

	replaced := a.issueToken(session, hero)
	token := a.issueToken(session, hero)
	metadata(replaced, http.StatusUnauthorized)
	if !metadata(token, http.StatusOK) {
		t.Fatal("the issued token is not listed")
	}
	if out := a.command(token, hero, "home_token_issue", map[string]any{}, http.StatusForbidden); out.Error.Code != "SESSION_REQUIRED" {
		t.Fatalf("an agent issued a token: %+v", out.Error)
	}
	a.call(token, http.MethodDelete, "/player/token", "", http.StatusForbidden, nil)

	// The agent puts the character to sleep and holds its wait; the player can still cut it off.
	a.offered(token, hero, a.context(token, hero), "home_sleep", nil, http.StatusOK)
	a.holdActionWait(hero)
	for range 2 {
		a.call(session, http.MethodDelete, "/player/token", "", http.StatusNoContent, nil)
	}
	metadata(token, http.StatusUnauthorized)
	if metadata(session, http.StatusOK) || len(token) <= len(coreplayer.APITokenPrefix) {
		t.Fatal("the revoked token is still held")
	}
}
