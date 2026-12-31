package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"

	"net/http"
	"net/http/httptest"
	"testing"

	apihttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/guild"
)

func TestAdminDecayGuildPoints(t *testing.T) {
	const adminKey = "secret-admin-key"

	setupHandler := func(guildSvc *stubGuildService) http.Handler {
		opts := []apihttp.Option{
			apihttp.WithAdminAPIKey(adminKey),
		}
		if guildSvc != nil {
			opts = append(opts, apihttp.WithGuild(guildSvc))
		}
		h, err := apihttp.NewTestHandler(
			&stubPlayerService{},
			&stubCharacterService{},
			&stubAdventureService{},
			&stubShopService{},
			opts...,
		)
		if err != nil {
			t.Fatalf("failed to create handler: %v", err)
		}
		return h.Router()
	}

	t.Run("401 Unauthorized without admin credentials", func(t *testing.T) {
		guildSvc := &stubGuildService{}
		router := setupHandler(guildSvc)

		req := httptest.NewRequest(http.MethodPost, "/admin/guilds/decay-points", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 Unauthorized, got %d", rec.Code)
		}
	})

	t.Run("403 Forbidden with invalid admin key", func(t *testing.T) {
		guildSvc := &stubGuildService{}
		router := setupHandler(guildSvc)

		req := httptest.NewRequest(http.MethodPost, "/admin/guilds/decay-points", nil)
		req.Header.Set("X-Admin-Key", "wrong-key")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Errorf("expected 403 Forbidden, got %d", rec.Code)
		}
	})

	t.Run("200 OK with valid factor", func(t *testing.T) {
		var receivedFactor float64
		guildSvc := &stubGuildService{
			decayGuildPointsFn: func(ctx context.Context, factor float64) (float64, error) {
				receivedFactor = factor
				return factor, nil
			},
		}
		router := setupHandler(guildSvc)

		body := map[string]float64{"factor": 0.75}
		bodyBytes, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "/admin/guilds/decay-points", bytes.NewReader(bodyBytes))
		req.Header.Set("X-Admin-Key", adminKey)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}
		if receivedFactor != 0.75 {
			t.Errorf("expected factor 0.75, got %f", receivedFactor)
		}

		var resp map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if resp["status"] != "ok" {
			t.Errorf("expected status ok, got %v", resp["status"])
		}
		if resp["factor"] != 0.75 {
			t.Errorf("expected factor 0.75, got %v", resp["factor"])
		}
	})

	t.Run("200 OK with default factor when body empty", func(t *testing.T) {
		var receivedFactor float64
		guildSvc := &stubGuildService{
			decayGuildPointsFn: func(ctx context.Context, factor float64) (float64, error) {
				receivedFactor = factor
				return guild.DefaultPointDecayFactor, nil
			},
		}
		router := setupHandler(guildSvc)

		req := httptest.NewRequest(http.MethodPost, "/admin/guilds/decay-points", nil)
		req.Header.Set("X-Admin-Key", adminKey)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}
		if receivedFactor != 0 {
			t.Errorf("expected raw factor 0 passed to service, got %f", receivedFactor)
		}
		var resp map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if resp["factor"] != guild.DefaultPointDecayFactor {
			t.Errorf("expected applied factor %f, got %v", guild.DefaultPointDecayFactor, resp["factor"])
		}
	})

	t.Run("400 Bad Request with factor > 1.0", func(t *testing.T) {
		guildSvc := &stubGuildService{
			decayGuildPointsFn: func(ctx context.Context, factor float64) (float64, error) {
				return 0, guild.ErrInvalidDecayFactor
			},
		}
		router := setupHandler(guildSvc)

		body := map[string]float64{"factor": 1.5}
		bodyBytes, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "/admin/guilds/decay-points", bytes.NewReader(bodyBytes))
		req.Header.Set("X-Admin-Key", adminKey)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Errorf("expected 400 Bad Request, got %d", rec.Code)
		}
	})

	t.Run("500 Internal Server Error when service fails", func(t *testing.T) {
		guildSvc := &stubGuildService{
			decayGuildPointsFn: func(ctx context.Context, factor float64) (float64, error) {
				return 0, errors.New("database error")
			},
		}
		router := setupHandler(guildSvc)

		req := httptest.NewRequest(http.MethodPost, "/admin/guilds/decay-points", nil)
		req.Header.Set("X-Admin-Key", adminKey)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusInternalServerError {
			t.Errorf("expected 500 Internal Server Error, got %d", rec.Code)
		}
	})

	t.Run("chunked valid body decodes factor", func(t *testing.T) {
		var receivedFactor float64
		called := false
		guildSvc := &stubGuildService{
			decayGuildPointsFn: func(ctx context.Context, factor float64) (float64, error) {
				called = true
				receivedFactor = factor
				return factor, nil
			},
		}
		router := setupHandler(guildSvc)

		req := httptest.NewRequest(http.MethodPost, "/admin/guilds/decay-points", bytes.NewReader([]byte(`{"factor": 0.5}`)))
		req.ContentLength = -1
		req.Header.Set("X-Admin-Key", adminKey)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}
		if !called || receivedFactor != 0.5 {
			t.Fatalf("expected DecayGuildPoints(0.5), called=%v factor=%f", called, receivedFactor)
		}
	})

	t.Run("chunked empty body uses default factor", func(t *testing.T) {
		var receivedFactor float64
		called := false
		guildSvc := &stubGuildService{
			decayGuildPointsFn: func(ctx context.Context, factor float64) (float64, error) {
				called = true
				receivedFactor = factor
				return guild.DefaultPointDecayFactor, nil
			},
		}
		router := setupHandler(guildSvc)

		req := httptest.NewRequest(http.MethodPost, "/admin/guilds/decay-points", bytes.NewReader(nil))
		req.ContentLength = -1
		req.Header.Set("X-Admin-Key", adminKey)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}
		if !called || receivedFactor != 0 {
			t.Fatalf("expected DecayGuildPoints(0), called=%v factor=%f", called, receivedFactor)
		}
	})

	t.Run("chunked invalid JSON returns 400", func(t *testing.T) {
		called := false
		guildSvc := &stubGuildService{
			decayGuildPointsFn: func(ctx context.Context, factor float64) (float64, error) {
				called = true
				return factor, nil
			},
		}
		router := setupHandler(guildSvc)

		req := httptest.NewRequest(http.MethodPost, "/admin/guilds/decay-points", bytes.NewReader([]byte(`{`)))
		req.ContentLength = -1
		req.Header.Set("X-Admin-Key", adminKey)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request, got %d: %s", rec.Code, rec.Body.String())
		}
		if called {
			t.Fatal("expected service not to be called on invalid JSON")
		}
		var errBody apihttp.StructuredErrorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
			t.Fatalf("decode error body: %v", err)
		}
		if errBody.Error.Code != "INVALID_REQUEST_BODY" {
			t.Errorf("expected error code INVALID_REQUEST_BODY, got %q", errBody.Error.Code)
		}
	})

	t.Run("chunked wrong Content-Type returns 415", func(t *testing.T) {
		called := false
		guildSvc := &stubGuildService{
			decayGuildPointsFn: func(ctx context.Context, factor float64) (float64, error) {
				called = true
				return factor, nil
			},
		}
		router := setupHandler(guildSvc)

		req := httptest.NewRequest(http.MethodPost, "/admin/guilds/decay-points", bytes.NewReader([]byte(`{"factor": 0.5}`)))
		req.ContentLength = -1
		req.Header.Set("X-Admin-Key", adminKey)
		req.Header.Set("Content-Type", "text/plain")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("expected 415 Unsupported Media Type, got %d: %s", rec.Code, rec.Body.String())
		}
		if called {
			t.Fatal("expected service not to be called on wrong Content-Type")
		}
		var errBody apihttp.StructuredErrorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
			t.Fatalf("decode error body: %v", err)
		}
		if errBody.Error.Code != "UNSUPPORTED_MEDIA_TYPE" {
			t.Errorf("expected error code UNSUPPORTED_MEDIA_TYPE, got %q", errBody.Error.Code)
		}
	})

}

// stubGuildService serves only admin point decay; embedding panics on any other call.
type stubGuildService struct {
	apihttp.GuildService
	decayGuildPointsFn func(ctx context.Context, factor float64) (float64, error)
	listing            guild.Listing
}

func (s *stubGuildService) Listing(context.Context) (guild.Listing, error) {
	return s.listing, nil
}

func (s *stubGuildService) DecayGuildPoints(ctx context.Context, factor float64) (float64, error) {
	if s.decayGuildPointsFn != nil {
		return s.decayGuildPointsFn(ctx, factor)
	}
	return factor, nil
}

func (s *stubGuildService) Found(context.Context, string, string) (guild.Founding, error) {
	return guild.Founding{}, nil
}

func TestGetGuildListingIsAnonymousAndSanitized(t *testing.T) {
	at := time.Date(2026, 11, 18, 15, 0, 0, 0, time.UTC)
	svc := &stubGuildService{listing: guild.Listing{GeneratedAt: &at, Guilds: []guild.ListingEntry{{
		Name: "銀の盾", Mark: "mark_003", Color: "#33CCFF", Message: "よろしく", Points: 80,
		Members: []guild.ListingMember{{Name: "勇者", Title: guild.DefaultTitleLeader}},
	}}}}
	h, err := apihttp.NewTestHandler(&stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{}, apihttp.WithGuild(svc))
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/guilds", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
	var body struct {
		GeneratedAt string           `json:"generated_at"`
		Guilds      []map[string]any `json:"guilds"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.GeneratedAt != "2026-11-18T15:00:00Z" || len(body.Guilds) != 1 {
		t.Fatalf("body=%s", rec.Body)
	}
	keys := slices.Sorted(maps.Keys(body.Guilds[0]))
	if want := []string{"color", "mark", "members", "message", "name", "points"}; !slices.Equal(keys, want) {
		t.Fatalf("guild fields=%v want %v", keys, want)
	}
	member := body.Guilds[0]["members"].([]any)[0].(map[string]any)
	if len(member) != 2 || member["name"] != "勇者" || member["title"] != guild.DefaultTitleLeader {
		t.Fatalf("member=%v", member)
	}
}
