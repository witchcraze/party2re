package http_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	coreplayer "github.com/witchcraze/party2re/internal/core/player"
)

func TestTokenEndpoints(t *testing.T) {
	const session, pat = "valid-session", "p2_sk_validtoken"
	held := func(context.Context, string) (coreplayer.APIToken, error) {
		return coreplayer.APIToken{PlayerID: "player-1", TokenHash: "hash123", CreatedAt: time.Unix(1, 0).UTC()}, nil
	}
	fail := func(context.Context, string) (coreplayer.APIToken, error) {
		return coreplayer.APIToken{}, errors.New("storage")
	}
	for _, tc := range []struct {
		name, method, credential string
		get                      func(context.Context, string) (coreplayer.APIToken, error)
		revokeErr                error
		status                   int
		body                     string // a fragment of the response
		revoked                  bool
	}{
		{"session reads metadata", http.MethodGet, session, held, nil, 200, `{"token":{"created_at":"1970-01-01T00:00:01Z"}}`, false},
		{"API token reads metadata", http.MethodGet, pat, held, nil, 200, `"created_at"`, false},
		{"no token reads null", http.MethodGet, session, nil, nil, 200, `{"token":null}`, false},
		{"failed read", http.MethodGet, session, fail, nil, 500, "", false},
		{"unauthenticated read", http.MethodGet, "", held, nil, 401, "", false},
		{"session revokes", http.MethodDelete, session, nil, nil, 204, "", true},
		{"API token cannot revoke", http.MethodDelete, pat, nil, nil, 403, `"code":"SESSION_REQUIRED"`, false},
		{"invalid API token", http.MethodDelete, "p2_sk_expired", nil, nil, 401, "", false},
		{"failed revocation", http.MethodDelete, session, nil, errors.New("storage"), 500, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			revoked := false
			players := &stubPlayerService{
				authenticateFn: func(_ context.Context, credential string) (coreplayer.Player, error) {
					if credential == session || credential == pat {
						return coreplayer.Player{ID: "player-1"}, nil
					}
					return coreplayer.Player{}, coreplayer.ErrAuthentication
				},
				getAPITokenFn: tc.get,
				revokeAPITokenFn: func(_ context.Context, playerID string) error {
					revoked = playerID == "player-1"
					return tc.revokeErr
				},
			}
			req := httptest.NewRequest(tc.method, "/player/token", nil)
			if tc.credential != "" {
				req.Header.Set("Authorization", "Bearer "+tc.credential)
			}
			rec := httptest.NewRecorder()
			newTestHandler(t, players, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{}).Router().ServeHTTP(rec, req)
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.body) || strings.Contains(rec.Body.String(), "hash123") || revoked != tc.revoked {
				t.Fatalf("got %d %s, revoked %t", rec.Code, rec.Body.String(), revoked)
			}
		})
	}
}
