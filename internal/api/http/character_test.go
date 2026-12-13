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
)

type ownedCharacterRepository struct {
	character.Repository
	rows []corecharacter.Character
	err  error
}

func (r ownedCharacterRepository) FindByPlayerID(_ context.Context, playerID string) ([]corecharacter.Character, error) {
	if playerID != "owner" {
		return nil, fmt.Errorf("unexpected player %q", playerID)
	}
	return r.rows, r.err
}

func TestGetMyCharacter(t *testing.T) {
	players := &stubPlayerService{authenticateFn: func(_ context.Context, token string) (coreplayer.Player, error) {
		if token != "session" {
			return coreplayer.Player{}, coreplayer.ErrAuthentication
		}
		return coreplayer.Player{ID: "owner"}, nil
	}}
	hero := corecharacter.Character{ID: "private-hero", PlayerID: "owner"}
	for _, tc := range []struct {
		name, token string
		rows        []corecharacter.Character
		err         error
		status      int
	}{
		{"missing credential", "", nil, nil, 401},
		{"invalid credential", "invalid", nil, nil, 401},
		{"none", "session", nil, nil, 404},
		{"one", "session", []corecharacter.Character{hero}, nil, 200},
		{"multiple", "session", []corecharacter.Character{hero, {ID: "sibling", PlayerID: "owner"}}, nil, 409},
		{"foreign", "session", []corecharacter.Character{{ID: "private-peer", PlayerID: "peer"}}, nil, 403},
		{"failure", "session", nil, errors.New("private-storage"), 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chars, err := character.NewService(ownedCharacterRepository{rows: tc.rows, err: tc.err})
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
				var got struct{ Error string }
				decodeResponseBody(t, rec.Body.Bytes(), &got)
				if got.Error == "" || strings.Contains(rec.Body.String(), "private-") {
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

	handler, err := apihttp.NewHandler(playerSvc, charSvc, &stubAdventureService{}, &stubShopService{})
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

func TestCreateCharacterEndpoint(t *testing.T) {
	playerSvc := &stubPlayerService{
		authenticateFn: func(ctx context.Context, sessionID string) (coreplayer.Player, error) {
			if sessionID == "valid-session" {
				return coreplayer.Player{ID: "player-1", Username: "player1"}, nil
			}
			return coreplayer.Player{}, coreplayer.ErrAuthentication
		},
	}
	charSvc := &stubCharacterService{}

	handler, err := apihttp.NewHandler(playerSvc, charSvc, &stubAdventureService{}, &stubShopService{})
	if err != nil {
		t.Fatalf("NewHandler failed: %v", err)
	}
	server := httptest.NewServer(handler.Router())
	defer server.Close()

	client := &http.Client{}

	// 1. Unauthenticated -> 401
	body, _ := json.Marshal(map[string]string{
		"name":   "Hero",
		"job_id": "job-01",
		"gender": "m",
	})
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/characters", bytes.NewReader(body))
	resp, err := client.Do(req)
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 Unauthorized, got %d", resp.StatusCode)
	}

	// 2. Authenticated valid creation -> 201
	req, _ = http.NewRequest(http.MethodPost, server.URL+"/characters", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer valid-session")
	req.Header.Set("Content-Type", "application/json")
	resp, err = client.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d", resp.StatusCode)
	}
	var created struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		resp.Body.Close()
		t.Fatalf("failed to decode 201 response: %v", err)
	}
	resp.Body.Close()
	if created.ID != "char-1" || created.Name != "Hero" {
		t.Fatalf("unexpected created character payload: %+v", created)
	}

	// 3. Error from character service (e.g. invalid job/gender) -> 422
	charSvc.createFn = func(ctx context.Context, playerID, name string) (corecharacter.Character, error) {
		return corecharacter.Character{}, errors.New("invalid job")
	}
	req, _ = http.NewRequest(http.MethodPost, server.URL+"/characters", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer valid-session")
	req.Header.Set("Content-Type", "application/json")
	resp, err = client.Do(req)
	if err != nil || resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 Unprocessable Entity, got %d", resp.StatusCode)
	}
}

func TestCharacterHandlersWriteError(t *testing.T) {
	assertError := func(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantMsg string) {
		t.Helper()
		if rec.Code != wantStatus {
			t.Fatalf("status = %d, want %d (%s)", rec.Code, wantStatus, rec.Body.String())
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode error body: %v", err)
		}
		if body["error"] != wantMsg {
			t.Fatalf("error = %q, want %q", body["error"], wantMsg)
		}
	}

	playerSvc := &stubPlayerService{
		authenticateFn: func(context.Context, string) (coreplayer.Player, error) {
			return coreplayer.Player{ID: "player-1", Username: "player1"}, nil
		},
	}
	charSvc := &stubCharacterService{}
	h, err := apihttp.NewHandler(playerSvc, charSvc, &stubAdventureService{}, &stubShopService{})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("profile lookup errors", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			err        error
			wantStatus int
			wantMsg    string
		}{
			{"not found", fmt.Errorf("wrap: %w", corecharacter.ErrNotFound), http.StatusNotFound, "character not found"},
			{"internal", errors.New("secret db failure"), http.StatusInternalServerError, "internal server error"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				charSvc.getProfileFn = func(context.Context, string) (character.ProfileView, error) {
					return character.ProfileView{}, tc.err
				}
				rec := httptest.NewRecorder()
				h.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/characters/char-1/profile", nil))
				assertError(t, rec, tc.wantStatus, tc.wantMsg)
			})
		}
	})
}
