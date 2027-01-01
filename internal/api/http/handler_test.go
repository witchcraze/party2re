package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"

	"github.com/witchcraze/party2re/internal/adventure"
	apihttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/character"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/shop"
)

// -------------------------------------------------------------------
// Stub implementations
// -------------------------------------------------------------------

type stubPlayerService struct {
	registerFn       func(ctx context.Context, username, password string, _ corecharacter.CreationOptions) (coreplayer.Player, error)
	lastRegisterIP   string
	loginFn          func(ctx context.Context, username, password string) (coreplayer.Session, error)
	logoutFn         func(ctx context.Context, sessionID string) error
	authenticateFn   func(ctx context.Context, sessionID string) (coreplayer.Player, error)
	deleteAccountFn  func(ctx context.Context, playerID, password string) error
	changePasswordFn func(ctx context.Context, playerID, keepSessionID, current, next string) error
	getAPITokenFn    func(ctx context.Context, playerID string) (coreplayer.APIToken, error)
	revokeAPITokenFn func(ctx context.Context, playerID string) error
	listPlayersFn    func(ctx context.Context, sort string) ([]coreplayer.Player, error)
	banPlayerFn      func(ctx context.Context, playerID string) error
}

func (s *stubPlayerService) Register(ctx context.Context, username, password string, options corecharacter.CreationOptions, clientIP ...string) (coreplayer.Player, error) {
	if len(clientIP) > 0 {
		s.lastRegisterIP = clientIP[0]
	}
	return s.registerFn(ctx, username, password, options)
}
func (s *stubPlayerService) Login(ctx context.Context, username, password string, clientIP ...string) (coreplayer.Session, error) {
	if s.loginFn != nil {
		return s.loginFn(ctx, username, password)
	}
	return coreplayer.Session{}, nil
}
func (s *stubPlayerService) Logout(ctx context.Context, sessionID string) error {
	return s.logoutFn(ctx, sessionID)
}
func (s *stubPlayerService) Authenticate(ctx context.Context, sessionID string) (coreplayer.Player, error) {
	return s.authenticateFn(ctx, sessionID)
}
func (s *stubPlayerService) DeleteAccount(ctx context.Context, playerID, password string) error {
	if s.deleteAccountFn != nil {
		return s.deleteAccountFn(ctx, playerID, password)
	}
	return nil
}
func (s *stubPlayerService) ChangePassword(ctx context.Context, playerID, keepSessionID, current, next string) error {
	if s.changePasswordFn != nil {
		return s.changePasswordFn(ctx, playerID, keepSessionID, current, next)
	}
	return nil
}
func (s *stubPlayerService) IssueAPIToken(context.Context, string, *time.Time) (coreplayer.APIToken, string, error) {
	return coreplayer.APIToken{}, "", nil
}
func (s *stubPlayerService) GetAPIToken(ctx context.Context, playerID string) (coreplayer.APIToken, error) {
	if s.getAPITokenFn != nil {
		return s.getAPITokenFn(ctx, playerID)
	}
	return coreplayer.APIToken{}, coreplayer.ErrAPITokenNotFound
}
func (s *stubPlayerService) RevokeAPIToken(ctx context.Context, playerID string) error {
	if s.revokeAPITokenFn != nil {
		return s.revokeAPITokenFn(ctx, playerID)
	}
	return nil
}
func (s *stubPlayerService) ListPlayers(ctx context.Context, sort string) ([]coreplayer.Player, error) {
	if s.listPlayersFn != nil {
		return s.listPlayersFn(ctx, sort)
	}
	return nil, nil
}
func (s *stubPlayerService) BanPlayer(ctx context.Context, playerID string) error {
	if s.banPlayerFn != nil {
		return s.banPlayerFn(ctx, playerID)
	}
	return nil
}

type stubCharacterService struct {
	trajectoryFn       func(ctx context.Context, characterID string) ([]character.Memory, error)
	getFn              func(ctx context.Context, id string) (corecharacter.Character, error)
	getProfileFn       func(ctx context.Context, characterID string) (character.ProfileView, error)
	getPresentationsFn func(ctx context.Context, characterIDs []string) (map[string]character.Presentation, error)
}

func (s *stubCharacterService) GetForPlayer(ctx context.Context, playerID string) (corecharacter.Character, error) {
	return corecharacter.Character{ID: "char-1", PlayerID: playerID}, nil
}
func (s *stubCharacterService) Get(ctx context.Context, id string) (corecharacter.Character, error) {
	if s.getFn != nil {
		return s.getFn(ctx, id)
	}
	return corecharacter.Character{ID: id, PlayerID: "player-1"}, nil
}
func (s *stubCharacterService) ChangeName(ctx context.Context, characterID, newName string) (corecharacter.Character, error) {
	return corecharacter.Character{ID: characterID, Name: newName}, nil
}
func (s *stubCharacterService) ChangeGender(ctx context.Context, characterID string, newGender corecharacter.Gender) (corecharacter.Character, error) {
	return corecharacter.Character{ID: characterID, Gender: newGender}, nil
}
func (s *stubCharacterService) Trajectory(ctx context.Context, characterID string) ([]character.Memory, error) {
	if s.trajectoryFn != nil {
		return s.trajectoryFn(ctx, characterID)
	}
	return nil, nil
}
func (s *stubCharacterService) GetProfile(ctx context.Context, characterID string) (character.ProfileView, error) {
	if s.getProfileFn != nil {
		return s.getProfileFn(ctx, characterID)
	}
	return character.ProfileView{Character: corecharacter.Character{ID: characterID}}, nil
}
func (s *stubCharacterService) GetPresentations(ctx context.Context, characterIDs []string) (map[string]character.Presentation, error) {
	if s.getPresentationsFn != nil {
		return s.getPresentationsFn(ctx, characterIDs)
	}
	out := make(map[string]character.Presentation, len(characterIDs))
	for _, id := range characterIDs {
		out[id] = character.Presentation{CharacterID: id}
	}
	return out, nil
}
func (s *stubCharacterService) UpdateProfile(_ context.Context, characterID string, bio map[string]string) (character.Profile, error) {
	return character.Profile{CharacterID: characterID, BioData: bio}, nil
}

type stubAdventureService struct {
	getChronicleFn func(ctx context.Context, characterID string) (adventure.AdventureChronicle, error)
}

func (s *stubAdventureService) GetChronicle(ctx context.Context, characterID string) (adventure.AdventureChronicle, error) {
	if s.getChronicleFn != nil {
		return s.getChronicleFn(ctx, characterID)
	}
	return adventure.AdventureChronicle{}, nil
}

type stubShopService struct {
	sellFn           func(ctx context.Context, characterID string, shopType shop.ShopType, itemInstanceID string) (shop.SaleResult, error)
	getCatalogFn     func(ctx context.Context, shopType shop.ShopType, characterID string) (shop.ShopCatalog, error)
	batchPurchaseFn  func(ctx context.Context, characterID string, shopType shop.ShopType, items []shop.BatchPurchaseItemRequest) (shop.BatchPurchaseResult, error)
	saleOfferFn      func(ctx context.Context, shopType shop.ShopType, characterID string) (*shop.SaleOffer, error)
	purchaseInShopFn func(ctx context.Context, characterID string, shopType shop.ShopType, itemDefinitionID string) (shop.PurchaseResult, error)
	synthesizeFn     func(ctx context.Context, characterID string, recipeTarget string) (shop.SynthesisResult, error)
}

func (s *stubShopService) PurchaseInShop(ctx context.Context, characterID string, shopType shop.ShopType, itemDefinitionID string) (shop.PurchaseResult, error) {
	if s.purchaseInShopFn != nil {
		return s.purchaseInShopFn(ctx, characterID, shopType, itemDefinitionID)
	}
	return shop.PurchaseResult{}, nil
}
func (s *stubShopService) Sell(ctx context.Context, characterID string, shopType shop.ShopType, itemInstanceID string) (shop.SaleResult, error) {
	if s.sellFn != nil {
		return s.sellFn(ctx, characterID, shopType, itemInstanceID)
	}
	return shop.SaleResult{}, nil
}
func (s *stubShopService) GetCatalog(ctx context.Context, shopType shop.ShopType, characterID string) (shop.ShopCatalog, error) {
	if s.getCatalogFn != nil {
		return s.getCatalogFn(ctx, shopType, characterID)
	}
	return shop.ShopCatalog{ShopType: shopType}, nil
}
func (s *stubShopService) BatchPurchase(ctx context.Context, characterID string, shopType shop.ShopType, items []shop.BatchPurchaseItemRequest) (shop.BatchPurchaseResult, error) {
	if s.batchPurchaseFn != nil {
		return s.batchPurchaseFn(ctx, characterID, shopType, items)
	}
	return shop.BatchPurchaseResult{Character: corecharacter.Character{ID: characterID}}, nil
}
func (s *stubShopService) GetSaleOffer(ctx context.Context, shopType shop.ShopType, characterID string) (*shop.SaleOffer, error) {
	if s.saleOfferFn != nil {
		return s.saleOfferFn(ctx, shopType, characterID)
	}
	return nil, nil
}
func (s *stubShopService) Synthesize(ctx context.Context, characterID string, recipeTarget string) (shop.SynthesisResult, error) {
	if s.synthesizeFn != nil {
		return s.synthesizeFn(ctx, characterID, recipeTarget)
	}
	return shop.SynthesisResult{}, nil
}

// -------------------------------------------------------------------
// Helpers
// -------------------------------------------------------------------

func newTestHandler(t *testing.T, players apihttp.PlayerService, chars apihttp.CharacterService, advs apihttp.AdventureService, shops apihttp.ShopService, opts ...apihttp.Option) *apihttp.Handler {
	t.Helper()
	h, err := apihttp.NewTestHandler(players, chars, advs, shops, opts...)
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	return h
}

func alwaysAuthPlayer(p coreplayer.Player) func(ctx context.Context, sessionID string) (coreplayer.Player, error) {
	return func(ctx context.Context, sessionID string) (coreplayer.Player, error) {
		return p, nil
	}
}

func bearerToken(id string) string { return "Bearer " + id }

// jsonRequest creates an HTTP request with Content-Type: application/json set.
// Use this for all endpoints that consume a JSON body.
func jsonRequest(t *testing.T, method, target, body string) *http.Request {
	t.Helper()
	if body == "" {
		return httptest.NewRequest(method, target, nil)
	}
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return req
}

func decodeResponseBody(t *testing.T, body []byte, dst any) {
	t.Helper()
	if err := json.Unmarshal(body, dst); err != nil {
		t.Fatalf("decode response: %v\nbody: %s", err, body)
	}
}

// -------------------------------------------------------------------
// NewHandler
// -------------------------------------------------------------------

func TestNewHandlerNamesMissingServices(t *testing.T) {
	var noDepot *stubDepotService
	_, err := apihttp.NewHandler(nil, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{}, apihttp.WithBank(&stubBankService{}), apihttp.WithDepot(noDepot))
	if err == nil {
		t.Fatal("handler without its services was built")
	}
	_, list, _ := strings.Cut(err.Error(), ": ")
	missing := strings.Split(list, ", ")
	for name, want := range map[string]bool{"players": true, "depot": true, "guild": true, "characters": false, "bank": false, "publicBaseURL": false} {
		if slices.Contains(missing, name) != want {
			t.Errorf("%s listed as missing = %t: %v", name, !want, err)
		}
	}
}

// -------------------------------------------------------------------
// Health
// -------------------------------------------------------------------

func TestHandleHealth(t *testing.T) {
	h := newTestHandler(t, &stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	h.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("content-type = %q, want application/json", ct)
	}
	var body map[string]string
	decodeResponseBody(t, rec.Body.Bytes(), &body)
	if body["status"] != "ok" {
		t.Errorf("status = %q, want ok", body["status"])
	}
}

// -------------------------------------------------------------------
// Player registration
// -------------------------------------------------------------------

func TestHandleRegisterPlayer_Success(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	player := coreplayer.Player{ID: "p1", Username: "alice", CreatedAt: now}
	ps := &stubPlayerService{
		registerFn: func(_ context.Context, username, password string, opts corecharacter.CreationOptions) (coreplayer.Player, error) {
			if username != "alice" || password != "some-long-secret" || opts.JobID != "job-12" || opts.Gender != "f" || opts.ReferrerCharacterID != "ref" {
				t.Fatalf("registration input lost: %+v", opts)
			}
			return player, nil
		},
	}
	h := newTestHandler(t, ps, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{})

	rec := httptest.NewRecorder()
	req := jsonRequest(t, http.MethodPost, "/players", `{"username":"alice","password":"some-long-secret","job_id":"job-12","gender":" Female ","referrer_character_id":"ref"}`)
	h.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusCreated)
	}
	var resp map[string]any
	decodeResponseBody(t, rec.Body.Bytes(), &resp)
	if resp["id"] != "p1" {
		t.Errorf("id = %v, want p1", resp["id"])
	}
	if resp["username"] != "alice" {
		t.Errorf("username = %v, want alice", resp["username"])
	}
}

func TestHandleRegisterPlayer_PassesExtractedClientIP(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	for _, tc := range []struct {
		name           string
		trustedProxies []netip.Prefix
		remoteAddr     string
		forwardedFor   string
		wantIP         string
	}{
		{
			name:       "direct remote addr",
			remoteAddr: "198.51.100.10:54321",
			wantIP:     "198.51.100.10",
		},
		{
			name:           "trusted proxy uses X-Forwarded-For",
			trustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
			remoteAddr:     "10.0.0.1:443",
			forwardedFor:   "203.0.113.9, 10.0.0.1",
			wantIP:         "203.0.113.9",
		},
		{
			name:         "untrusted proxy ignores spoofed X-Forwarded-For",
			remoteAddr:   "198.51.100.20:12345",
			forwardedFor: "203.0.113.99",
			wantIP:       "198.51.100.20",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ps := &stubPlayerService{
				registerFn: func(context.Context, string, string, corecharacter.CreationOptions) (coreplayer.Player, error) {
					return coreplayer.Player{ID: "p1", Username: "alice", CreatedAt: now}, nil
				},
			}
			var opts []apihttp.Option
			if len(tc.trustedProxies) > 0 {
				opts = append(opts, apihttp.WithTrustedProxies(tc.trustedProxies...))
			}
			h := newTestHandler(t, ps, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{}, opts...)
			req := jsonRequest(t, http.MethodPost, "/players", `{"username":"alice","password":"some-long-secret","job_id":"job-01","gender":"m"}`)
			req.RemoteAddr = tc.remoteAddr
			if tc.forwardedFor != "" {
				req.Header.Set("X-Forwarded-For", tc.forwardedFor)
			}
			rec := httptest.NewRecorder()
			h.Router().ServeHTTP(rec, req)
			if rec.Code != http.StatusCreated {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, http.StatusCreated, rec.Body.String())
			}
			if ps.lastRegisterIP != tc.wantIP {
				t.Fatalf("Register clientIP = %q, want %q", ps.lastRegisterIP, tc.wantIP)
			}
		})
	}
}

func TestHandleRegisterPlayer_CodedRejections(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{coreplayer.ErrRegistrationLimitReached, http.StatusConflict, "REGISTRATION_LIMIT_REACHED"},
		{character.ErrNameAlreadyTaken, http.StatusConflict, "NAME_TAKEN"},
		{corecharacter.ErrInvalidName, http.StatusUnprocessableEntity, "INVALID_NAME"},
		{coreplayer.ErrInvalidPassword, http.StatusUnprocessableEntity, "INVALID_PASSWORD"},
		{coreplayer.ErrPasswordTooLong, http.StatusUnprocessableEntity, "PASSWORD_TOO_LONG"},
		{corecharacter.ErrInvalidGender, http.StatusUnprocessableEntity, "INVALID_GENDER"},
		{corecharacter.ErrInvalidStarterJob, http.StatusUnprocessableEntity, "INVALID_STARTER_JOB"},
	} {
		ps := &stubPlayerService{registerFn: func(context.Context, string, string, corecharacter.CreationOptions) (coreplayer.Player, error) {
			return coreplayer.Player{}, tc.err
		}}
		h := newTestHandler(t, ps, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{})
		rec := httptest.NewRecorder()
		h.Router().ServeHTTP(rec, jsonRequest(t, http.MethodPost, "/players", "{}"))
		var resp apihttp.StructuredErrorResponse
		decodeResponseBody(t, rec.Body.Bytes(), &resp)
		if rec.Code != tc.status || resp.Error.Code != tc.code || resp.Error.Message == "" {
			t.Errorf("%v: status=%d body=%s", tc.err, rec.Code, rec.Body)
		}
	}
}

func TestHandleRegisterPlayer_BadJSON(t *testing.T) {
	h := newTestHandler(t, &stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{})
	rec := httptest.NewRecorder()
	req := jsonRequest(t, http.MethodPost, "/players", "not-json")
	h.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestHandleRegisterPlayer_WrongContentType(t *testing.T) {
	h := newTestHandler(t, &stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/players", strings.NewReader(`{"username":"alice","password":"secret"}`))
	// Intentionally no Content-Type header set.
	h.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("status = %d, want %d (missing Content-Type should be rejected)", rec.Code, http.StatusUnsupportedMediaType)
	}
}

func TestHandleRegisterPlayer_OversizedBody(t *testing.T) {
	h := newTestHandler(t, &stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{})
	rec := httptest.NewRecorder()
	// Generate a body larger than 64 KiB.
	huge := `{"username":"` + strings.Repeat("a", 64*1024+1) + `","password":"x"}`
	req := jsonRequest(t, http.MethodPost, "/players", huge)
	h.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d (oversized body should be rejected)", rec.Code, http.StatusBadRequest)
	}
}

// -------------------------------------------------------------------
// Login
// -------------------------------------------------------------------

func TestHandleLogin_Success(t *testing.T) {
	expires := time.Now().Add(24 * time.Hour).UTC()
	ps := &stubPlayerService{
		loginFn: func(_ context.Context, username, password string) (coreplayer.Session, error) {
			return coreplayer.Session{ID: "sess1", PlayerID: "p1", ExpiresAt: expires}, nil
		},
	}
	h := newTestHandler(t, ps, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{})

	rec := httptest.NewRecorder()
	req := jsonRequest(t, http.MethodPost, "/sessions", `{"username":"alice","password":"secret"}`)
	h.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusCreated)
	}
	var resp map[string]any
	decodeResponseBody(t, rec.Body.Bytes(), &resp)
	if resp["id"] != "sess1" {
		t.Errorf("id = %v, want sess1", resp["id"])
	}
}

func TestHandleLogin_AuthFailed(t *testing.T) {
	ps := &stubPlayerService{
		loginFn: func(_ context.Context, username, password string) (coreplayer.Session, error) {
			return coreplayer.Session{}, fmt.Errorf("private lookup: %w", coreplayer.ErrAuthentication)
		},
	}
	h := newTestHandler(t, ps, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{})
	rec := httptest.NewRecorder()
	req := jsonRequest(t, http.MethodPost, "/sessions", `{"username":"alice","password":"wrong"}`)
	h.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	if strings.TrimSpace(rec.Body.String()) != `{"error":{"code":"AUTHENTICATION_FAILED","message":"Authentication failed."}}` {
		t.Errorf("unexpected login rejection: %s", rec.Body)
	}
}

// -------------------------------------------------------------------
// Logout
// -------------------------------------------------------------------

func TestHandleLogout_Success(t *testing.T) {
	ps := &stubPlayerService{
		logoutFn: func(_ context.Context, sessionID string) error { return nil },
	}
	h := newTestHandler(t, ps, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/sessions", nil)
	req.Header.Set("Authorization", bearerToken("sess1"))
	h.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestHandleLogout_MissingSession(t *testing.T) {
	h := newTestHandler(t, &stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/sessions", nil)
	h.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

// -------------------------------------------------------------------
// Character creation
// -------------------------------------------------------------------

func TestHandleGetCharacter_Success(t *testing.T) {
	player := coreplayer.Player{ID: "p1"}
	char := corecharacter.Character{ID: "c1", PlayerID: "p1", Name: "Hero", Level: 5}
	ps := &stubPlayerService{authenticateFn: alwaysAuthPlayer(player)}
	cs := &stubCharacterService{
		getFn: func(_ context.Context, id string) (corecharacter.Character, error) { return char, nil },
	}
	h := newTestHandler(t, ps, cs, &stubAdventureService{}, &stubShopService{})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/characters/c1", nil)
	req.Header.Set("Authorization", bearerToken("sess1"))
	h.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var resp map[string]any
	decodeResponseBody(t, rec.Body.Bytes(), &resp)
	if resp["id"] != "c1" {
		t.Errorf("id = %v, want c1", resp["id"])
	}
	if resp["player_id"] != "p1" {
		t.Errorf("player_id = %v, want p1", resp["player_id"])
	}
	if resp["level"] != float64(5) {
		t.Errorf("level = %v, want 5", resp["level"])
	}
}

func TestHandleGetCharacter_Forbidden_DifferentPlayer(t *testing.T) {
	player := coreplayer.Player{ID: "p1"}
	char := corecharacter.Character{ID: "c1", PlayerID: "other_player", Name: "Hero", Level: 5}
	ps := &stubPlayerService{authenticateFn: alwaysAuthPlayer(player)}
	cs := &stubCharacterService{
		getFn: func(_ context.Context, id string) (corecharacter.Character, error) { return char, nil },
	}
	h := newTestHandler(t, ps, cs, &stubAdventureService{}, &stubShopService{})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/characters/c1", nil)
	req.Header.Set("Authorization", bearerToken("sess1"))
	h.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
}

func TestHandleGetCharacter_NotFound(t *testing.T) {
	player := coreplayer.Player{ID: "p1"}
	ps := &stubPlayerService{authenticateFn: alwaysAuthPlayer(player)}
	cs := &stubCharacterService{
		getFn: func(_ context.Context, id string) (corecharacter.Character, error) {
			return corecharacter.Character{}, corecharacter.ErrNotFound
		},
	}
	h := newTestHandler(t, ps, cs, &stubAdventureService{}, &stubShopService{})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/characters/missing", nil)
	req.Header.Set("Authorization", bearerToken("sess1"))
	h.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

// -------------------------------------------------------------------
// Adventure
// -------------------------------------------------------------------

// -------------------------------------------------------------------
// Error response format
// -------------------------------------------------------------------

func TestErrorResponseJSON(t *testing.T) {
	// Verify error responses always use the coded ErrorDetail envelope.
	h := newTestHandler(t, &stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{})
	rec := httptest.NewRecorder()
	// Missing Content-Type triggers 415, which must use the coded envelope.
	req := httptest.NewRequest(http.MethodPost, "/players", bytes.NewReader(nil))
	h.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("expected 415 status, got %d", rec.Code)
	}
	var resp apihttp.StructuredErrorResponse
	decodeResponseBody(t, rec.Body.Bytes(), &resp)
	if resp.Error.Code != "UNSUPPORTED_MEDIA_TYPE" || resp.Error.Message == "" {
		t.Errorf("unexpected error response: %+v", resp.Error)
	}
}

// -------------------------------------------------------------------
// Security headers middleware
// -------------------------------------------------------------------

func assertSecurityHeaders(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	expectedHeaders := map[string]string{
		"X-Content-Type-Options":  "nosniff",
		"X-Frame-Options":         "DENY",
		"Referrer-Policy":         "strict-origin-when-cross-origin",
		"Content-Security-Policy": "default-src 'none'",
	}
	for header, expectedVal := range expectedHeaders {
		got := rec.Header().Get(header)
		if got != expectedVal {
			t.Errorf("Header %q = %q, want %q", header, got, expectedVal)
		}
	}
}

func TestSecurityHeaders_HealthEndpoint(t *testing.T) {
	h := newTestHandler(t, &stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	h.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	assertSecurityHeaders(t, rec)
}

func TestSecurityHeaders_PostPlayers(t *testing.T) {
	player := coreplayer.Player{ID: "p1", Username: "alice"}
	ps := &stubPlayerService{
		registerFn: func(_ context.Context, username, password string, _ corecharacter.CreationOptions) (coreplayer.Player, error) {
			return player, nil
		},
	}
	h := newTestHandler(t, ps, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{})
	rec := httptest.NewRecorder()
	req := jsonRequest(t, http.MethodPost, "/players", `{"username":"alice","password":"password123"}`)
	h.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusCreated)
	}
	assertSecurityHeaders(t, rec)
}

func TestSecurityHeaders_AuthenticatedEndpoint(t *testing.T) {
	player := coreplayer.Player{ID: "p1"}
	char := corecharacter.Character{ID: "c1", PlayerID: "p1", Name: "Hero", Level: 1}
	ps := &stubPlayerService{authenticateFn: alwaysAuthPlayer(player)}
	cs := &stubCharacterService{
		getFn: func(_ context.Context, id string) (corecharacter.Character, error) { return char, nil },
	}
	h := newTestHandler(t, ps, cs, &stubAdventureService{}, &stubShopService{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/characters/c1", nil)
	req.Header.Set("Authorization", bearerToken("sess1"))
	h.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	assertSecurityHeaders(t, rec)
}

func TestSecurityHeaders_ErrorResponse(t *testing.T) {
	h := newTestHandler(t, &stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/players", bytes.NewReader(nil))
	h.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusUnsupportedMediaType)
	}
	assertSecurityHeaders(t, rec)
}

// -------------------------------------------------------------------
// CORS middleware
// -------------------------------------------------------------------

func TestCORS_AllowedOrigin(t *testing.T) {
	h := newTestHandler(t, &stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{},
		apihttp.WithAllowedOrigins("https://app.party2.game", "http://localhost:3000"),
	)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("Origin", "https://app.party2.game")
	h.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://app.party2.game" {
		t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, "https://app.party2.game")
	}
	if got := rec.Header().Get("Access-Control-Expose-Headers"); !strings.Contains(got, "Retry-After") {
		t.Errorf("a client elsewhere cannot read Retry-After: %q", got)
	}
	if got := rec.Header().Get("Vary"); got != "Origin" {
		t.Errorf("Vary = %q, want %q", got, "Origin")
	}
}

func TestCORS_DisallowedOrigin(t *testing.T) {
	h := newTestHandler(t, &stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{},
		apihttp.WithAllowedOrigins("https://app.party2.game"),
	)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("Origin", "https://unauthorized.evil.com")
	h.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Access-Control-Allow-Origin = %q, want empty", got)
	}
}

func TestCORS_EmptyAllowedOrigins(t *testing.T) {
	h := newTestHandler(t, &stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("Origin", "https://app.party2.game")
	h.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Access-Control-Allow-Origin = %q, want empty", got)
	}
}

func TestCORS_PreflightOptions_Allowed(t *testing.T) {
	h := newTestHandler(t, &stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{},
		apihttp.WithAllowedOrigins("https://app.party2.game"),
	)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodOptions, "/players", nil)
	req.Header.Set("Origin", "https://app.party2.game")
	h.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://app.party2.game" {
		t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, "https://app.party2.game")
	}
	if got := rec.Header().Get("Access-Control-Allow-Methods"); got != "GET, POST, PUT, DELETE, OPTIONS" {
		t.Errorf("Access-Control-Allow-Methods = %q, want %q", got, "GET, POST, PUT, DELETE, OPTIONS")
	}
	if got := rec.Header().Get("Access-Control-Allow-Headers"); got != "Content-Type, Authorization, X-Admin-Key" {
		t.Errorf("Access-Control-Allow-Headers = %q, want %q", got, "Content-Type, Authorization, X-Admin-Key")
	}
	if got := rec.Header().Get("Access-Control-Max-Age"); got != "86400" {
		t.Errorf("Access-Control-Max-Age = %q, want %q", got, "86400")
	}
	assertSecurityHeaders(t, rec)
}

func TestCORS_PreflightOptions_Disallowed(t *testing.T) {
	h := newTestHandler(t, &stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{},
		apihttp.WithAllowedOrigins("https://app.party2.game"),
	)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodOptions, "/players", nil)
	req.Header.Set("Origin", "https://unauthorized.evil.com")
	h.Router().ServeHTTP(rec, req)

	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Access-Control-Allow-Origin = %q, want empty", got)
	}
}

func TestCORS_WildcardNeverEmitted(t *testing.T) {
	h := newTestHandler(t, &stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{},
		apihttp.WithAllowedOrigins("*", "https://app.party2.game"),
	)

	// Request with Origin: *
	rec1 := httptest.NewRecorder()
	req1 := httptest.NewRequest(http.MethodGet, "/health", nil)
	req1.Header.Set("Origin", "*")
	h.Router().ServeHTTP(rec1, req1)
	if got := rec1.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Access-Control-Allow-Origin = %q, want empty for Origin: *", got)
	}

	// Request with unknown origin
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/health", nil)
	req2.Header.Set("Origin", "https://evil.com")
	h.Router().ServeHTTP(rec2, req2)
	if got := rec2.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Access-Control-Allow-Origin = %q, want empty for unknown origin", got)
	}
}

func TestCORS_ParseCORSOrigins(t *testing.T) {
	input := " https://app.party2.game , https://localhost:3000 , * , , http://127.0.0.1:8080 "
	got := apihttp.ParseCORSOrigins(input)
	want := []string{"https://app.party2.game", "https://localhost:3000", "http://127.0.0.1:8080"}

	if len(got) != len(want) {
		t.Fatalf("ParseCORSOrigins() len = %d, want %d; got = %#v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("ParseCORSOrigins()[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestPlayerDeletionEndpoints(t *testing.T) {
	var deletedPlayerID string
	var selfDeleteCalls int
	playerSvc := &stubPlayerService{
		authenticateFn: func(ctx context.Context, sessionID string) (coreplayer.Player, error) {
			if sessionID == "valid-session" || sessionID == "p2_sk_valid_token" {
				return coreplayer.Player{ID: "player-123"}, nil
			}
			return coreplayer.Player{}, coreplayer.ErrAuthentication
		},
		deleteAccountFn: func(ctx context.Context, playerID, password string) error {
			selfDeleteCalls++
			if password == "" || password == "wrongpassword" {
				return coreplayer.ErrAuthentication
			}
			deletedPlayerID = playerID
			return nil
		},
	}

	h := newTestHandler(t, playerSvc, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{}, apihttp.WithAdminAPIKey("test-admin"))
	router := h.Router()

	assertWrongPassword := func(t *testing.T, rec *httptest.ResponseRecorder) {
		t.Helper()
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 Unauthorized, got %d: %s", rec.Code, rec.Body.String())
		}
		var resp apihttp.StructuredErrorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("expected structured error response, got %q: %v", rec.Body.String(), err)
		}
		if resp.Error.Code != "WRONG_PASSWORD" {
			t.Fatalf("error code = %q, want %q", resp.Error.Code, "WRONG_PASSWORD")
		}
	}

	t.Run("DELETE /players/me rejects ended session without WRONG_PASSWORD code", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodDelete, "/players/me", bytes.NewReader([]byte(`{"password":"correctpassword"}`)))
		req.Header.Set("Authorization", "Bearer expired-session")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 Unauthorized, got %d", rec.Code)
		}
		var resp apihttp.StructuredErrorResponse
		decodeResponseBody(t, rec.Body.Bytes(), &resp)
		if resp.Error.Code != "INVALID_SESSION" {
			t.Fatalf("ended session error code = %q, want INVALID_SESSION", resp.Error.Code)
		}
	})

	for _, auth := range []struct {
		name  string
		token string
	}{
		{"session", "valid-session"},
		{"PAT", "p2_sk_valid_token"},
	} {
		for _, path := range []string{"/players/me", "/players/player-123"} {
			t.Run(path+" ("+auth.name+") rejects missing body", func(t *testing.T) {
				before := selfDeleteCalls
				req := httptest.NewRequest(http.MethodDelete, path, nil)
				req.Header.Set("Authorization", "Bearer "+auth.token)
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)

				if rec.Code != http.StatusUnsupportedMediaType {
					t.Fatalf("expected 415, got %d: %s", rec.Code, rec.Body.String())
				}
				if selfDeleteCalls != before {
					t.Fatalf("expected no DeleteAccount call, got %d", selfDeleteCalls-before)
				}
			})

			t.Run(path+" ("+auth.name+") rejects missing or empty password", func(t *testing.T) {
				for _, body := range []string{`{}`, `{"password":""}`} {
					before := selfDeleteCalls
					req := httptest.NewRequest(http.MethodDelete, path, bytes.NewReader([]byte(body)))
					req.Header.Set("Authorization", "Bearer "+auth.token)
					req.Header.Set("Content-Type", "application/json")
					rec := httptest.NewRecorder()
					router.ServeHTTP(rec, req)

					assertWrongPassword(t, rec)
					if selfDeleteCalls != before {
						t.Fatalf("body %s: expected no DeleteAccount call, got %d", body, selfDeleteCalls-before)
					}
				}
			})

			t.Run(path+" ("+auth.name+") rejects wrong password with WRONG_PASSWORD code", func(t *testing.T) {
				deletedPlayerID = ""
				req := httptest.NewRequest(http.MethodDelete, path, bytes.NewReader([]byte(`{"password":"wrongpassword"}`)))
				req.Header.Set("Authorization", "Bearer "+auth.token)
				req.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)

				assertWrongPassword(t, rec)
				if deletedPlayerID != "" {
					t.Fatalf("expected no deletion on wrong password, deleted %q", deletedPlayerID)
				}
			})

			t.Run(path+" ("+auth.name+") succeeds with valid password", func(t *testing.T) {
				deletedPlayerID = ""
				req := httptest.NewRequest(http.MethodDelete, path, bytes.NewReader([]byte(`{"password":"correctpassword"}`)))
				req.Header.Set("Authorization", "Bearer "+auth.token)
				req.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)

				if rec.Code != http.StatusOK {
					t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
				}
				if deletedPlayerID != "player-123" {
					t.Errorf("expected deleted player player-123, got %s", deletedPlayerID)
				}
			})
		}
	}

	t.Run("DELETE /players/{id} rejects non-owner player", func(t *testing.T) {
		before := selfDeleteCalls
		req := httptest.NewRequest(http.MethodDelete, "/players/player-other", nil)
		req.Header.Set("Authorization", "Bearer valid-session")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden || selfDeleteCalls != before {
			t.Fatalf("non-owner deletion returned %d, calls=%d", rec.Code, selfDeleteCalls-before)
		}
	})

	for _, tc := range []struct {
		name   string
		header string
		value  string
	}{
		{name: "X-Admin-Key only", header: "X-Admin-Key", value: "test-admin"},
		{name: "admin Bearer key only", header: "Authorization", value: "Bearer test-admin"},
	} {
		t.Run("DELETE /players/{id} rejects "+tc.name+" without player session", func(t *testing.T) {
			before := selfDeleteCalls
			req := httptest.NewRequest(http.MethodDelete, "/players/player-other", nil)
			req.Header.Set(tc.header, tc.value)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized || selfDeleteCalls != before {
				t.Fatalf("admin-only deletion returned %d, calls=%d, body=%s", rec.Code, selfDeleteCalls-before, rec.Body.String())
			}
		})
	}

	t.Run("DELETE /players/{id} rejects admin key with another player session", func(t *testing.T) {
		before := selfDeleteCalls
		req := httptest.NewRequest(http.MethodDelete, "/players/player-other", bytes.NewReader([]byte(`{"password":"correctpassword"}`)))
		req.Header.Set("Authorization", "Bearer valid-session")
		req.Header.Set("X-Admin-Key", "test-admin")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden || selfDeleteCalls != before {
			t.Fatalf("admin+other session returned %d, calls=%d, body=%s", rec.Code, selfDeleteCalls-before, rec.Body.String())
		}
	})

	t.Run("DELETE /players/{id} still requires password when owner sends admin key", func(t *testing.T) {
		before := selfDeleteCalls
		req := httptest.NewRequest(http.MethodDelete, "/players/player-123", nil)
		req.Header.Set("Authorization", "Bearer valid-session")
		req.Header.Set("X-Admin-Key", "test-admin")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnsupportedMediaType || selfDeleteCalls != before {
			t.Fatalf("owner+admin without body returned %d, calls=%d, body=%s", rec.Code, selfDeleteCalls-before, rec.Body.String())
		}
	})
}

func TestCharacterDeletionRetired(t *testing.T) {
	h := newTestHandler(t, &stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{})
	rec := httptest.NewRecorder()
	h.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/characters/hero", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("standalone deletion status = %d, want 405", rec.Code)
	}
}

func TestDeletionRunConflict(t *testing.T) {
	busy := errors.Join(errors.New("private storage context"), runhost.ErrBusy)
	playerSvc := &stubPlayerService{
		authenticateFn: func(context.Context, string) (coreplayer.Player, error) {
			return coreplayer.Player{ID: "owner"}, nil
		},
		deleteAccountFn: func(context.Context, string, string) error { return busy },
	}
	h := newTestHandler(t, playerSvc, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{})
	router := h.Router()
	for _, path := range []string{"/players/me", "/players/owner"} {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodDelete, path, strings.NewReader(`{"password":"correctpassword"}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer valid-session")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			var response apihttp.StructuredErrorResponse
			if w.Code != http.StatusConflict || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Error.Code != "RUN_BUSY" ||
				response.Error.Message == "" || strings.Contains(response.Error.Message, "private storage context") {
				t.Fatalf("delete conflict: %d %s", w.Code, w.Body.String())
			}
		})
	}
}
