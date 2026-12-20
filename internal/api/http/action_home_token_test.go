package http

import (
	"encoding/json"
	"errors"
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
		name, token, code string
		scene             playercontext.Selection
		err               error
		status, issued    int
	}{
		{"an API token", gatewayAPIToken, "SESSION_REQUIRED", playercontext.Selection{Destination: "home"}, nil, 403, 0},
		{"another player's home", "session", "ACTION_UNAVAILABLE", playercontext.Selection{Destination: "home", Subject: playercontext.Subject{Kind: "home", ID: "other"}}, nil, 409, 0},
		{"town", "session", "ACTION_UNAVAILABLE", playercontext.Selection{Destination: "town"}, nil, 409, 0},
		{"a past expiration", "session", "TOKEN_EXPIRATION_INVALID", playercontext.Selection{Destination: "home"}, coreplayer.ErrInvalidAPITokenExpiration, 400, 1},
		{"a storage failure", "session", "EXECUTION_FAILED", playercontext.Selection{Destination: "home"}, errors.New("storage"), 500, 1},
	} {
		t.Run(tc.name+" is refused", func(t *testing.T) {
			f, store, router := homeSceneRouter(t)
			store.selection, f.issueErr = tc.scene, tc.err
			status, raw := gatewayRequest(t, router, "hero", tc.token, "application/json", issue, nil)
			assertGatewayError(t, raw, tc.code)
			if status != tc.status || len(f.issued) != tc.issued {
				t.Fatalf("%d, issued to %v", status, f.issued)
			}
		})
	}
}
