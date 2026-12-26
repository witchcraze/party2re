package http

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/playercontext"
)

func TestHomeTokenIssue(t *testing.T) {
	const issue = `{"action":"home_token_issue","params":{"expires_at":"2099-01-01T00:00:00Z"}}`
	t.Run("at home the secret reaches only the caller", func(t *testing.T) {
		f, _, log, run := homeEchoRouter(t)
		status, raw := run(issue)
		var got HomeTokenIssueResult
		if err := json.Unmarshal(raw["result"], &got); status != 200 || err != nil {
			t.Fatalf("%d %s %v", status, raw["error"], err)
		}
		if got.Secret != "p2_sk_new-secret" || got.ExpiresAt == nil || got.ExpiresAt.Year() != 2099 || len(f.issued) != 1 || f.issued[0] != "owner" {
			t.Fatalf("result %+v, issued to %v", got, f.issued)
		}
		if len(log.rows) != 0 || strings.Contains(string(raw["context"]), got.Secret) {
			t.Fatalf("secret or command published: %+v %s", log.rows, raw["context"])
		}
	})
	for _, tc := range []struct {
		name, token, code, message string
		scene                      playercontext.Selection
		err                        error
		status, issued             int
	}{
		{"an API token", gatewayAPIToken, "SESSION_REQUIRED", sessionRequiredMessage, playercontext.Selection{Destination: "home"}, nil, 403, 0},
		{"another player's home", "session", "ACTION_UNAVAILABLE", "", playercontext.Selection{Destination: "home", Subject: playercontext.Subject{Kind: "home", ID: "other"}}, nil, 409, 0},
		{"town", "session", "ACTION_UNAVAILABLE", "", playercontext.Selection{Destination: "town"}, nil, 409, 0},
		{"a past expiration", "session", "TOKEN_EXPIRATION_INVALID", "Choose an expiration in the future.", playercontext.Selection{Destination: "home"}, coreplayer.ErrInvalidAPITokenExpiration, 400, 1},
		{"a storage failure", "session", "EXECUTION_FAILED", "", playercontext.Selection{Destination: "home"}, errors.New("storage"), 500, 1},
	} {
		t.Run(tc.name+" is refused", func(t *testing.T) {
			f, store, router := homeSceneRouter(t)
			store.selection, f.issueErr = tc.scene, tc.err
			status, raw := gatewayRequest(t, router, "hero", tc.token, "application/json", issue, nil)
			assertGatewayError(t, raw, tc.code)
			if tc.message != "" {
				var detail ErrorDetail
				if err := json.Unmarshal(raw["error"], &detail); err != nil || detail.Message != tc.message {
					t.Fatalf("error = %s, want message %q (%v)", raw["error"], tc.message, err)
				}
			}
			if status != tc.status || len(f.issued) != tc.issued {
				t.Fatalf("%d, issued to %v", status, f.issued)
			}
		})
	}
}

func TestHomeTokenIssueIsOfferedOnlyToASession(t *testing.T) {
	_, store, router := homeSceneRouter(t)
	store.selection = playercontext.Selection{Destination: "home"}
	offered := func(raw []byte) bool {
		t.Helper()
		var observation PlayerContextResponse
		if err := json.Unmarshal(raw, &observation); err != nil || len(observation.AvailableActions) == 0 {
			t.Fatalf("%s: %v", raw, err)
		}
		return slices.ContainsFunc(observation.AvailableActions, func(a ContextAction) bool { return a.Action == "home_token_issue" })
	}
	for token, want := range map[string]bool{"session": true, gatewayAPIToken: false} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/characters/hero/context", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if got := offered(rec.Body.Bytes()); got != want {
			t.Errorf("%s observes the command: %t, want %t", token, got, want)
		}
		_, raw := gatewayRequest(t, router, "hero", token, "application/json", `{"action":"home_token_issue","params":{}}`, nil)
		if got := offered(raw["context"]); got != want {
			t.Errorf("%s is offered the command after another: %t, want %t", token, got, want)
		}
	}
}
