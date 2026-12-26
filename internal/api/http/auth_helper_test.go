package http_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apihttp "github.com/witchcraze/party2re/internal/api/http"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/logging"
)

func TestAuthHelpers(t *testing.T) {
	player := coreplayer.Player{ID: "player-1", Username: "hero"}
	char := corecharacter.Character{ID: "char-1", PlayerID: "player-1", Name: "Hero"}
	otherChar := corecharacter.Character{ID: "char-2", PlayerID: "player-2", Name: "Villain"}

	players := &stubPlayerService{
		authenticateFn: func(ctx context.Context, sessionID string) (coreplayer.Player, error) {
			if sessionID == "valid-session" {
				return player, nil
			}
			return coreplayer.Player{}, coreplayer.ErrAuthentication
		},
	}

	chars := &stubCharacterService{
		getFn: func(ctx context.Context, id string) (corecharacter.Character, error) {
			switch id {
			case "char-1":
				return char, nil
			case "char-2":
				return otherChar, nil
			case "error-char":
				return corecharacter.Character{}, errors.New("database connection failure")
			default:
				return corecharacter.Character{}, corecharacter.ErrNotFound
			}
		},
	}

	handler, err := apihttp.NewTestHandler(
		players,
		chars,
		&stubAdventureService{},
		&stubShopService{},
	)
	if err != nil {
		t.Fatalf("failed to create handler: %v", err)
	}
	router := handler.Router()

	t.Run("GET /characters/{id} - missing session returns 401", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/characters/char-1", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Errorf("expected 401, got %d", rec.Code)
		}
	})

	t.Run("GET /characters/{id} - whitespace-only Bearer token returns 401 missing session", func(t *testing.T) {
		called := false
		p := &stubPlayerService{
			authenticateFn: func(ctx context.Context, sessionID string) (coreplayer.Player, error) {
				called = true
				return coreplayer.Player{}, errors.New("unexpected authenticate call")
			},
		}
		h, err := apihttp.NewTestHandler(p, chars, &stubAdventureService{}, &stubShopService{})
		if err != nil {
			t.Fatalf("failed to create handler: %v", err)
		}
		req := httptest.NewRequest(http.MethodGet, "/characters/char-1", nil)
		req.Header.Set("Authorization", "Bearer   ")
		rec := httptest.NewRecorder()
		h.Router().ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized || called {
			t.Errorf("expected 401 without Authenticate call, got %d called=%v body=%s", rec.Code, called, rec.Body.String())
		}
	})

	t.Run("GET /characters/{id} - non-existent character returns 404", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/characters/unknown-char", nil)
		req.Header.Set("Authorization", "Bearer valid-session")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Errorf("expected 404, got %d", rec.Code)
		}
	})

	t.Run("GET /characters/{id} - database error returns 500", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/characters/error-char", nil)
		req.Header.Set("Authorization", "Bearer valid-session")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusInternalServerError {
			t.Errorf("expected 500, got %d", rec.Code)
		}
	})

	t.Run("GET /characters/{id} - character belonging to another player returns 403", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/characters/char-2", nil)
		req.Header.Set("Authorization", "Bearer valid-session")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Errorf("expected 403, got %d", rec.Code)
		}
	})

	t.Run("GET /characters/{id} - owned character returns 200", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/characters/char-1", nil)
		req.Header.Set("Authorization", "Bearer valid-session")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Errorf("expected 200, got %d", rec.Code)
		}
	})

	t.Run("GET /characters/{id} - padded Bearer token is trimmed", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/characters/char-1", nil)
		req.Header.Set("Authorization", "Bearer  valid-session ")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Errorf("expected 200, got %d", rec.Code)
		}
	})

}

func TestBearerAuthenticationFailure(t *testing.T) {
	const credential = "test-secret-bearer-credential"
	const redactedCause = "authentication lookup failed (backend message redacted)"
	for _, tc := range []struct {
		name       string
		credential string
		err        error
		status     int
		body       string
		cause      string
	}{
		{"invalid", credential, errors.Join(coreplayer.ErrAuthentication, errors.New("internal lookup context")), http.StatusUnauthorized, `{"error":{"code":"INVALID_SESSION","message":"Invalid session."}}`, ""},
		{"banned", credential, coreplayer.ErrPlayerBanned, http.StatusForbidden, `{"error":{"code":"PLAYER_BANNED","message":"Player account is banned."}}`, ""},
		{"lookup failed", credential, &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection refused")}, http.StatusInternalServerError, `{"error":{"code":"INTERNAL_SERVER_ERROR","message":"Internal server error."}}`, "read tcp: connection refused"},
		{"credential in cause", credential, &net.OpError{Op: "read", Net: "tcp", Err: errors.New("lookup failed for " + credential)}, http.StatusInternalServerError, `{"error":{"code":"INTERNAL_SERVER_ERROR","message":"Internal server error."}}`, redactedCause},
		{"short credential", "e", &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection refused")}, http.StatusInternalServerError, `{"error":{"code":"INTERNAL_SERVER_ERROR","message":"Internal server error."}}`, redactedCause},
	} {
		for _, level := range []slog.Level{slog.LevelInfo, slog.LevelDebug} {
			t.Run(tc.name+"/"+level.String(), func(t *testing.T) {
				var logs bytes.Buffer
				players := &stubPlayerService{authenticateFn: func(context.Context, string) (coreplayer.Player, error) {
					return coreplayer.Player{}, tc.err
				}}
				chars := &stubCharacterService{getFn: func(context.Context, string) (corecharacter.Character, error) {
					t.Fatal("protected character lookup ran after authentication failed")
					return corecharacter.Character{}, nil
				}}
				h := newTestHandler(t, players, chars, &stubAdventureService{}, &stubShopService{}, apihttp.WithLogger(logging.NewJSON(&logs, level)))
				req := httptest.NewRequest(http.MethodGet, "/characters/char-1", nil)
				req.Header.Set("Authorization", "Bearer "+tc.credential)
				rec := httptest.NewRecorder()
				h.Router().ServeHTTP(rec, req)
				if rec.Code != tc.status || strings.TrimSpace(rec.Body.String()) != tc.body {
					t.Fatalf("response = %d %s, want %d %s", rec.Code, rec.Body.String(), tc.status, tc.body)
				}
				if tc.cause == "" {
					if logs.Len() != 0 {
						t.Fatalf("unexpected 5xx log: %s", logs.String())
					}
					return
				}
				var record struct {
					Status int    `json:"status"`
					Type   string `json:"error"`
					Cause  string `json:"cause"`
				}
				decodeResponseBody(t, logs.Bytes(), &record)
				if strings.Count(logs.String(), "\n") != 1 || record.Status != 500 || record.Type != fmt.Sprintf("%T", tc.err) || record.Cause != tc.cause || strings.Contains(logs.String(), credential) {
					t.Fatalf("expected one credential-free 500 log with the source error type and cause %q, got %s", tc.cause, logs.String())
				}
			})
		}
	}
}

func TestLoginLookupFailureResponse(t *testing.T) {
	const password = "test-secret-login-password"
	var logs bytes.Buffer
	players := &stubPlayerService{loginFn: func(context.Context, string, string) (coreplayer.Session, error) {
		return coreplayer.Session{}, errors.New("player lookup failed")
	}}
	h := newTestHandler(t, players, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{}, apihttp.WithLogger(logging.NewJSON(&logs, slog.LevelDebug)))
	req := jsonRequest(t, http.MethodPost, "/sessions", `{"username":"alice","password":"`+password+`"}`)
	rec := httptest.NewRecorder()
	h.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError || strings.TrimSpace(rec.Body.String()) != `{"error":{"code":"INTERNAL_SERVER_ERROR","message":"Internal server error."}}` {
		t.Fatalf("lookup failure response = %d %s", rec.Code, rec.Body.String())
	}
	got := logs.String()
	if strings.Count(got, "\n") != 1 || !strings.Contains(got, `"status":500`) || !strings.Contains(got, "player lookup failed") || strings.Contains(got, password) {
		t.Fatalf("expected one credential-free 500 log, got %s", got)
	}
}

func TestLogoutFailureResponse(t *testing.T) {
	const credential = "test-secret-logout-session"
	const redactedCause = "session revocation failed (backend message redacted)"
	for _, tc := range []struct {
		name       string
		credential string
		err        error
		wantStatus int
		wantBody   string
		cause      string
	}{
		{
			name:       "storage failure",
			credential: credential,
			err:        &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection refused")},
			wantStatus: http.StatusInternalServerError,
			wantBody:   `{"error":{"code":"INTERNAL_SERVER_ERROR","message":"Internal server error."}}`,
			cause:      "read tcp: connection refused",
		},
		{
			name:       "credential in cause",
			credential: credential,
			err:        &net.OpError{Op: "read", Net: "tcp", Err: errors.New("revoke failed for " + credential)},
			wantStatus: http.StatusInternalServerError,
			wantBody:   `{"error":{"code":"INTERNAL_SERVER_ERROR","message":"Internal server error."}}`,
			cause:      redactedCause,
		},
		{
			name:       "short credential",
			credential: "e",
			err:        &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection refused")},
			wantStatus: http.StatusInternalServerError,
			wantBody:   `{"error":{"code":"INTERNAL_SERVER_ERROR","message":"Internal server error."}}`,
			cause:      redactedCause,
		},
		{
			name:       "missing session",
			credential: credential,
			err:        coreplayer.ErrInvalidSession,
			wantStatus: http.StatusUnauthorized,
			wantBody:   `{"error":{"code":"INVALID_SESSION","message":"Session is invalid."}}`,
		},
	} {
		for _, level := range []slog.Level{slog.LevelInfo, slog.LevelDebug} {
			t.Run(tc.name+"/"+level.String(), func(t *testing.T) {
				var logs bytes.Buffer
				players := &stubPlayerService{logoutFn: func(context.Context, string) error {
					return tc.err
				}}
				h := newTestHandler(t, players, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{}, apihttp.WithLogger(logging.NewJSON(&logs, level)))
				req := httptest.NewRequest(http.MethodDelete, "/sessions", nil)
				req.Header.Set("Authorization", "Bearer "+tc.credential)
				rec := httptest.NewRecorder()
				h.Router().ServeHTTP(rec, req)
				if rec.Code != tc.wantStatus || strings.TrimSpace(rec.Body.String()) != tc.wantBody {
					t.Fatalf("logout failure response = %d %s, want %d %s", rec.Code, rec.Body.String(), tc.wantStatus, tc.wantBody)
				}
				if tc.wantStatus == http.StatusUnauthorized {
					if logs.Len() != 0 {
						t.Fatalf("expected no 5xx error log for invalid session, got %s", logs.String())
					}
					return
				}
				var record struct {
					Status int    `json:"status"`
					Type   string `json:"error"`
					Cause  string `json:"cause"`
				}
				decodeResponseBody(t, logs.Bytes(), &record)
				if strings.Count(logs.String(), "\n") != 1 || record.Status != 500 || record.Type != fmt.Sprintf("%T", tc.err) || record.Cause != tc.cause || strings.Contains(logs.String(), credential) {
					t.Fatalf("expected one credential-free 500 log with source error type and cause %q, got %s", tc.cause, logs.String())
				}
			})
		}
	}
}

func TestAdminAuth(t *testing.T) {
	players := &stubPlayerService{}
	chars := &stubCharacterService{}
	advs := &stubAdventureService{}
	shops := &stubShopService{}
	notifs := &mockNotificationService{}

	t.Run("admin disabled when no key configured", func(t *testing.T) {
		h, err := apihttp.NewTestHandler(players, chars, advs, shops, apihttp.WithNotification(notifs))
		if err != nil {
			t.Fatalf("failed to create handler: %v", err)
		}
		router := h.Router()

		req := httptest.NewRequest(http.MethodPost, "/news", bytes.NewReader([]byte(`{"title":"T","content":"C","category":"system"}`)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Admin-Key", "secret-key")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Errorf("expected 403 Forbidden when admin key unconfigured, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("admin key authorization", func(t *testing.T) {
		const adminKey = "super-secret-admin-key"
		h, err := apihttp.NewTestHandler(players, chars, advs, shops, apihttp.WithNotification(notifs), apihttp.WithAdminAPIKey(adminKey))
		if err != nil {
			t.Fatalf("failed to create handler: %v", err)
		}
		router := h.Router()

		// Missing credentials -> 401
		req := httptest.NewRequest(http.MethodPost, "/news", bytes.NewReader([]byte(`{"title":"T","content":"C","category":"system"}`)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 Unauthorized for missing admin credentials, got %d: %s", rec.Code, rec.Body.String())
		}

		// Whitespace-only Bearer -> 401
		req = httptest.NewRequest(http.MethodPost, "/news", bytes.NewReader([]byte(`{"title":"T","content":"C","category":"system"}`)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer   ")
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 Unauthorized for whitespace-only Bearer token, got %d: %s", rec.Code, rec.Body.String())
		}

		// Whitespace-only X-Admin-Key does not fall back to Bearer -> 401
		req = httptest.NewRequest(http.MethodPost, "/news", bytes.NewReader([]byte(`{"title":"T","content":"C","category":"system"}`)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Admin-Key", "   ")
		req.Header.Set("Authorization", "Bearer "+adminKey)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 Unauthorized when X-Admin-Key is whitespace-only, got %d: %s", rec.Code, rec.Body.String())
		}

		// Invalid X-Admin-Key -> 403
		req = httptest.NewRequest(http.MethodPost, "/news", bytes.NewReader([]byte(`{"title":"T","content":"C","category":"system"}`)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Admin-Key", "wrong-key")
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("expected 403 Forbidden for wrong X-Admin-Key, got %d: %s", rec.Code, rec.Body.String())
		}

		// Invalid Bearer token -> 403
		req = httptest.NewRequest(http.MethodPost, "/news", bytes.NewReader([]byte(`{"title":"T","content":"C","category":"system"}`)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer wrong-key")
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("expected 403 Forbidden for wrong Bearer token, got %d: %s", rec.Code, rec.Body.String())
		}

		// Valid X-Admin-Key -> 201
		req = httptest.NewRequest(http.MethodPost, "/news", bytes.NewReader([]byte(`{"title":"T","content":"C","category":"system"}`)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Admin-Key", adminKey)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Errorf("expected 201 Created for valid X-Admin-Key, got %d: %s", rec.Code, rec.Body.String())
		}

		// Valid Bearer token -> 201
		req = httptest.NewRequest(http.MethodPost, "/news", bytes.NewReader([]byte(`{"title":"T","content":"C","category":"system"}`)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+adminKey)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Errorf("expected 201 Created for valid Bearer token, got %d: %s", rec.Code, rec.Body.String())
		}
	})
}
