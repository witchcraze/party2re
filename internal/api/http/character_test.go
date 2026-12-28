package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apihttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type ownedCharacterRepository struct {
	character.Repository
	char *corecharacter.Character
	err  error
}

func (r ownedCharacterRepository) FindByPlayerID(_ context.Context, playerID string) (corecharacter.Character, error) {
	if playerID != "owner" {
		return corecharacter.Character{}, fmt.Errorf("unexpected player %q", playerID)
	}
	if r.err != nil {
		return corecharacter.Character{}, r.err
	}
	if r.char == nil {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return *r.char, nil
}

func TestGetMyCharacter(t *testing.T) {
	players := &stubPlayerService{authenticateFn: func(_ context.Context, token string) (coreplayer.Player, error) {
		if token != "session" {
			return coreplayer.Player{}, coreplayer.ErrAuthentication
		}
		return coreplayer.Player{ID: "owner"}, nil
	}}
	hero := corecharacter.Character{ID: "private-hero", PlayerID: "owner"}
	peer := corecharacter.Character{ID: "private-peer", PlayerID: "peer"}
	for _, tc := range []struct {
		name, token string
		char        *corecharacter.Character
		err         error
		status      int
	}{
		{"missing credential", "", nil, nil, 401},
		{"invalid credential", "invalid", nil, nil, 401},
		{"none", "session", nil, nil, 404},
		{"one", "session", &hero, nil, 200},
		{"foreign", "session", &peer, nil, 403},
		{"failure", "session", nil, errors.New("private-storage"), 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chars, err := character.NewService(ownedCharacterRepository{char: tc.char, err: tc.err}, socialtest.Character(), character.WithTransactionProvider(txtest.Passthrough{}), character.WithTransactionRunner(txtest.UnusedRunner{}))
			if err != nil {
				t.Fatal(err)
			}
			h := newTestHandler(t, players, chars, &stubAdventureService{}, &stubShopService{}).Router()
			req := httptest.NewRequest(http.MethodGet, "/players/me/character?player_id=peer", nil)
			if tc.token != "" {
				req.Header.Set("Authorization", bearerToken(tc.token))
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("got %d, want %d: %s", rec.Code, tc.status, rec.Body)
			}
			if tc.status == http.StatusOK {
				var got struct{ ID string }
				decodeResponseBody(t, rec.Body.Bytes(), &got)
				if got.ID != hero.ID {
					t.Fatalf("got character %q", got.ID)
				}
			} else {
				var got apihttp.StructuredErrorResponse
				decodeResponseBody(t, rec.Body.Bytes(), &got)
				if got.Error.Code == "" || got.Error.Message == "" || strings.Contains(rec.Body.String(), "private-") {
					t.Fatalf("unexpected error: %s", rec.Body)
				}
			}
		})
	}
}

func TestCharacterProfileHTTP(t *testing.T) {
	playerSvc := &stubPlayerService{
		authenticateFn: func(ctx context.Context, sessionID string) (coreplayer.Player, error) {
			if sessionID == "valid-session" {
				return coreplayer.Player{ID: "player-1", Username: "player1"}, nil
			}
			return coreplayer.Player{}, coreplayer.ErrAuthentication
		},
	}
	charSvc := &stubCharacterService{getProfileFn: func(context.Context, string) (character.ProfileView, error) {
		return character.ProfileView{Profile: character.Profile{AvatarURL: "https://i.imgur.com/AvATest.gif", AuraEffect: 3}}, nil
	}}

	handler, err := apihttp.NewTestHandler(playerSvc, charSvc, &stubAdventureService{}, &stubShopService{})
	if err != nil {
		t.Fatalf("NewHandler failed: %v", err)
	}
	server := httptest.NewServer(handler.Router())
	defer server.Close()

	client := &http.Client{}

	// GET /characters/{id}/profile is public.
	req, _ := http.NewRequest(http.MethodGet, server.URL+"/characters/char-1/profile", nil)
	resp, err := client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK for profile view, got %d (err: %v)", resp.StatusCode, err)
	}

	var profileView character.ProfileView
	if err := json.NewDecoder(resp.Body).Decode(&profileView); err != nil {
		t.Fatalf("failed to decode profile view response: %v", err)
	}
	resp.Body.Close()
	if profileView.Profile.AuraEffect != 3 {
		t.Fatalf("expected profile.aura_effect == 3 in GET response, got %d", profileView.Profile.AuraEffect)
	}

	// Profile writes moved to the Home home_profile_update command.
	for _, method := range []string{http.MethodPost, http.MethodPut} {
		req, _ = http.NewRequest(method, server.URL+"/characters/char-1/profile", bytes.NewReader([]byte(`{"bio_data":{}}`)))
		req.Header.Set("Authorization", "Bearer valid-session")
		req.Header.Set("Content-Type", "application/json")
		resp, err = client.Do(req)
		if err != nil || resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("%s profile: expected retired route, got %d (err: %v)", method, resp.StatusCode, err)
		}
		resp.Body.Close()
	}

	// The data-URI avatar upload route is retired (legacy has no upload).
	req, _ = http.NewRequest(http.MethodPost, server.URL+"/characters/char-1/avatar", bytes.NewReader([]byte(`{"image_data":"x"}`)))
	req.Header.Set("Authorization", "Bearer valid-session")
	req.Header.Set("Content-Type", "application/json")
	resp, err = client.Do(req)
	if err != nil || (resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusMethodNotAllowed) {
		t.Fatalf("expected retired avatar route, got %d (err: %v)", resp.StatusCode, err)
	}
	resp.Body.Close()
}

func TestStandaloneCreationRetired(t *testing.T) {
	h := newRESTContractRouter(t)
	req := httptest.NewRequest(http.MethodPost, "/characters", nil)
	req.Header.Set("Authorization", "Bearer contract-session")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("standalone creation returned %d", rec.Code)
	}
}

func TestCharacterHandlersWriteError(t *testing.T) {
	assertError := func(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode string) {
		t.Helper()
		if rec.Code != wantStatus {
			t.Fatalf("status = %d, want %d (%s)", rec.Code, wantStatus, rec.Body.String())
		}
		var body apihttp.StructuredErrorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode error body: %v", err)
		}
		if body.Error.Code != wantCode || body.Error.Message == "" {
			t.Fatalf("error = %+v, want code %q", body.Error, wantCode)
		}
	}

	playerSvc := &stubPlayerService{
		authenticateFn: func(context.Context, string) (coreplayer.Player, error) {
			return coreplayer.Player{ID: "player-1", Username: "player1"}, nil
		},
	}
	charSvc := &stubCharacterService{}
	h, err := apihttp.NewTestHandler(playerSvc, charSvc, &stubAdventureService{}, &stubShopService{})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("profile lookup errors", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			err        error
			wantStatus int
			wantCode   string
		}{
			{"not found", fmt.Errorf("wrap: %w", corecharacter.ErrNotFound), http.StatusNotFound, "CHARACTER_NOT_FOUND"},
			{"internal", errors.New("secret db failure"), http.StatusInternalServerError, "INTERNAL_SERVER_ERROR"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				charSvc.getProfileFn = func(context.Context, string) (character.ProfileView, error) {
					return character.ProfileView{}, tc.err
				}
				rec := httptest.NewRecorder()
				h.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/characters/char-1/profile", nil))
				assertError(t, rec, tc.wantStatus, tc.wantCode)
			})
		}
	})
}
