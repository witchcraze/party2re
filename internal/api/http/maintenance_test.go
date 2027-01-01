package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/valkey-io/valkey-go"
	apihttp "github.com/witchcraze/party2re/internal/api/http"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/maintenance"
	"github.com/witchcraze/party2re/internal/ratelimit"
	"github.com/witchcraze/party2re/internal/testutil/valkeytest"
)

type stubMaintenanceService struct {
	status maintenance.Status
	getErr error
	setErr error
}

func (s *stubMaintenanceService) GetStatus(ctx context.Context) (maintenance.Status, error) {
	if s.getErr != nil {
		return maintenance.Status{}, s.getErr
	}
	return s.status, nil
}

func (s *stubMaintenanceService) SetMaintenance(ctx context.Context, enabled bool, message string, estimatedEndTime *time.Time) (maintenance.Status, error) {
	if s.setErr != nil {
		return maintenance.Status{}, s.setErr
	}
	s.status = maintenance.Status{
		Enabled:          enabled,
		Message:          message,
		EstimatedEndTime: estimatedEndTime,
		UpdatedAt:        time.Now().UTC(),
	}
	return s.status, nil
}

func TestMaintenanceEndpoints(t *testing.T) {
	maintSvc := &stubMaintenanceService{
		status: maintenance.Status{
			Enabled:   false,
			Message:   "Normal operation",
			UpdatedAt: time.Now().UTC(),
		},
	}

	h, err := apihttp.NewTestHandler(
		&stubPlayerService{
			authenticateFn: func(ctx context.Context, sessionID string) (coreplayer.Player, error) {
				return coreplayer.Player{ID: "player-1"}, nil
			},
		},
		&stubCharacterService{
			getFn: func(ctx context.Context, id string) (corecharacter.Character, error) {
				return corecharacter.Character{ID: id, PlayerID: "player-1"}, nil
			},
		},
		&stubAdventureService{},
		&stubShopService{},
		apihttp.WithMaintenance(maintSvc),
		apihttp.WithAdminAPIKey("secret-admin-key"),
	)
	if err != nil {
		t.Fatalf("failed to create handler: %v", err)
	}
	router := h.Router()

	t.Run("GET /maintenance returns current status", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/maintenance", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rec.Code)
		}
		var st maintenance.Status
		if err := json.NewDecoder(rec.Body).Decode(&st); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if st.Enabled {
			t.Errorf("expected maintenance disabled, got true")
		}
	})

	t.Run("POST /admin/maintenance rejects unauthorized request", func(t *testing.T) {
		body := `{"enabled": true, "message": "Scheduled maintenance"}`
		req := httptest.NewRequest(http.MethodPost, "/admin/maintenance", bytes.NewReader([]byte(body)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 Unauthorized, got %d", rec.Code)
		}
	})

	t.Run("POST /admin/maintenance returns 400 for invalid message", func(t *testing.T) {
		maintSvc.setErr = maintenance.ErrInvalidMessage
		t.Cleanup(func() { maintSvc.setErr = nil })

		body := `{"enabled": true, "message": "a\u202eb"}`
		req := httptest.NewRequest(http.MethodPost, "/admin/maintenance", bytes.NewReader([]byte(body)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Admin-Key", "secret-admin-key")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request, got %d: %s", rec.Code, rec.Body.String())
		}
		var resp apihttp.StructuredErrorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp.Error.Code != "MAINTENANCE_INVALID_MESSAGE" {
			t.Fatalf("expected MAINTENANCE_INVALID_MESSAGE error, got %s (%v)", rec.Body.String(), err)
		}
	})

	t.Run("POST /admin/maintenance enables maintenance with valid key", func(t *testing.T) {
		body := `{"enabled": true, "message": "Emergency maintenance"}`
		req := httptest.NewRequest(http.MethodPost, "/admin/maintenance", bytes.NewReader([]byte(body)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Admin-Key", "secret-admin-key")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}
		if !maintSvc.status.Enabled {
			t.Errorf("expected maintenance to be enabled in service")
		}
	})

	t.Run("maintenanceMiddleware blocks normal routes with 503 when enabled", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/characters/char-1", nil)
		req.Header.Set("Authorization", "Bearer session-token")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected 503 Service Unavailable, got %d: %s", rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Retry-After") != "300" {
			t.Errorf("Retry-After = %q, want 300", rec.Header().Get("Retry-After"))
		}
		var body struct {
			Error            apihttp.ErrorDetail `json:"error"`
			EstimatedEndTime *time.Time          `json:"estimated_end_time"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode maintenance body: %v", err)
		}
		if body.Error.Code != "MAINTENANCE_MODE" || body.Error.Message != "Emergency maintenance" {
			t.Errorf("maintenance error = %+v", body.Error)
		}
	})

	t.Run("maintenanceMiddleware blocks whitespace-only Bearer token with 503", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/characters/char-1", nil)
		req.Header.Set("Authorization", "Bearer   ")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected 503 Service Unavailable, got %d: %s", rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Retry-After") != "300" {
			t.Errorf("Retry-After = %q, want 300", rec.Header().Get("Retry-After"))
		}
		var body struct {
			Error            apihttp.ErrorDetail `json:"error"`
			EstimatedEndTime *time.Time          `json:"estimated_end_time"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode maintenance body: %v", err)
		}
		if body.Error.Code != "MAINTENANCE_MODE" || body.Error.Message != "Emergency maintenance" {
			t.Errorf("maintenance error = %+v", body.Error)
		}
	})

	t.Run("maintenanceMiddleware blocks whitespace-only X-Admin-Key without Bearer fallback", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/characters/char-1", nil)
		req.Header.Set("X-Admin-Key", "   ")
		req.Header.Set("Authorization", "Bearer secret-admin-key")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected 503 Service Unavailable, got %d: %s", rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Retry-After") != "300" {
			t.Errorf("Retry-After = %q, want 300", rec.Header().Get("Retry-After"))
		}
		var body struct {
			Error            apihttp.ErrorDetail `json:"error"`
			EstimatedEndTime *time.Time          `json:"estimated_end_time"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode maintenance body: %v", err)
		}
		if body.Error.Code != "MAINTENANCE_MODE" || body.Error.Message != "Emergency maintenance" {
			t.Errorf("maintenance error = %+v", body.Error)
		}
	})

	t.Run("maintenanceMiddleware permits /health during maintenance", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK for /health, got %d", rec.Code)
		}
	})

	t.Run("maintenanceMiddleware permits /openapi.json during maintenance", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/openapi.json", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK for /openapi.json, got %d", rec.Code)
		}
	})

	t.Run("maintenanceMiddleware permits admin requests during maintenance", func(t *testing.T) {
		body := `{"enabled": false, "message": "Resumed"}`
		req := httptest.NewRequest(http.MethodPut, "/admin/maintenance", bytes.NewReader([]byte(body)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Admin-Key", "secret-admin-key")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK for admin request, got %d: %s", rec.Code, rec.Body.String())
		}
		if maintSvc.status.Enabled {
			t.Errorf("expected maintenance disabled after update")
		}
	})
}

type countingMaintenanceDBRepo struct {
	getCalls int64
	status   maintenance.Status
}

func (c *countingMaintenanceDBRepo) GetStatus(ctx context.Context) (maintenance.Status, error) {
	atomic.AddInt64(&c.getCalls, 1)
	return c.status, nil
}

func (c *countingMaintenanceDBRepo) SetStatus(ctx context.Context, status maintenance.Status) error {
	c.status = status
	return nil
}

func TestMaintenanceMiddleware_WithValkeyRepository_EliminatesRepeatedDBQueries(t *testing.T) {
	dbRepo := &countingMaintenanceDBRepo{
		status: maintenance.Status{
			Enabled:   false,
			Message:   "System is operating normally.",
			UpdatedAt: time.Now().UTC(),
		},
	}

	emptyCache := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(context.Context, valkey.Completed) valkey.ValkeyResult {
		return valkeytest.MakeNilResult()
	}))
	valkeyRepo := maintenance.NewValkeyRepository(emptyCache, dbRepo)

	maintService, err := maintenance.NewService(valkeyRepo)
	if err != nil {
		t.Fatalf("failed to create maintenance service: %v", err)
	}

	h, err := apihttp.NewTestHandler(
		&stubPlayerService{
			authenticateFn: func(ctx context.Context, sessionID string) (coreplayer.Player, error) {
				return coreplayer.Player{ID: "player-1"}, nil
			},
		},
		&stubCharacterService{
			getFn: func(ctx context.Context, id string) (corecharacter.Character, error) {
				return corecharacter.Character{ID: id, PlayerID: "player-1"}, nil
			},
		},
		&stubAdventureService{},
		&stubShopService{},
		apihttp.WithMaintenance(maintService),
	)
	if err != nil {
		t.Fatalf("failed to create handler: %v", err)
	}
	router := h.Router()

	// Dispatch 50 normal HTTP requests
	for i := 0; i < 50; i++ {
		req := httptest.NewRequest(http.MethodGet, "/maintenance", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("request %d returned %d", i, rec.Code)
		}
	}

	// Verify that the underlying database repository was queried at most 1 time, NOT 50 times
	calls := atomic.LoadInt64(&dbRepo.getCalls)
	if calls > 1 {
		t.Errorf("expected at most 1 database query across 50 requests, got %d", calls)
	}
}

func TestStoreOutage_RejectsRequestsUntilRecovery(t *testing.T) {
	outage := errors.New("dial tcp 10.0.0.5:6379: connection refused")
	var limiterErr error
	limiter := &stubRateLimiter{allowFn: func(_ context.Context, _ string, limit int64, window time.Duration) (ratelimit.Result, error) {
		return ratelimit.Result{Allowed: limiterErr == nil, Limit: limit, Remaining: limit, ResetAfter: window}, limiterErr
	}}
	maint := &stubMaintenanceService{}
	registered := 0
	router := newTestHandler(t, &stubPlayerService{
		registerFn: func(context.Context, string, string, corecharacter.CreationOptions) (coreplayer.Player, error) {
			registered++
			return coreplayer.Player{ID: "p1"}, nil
		},
		authenticateFn: func(context.Context, string) (coreplayer.Player, error) {
			return coreplayer.Player{ID: "player-1"}, nil
		},
	}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{},
		apihttp.WithRateLimiter(limiter), apihttp.WithMaintenance(maint), apihttp.WithAdminAPIKey("admin"),
		apihttp.WithWebClient(fstest.MapFS{"index.html": {}, "assets/app.js": {}})).Router()
	serve := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(`{"username":"testuser","password":"password123"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer token")
		req.Header.Set("X-Admin-Key", "admin")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	for name, setOutage := range map[string]func(error){
		"rate limiter": func(err error) { limiterErr = err },
		"maintenance":  func(err error) { maint.getErr = err },
	} {
		t.Run(name, func(t *testing.T) {
			registered = 0
			setOutage(outage)
			// Operators monitor /api/v1/registration in place of a readiness endpoint (#5020), so it must not become a system path.
			for _, request := range [][2]string{{http.MethodPost, "/players"}, {http.MethodPost, "/sessions"}, {http.MethodGet, "/characters/c1"}, {http.MethodGet, "/api/v1/registration"}} {
				rec := serve(request[0], request[1])
				if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "INTERNAL_SERVER_ERROR") || strings.Contains(rec.Body.String(), "10.0.0.5") {
					t.Errorf("%v: got %d %s", request, rec.Code, rec.Body)
				}
			}
			if registered != 0 {
				t.Errorf("registration ran %d times during the outage", registered)
			}
			for _, path := range []string{"/health", "/openapi.json", "/", "/assets/app.js"} {
				if rec := serve(http.MethodGet, path); rec.Code != http.StatusOK {
					t.Errorf("%s: got %d", path, rec.Code)
				}
			}
			setOutage(nil)
			if rec := serve(http.MethodPost, "/players"); rec.Code != http.StatusCreated || registered != 1 {
				t.Errorf("after recovery: got %d %s", rec.Code, rec.Body)
			}
		})
	}
}
