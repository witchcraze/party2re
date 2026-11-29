package http_test

import (
	"cmp"
	"context"
	"encoding/json"
	"mime"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	gamehttp "github.com/witchcraze/party2re/internal/api/http"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/ratelimit"
)

const contractAdminKey = "contract-admin-key"

func TestOpenAPIResponsesMatchHandlers(t *testing.T) {
	var root struct {
		Paths map[string]map[string]struct {
			Responses map[string]map[string]any
		}
		Components struct {
			Schemas   map[string]any
			Responses map[string]map[string]any
		}
	}
	decoder := json.NewDecoder(strings.NewReader(string(gamehttp.OpenAPISpec())))
	decoder.UseNumber()
	if err := decoder.Decode(&root); err != nil {
		t.Fatal(err)
	}

	skipped := map[string]string{
		"POST /api/v1/characters/{id}/actions":              "Gateway coverage is tracked by #3090",
		"GET /api/v1/characters/{id}/context":               "Gateway coverage is tracked by #3090",
		"POST /characters/{id}/dungeons/escape":             "Dungeon run-host cutover (#948, #2890)",
		"POST /characters/{id}/dungeons/fight":              "Dungeon run-host cutover (#948, #2890)",
		"POST /characters/{id}/dungeons/mine":               "Dungeon run-host cutover (#948, #2890)",
		"POST /characters/{id}/dungeons/move":               "Dungeon run-host cutover (#948, #2890)",
		"POST /characters/{id}/dungeons/party-start":        "Dungeon run-host cutover (#948, #2890)",
		"POST /characters/{id}/dungeons/start":              "Dungeon run-host cutover (#948, #2890)",
		"POST /characters/{id}/gvg/rooms":                   "GvG Gateway migration (#948)",
		"POST /characters/{id}/gvg/rooms/{room_id}/advance": "GvG Gateway cutover (#948, #2754)",
		"POST /characters/{id}/gvg/rooms/{room_id}/join":    "GvG Gateway migration (#948)",
		"POST /characters/{id}/gvg/rooms/{room_id}/start":   "GvG Gateway cutover (#948, #2754)",
		"POST /characters/{id}/photos":                      "Server-side screenshot replacement (#949, #2638)",
		"POST /characters/{id}/pvp/rooms":                   "PvP Gateway migration (#948)",
		"POST /characters/{id}/pvp/rooms/{room_id}/join":    "PvP Gateway migration (#948)",
		"POST /characters/{id}/pvp/rooms/{room_id}/team":    "PvP Gateway migration (#948)",
		"GET /gvg/leaderboard":                              "GvG leaderboard removal (#2752)",
	}

	const credentials = `{"username":"alice","password":"test-password"}`
	covered := make(map[string]bool)
	for _, tc := range []struct {
		operation, target, auth, body string
		status                        int
	}{
		{"POST /admin/characters/{id}/unstuck", "", "admin", "", 200},
		{"POST /admin/guilds/decay-points", "", "admin", "", 200},
		{"POST /admin/maintenance", "", "admin", `{"enabled":true,"message":"Maintenance"}`, 200},
		{"PUT /admin/maintenance", "", "admin", `{"enabled":false}`, 200},
		{"GET /admin/players", "", "admin", "", 200},
		{"POST /admin/players/{id}/ban", "/admin/players/p1/ban", "admin", "", 200},
		{"GET /challenges/hall-of-fame", "", "", "", 200},
		{"GET /challenges/hall-of-fame/{tier_id}", "/challenges/hall-of-fame/0", "", "", 200},
		{"GET /challenges/tiers", "", "", "", 200},
		{"POST /characters", "", "player", `{"name":"Hero"}`, 201},
		{"DELETE /characters/{id}", "", "player", "", 200},
		{"GET /characters/{id}", "", "player", "", 200},
		{"GET /characters/{id}/adventure-chronicle", "", "player", "", 200},
		{"GET /characters/{id}/adventures", "", "player", "", 200},
		{"GET /characters/{id}/adventures", "/characters/c1/adventures?cursor=", "player", "", 200},
		{"GET /characters/{id}/dungeons", "", "player", "", 200},
		{"POST /characters/{id}/gender", "", "player", `{"gender":"f"}`, 200},
		{"POST /characters/{id}/name", "", "player", `{"name":"Renamed"}`, 200},
		{"GET /characters/{id}/profile", "", "", "", 200},
		{"GET /characters/{id}/replays", "", "player", "", 200},
		{"GET /characters/{id}/replays", "/characters/c1/replays?cursor=", "player", "", 200},
		{"GET /characters/{id}/trajectory", "", "", "", 200},
		{"GET /contest/current", "", "", "", 200},
		{"GET /contest/legends", "", "", "", 200},
		{"GET /contest/past", "", "", "", 200},
		{"POST /contest/settle", "", "admin", `{"force":false}`, 200},
		{"POST /contest/settle", "", "admin", `{"force":true}`, 202},
		{"GET /contest/venue", "", "", "", 200},
		{"GET /eventplaza", "", "", "", 200},
		{"GET /eventplaza/merchant/items", "", "", "", 200},
		{"POST /eventplaza/merchant/purchase", "", "player", `{"character_id":"c1","item_id":"item-1","quantity":1}`, 200},
		{"POST /eventplaza/presence", "", "player", `{"character_id":"c1"}`, 200},
		{"GET /guilds", "", "", "", 200},
		{"GET /gvg/rooms", "", "", "", 200},
		{"GET /gvg/rooms/{room_id}", "/gvg/rooms/gvg-room-1", "", "", 200},
		{"GET /gvg/standings/{guild_id}", "/gvg/standings/g1", "", "", 200},
		{"GET /health", "", "", "", 200},
		{"GET /homes/{id}", "", "", "", 200},
		{"GET /legends", "", "", "", 200},
		{"GET /legends/{category}", "/legends/comp_job", "", "", 200},
		{"GET /maintenance", "", "", "", 200},
		{"GET /naming-hall/dialogue", "", "", "", 200},
		{"GET /news", "", "", "", 200},
		{"POST /news", "", "admin", `{"category":"announcement","title":"Update","content":"Update notes","author":"Admin"}`, 201},
		{"GET /news/{id}", "/news/news-1", "", "", 200},
		{"GET /notifications", "", "player", "", 200},
		{"POST /notifications/read-all", "", "player", "", 204},
		{"GET /notifications/unread-count", "", "player", "", 200},
		{"DELETE /notifications/{id}", "/notifications/notif-1", "player", "", 204},
		{"POST /notifications/{id}/read", "/notifications/notif-1/read", "player", "", 204},
		{"GET /openapi.json", "", "", "", 200},
		{"GET /player/tokens", "", "player", "", 200},
		{"POST /player/tokens", "", "player", `{"name":"Contract test"}`, 201},
		{"DELETE /player/tokens/{id}", "/player/tokens/token-1", "player", "", 200},
		{"POST /players", "", "", credentials, 201},
		{"DELETE /players/me", "", "player", `{"password":"test-password"}`, 200},
		{"DELETE /players/{id}", "/players/p1", "player", `{"password":"test-password"}`, 200},
		{"GET /pvp/rooms", "", "", "", 200},
		{"GET /pvp/rooms/{room_id}", "/pvp/rooms/room-1", "", "", 200},
		{"GET /rankings/alchemy", "", "", "", 200},
		{"GET /rankings/casino-wins", "", "", "", 200},
		{"GET /rankings/helpers", "", "", "", 200},
		{"GET /rankings/hero-count", "", "", "", 200},
		{"GET /rankings/job-popularity", "", "", "", 200},
		{"GET /rankings/mao-count", "", "", "", 200},
		{"GET /rankings/monster-kills", "", "", "", 200},
		{"POST /rankings/refresh", "", "admin", "", 200},
		{"GET /rankings/weekly-job-change", "", "", "", 200},
		{"GET /rankings/{type}", "/rankings/pvp_victory", "", "", 200},
		{"GET /replays/recent", "", "", "", 200},
		{"GET /replays/recent", "/replays/recent?cursor=", "", "", 200},
		{"GET /replays/{id}", "/replays/replay-1", "player", "", 200},
		{"GET /replays/{id}", "/replays/historical", "player", "", 200},
		{"DELETE /sessions", "", "player", "", 204},
		{"POST /sessions", "", "", credentials, 201},
	} {
		method, path, _ := strings.Cut(tc.operation, " ")
		status := strconv.Itoa(tc.status)
		if _, skip := skipped[tc.operation]; skip {
			t.Errorf("%s has both fixtures and an exclusion", tc.operation)
		}
		key := tc.operation + "/" + status
		covered[key] = true

		target := cmp.Or(tc.target, strings.ReplaceAll(path, "{id}", "c1"))
		t.Run(method+" "+target+"/"+status, func(t *testing.T) {
			response := root.Paths[path][strings.ToLower(method)].Responses[status]
			if response == nil {
				t.Fatalf("OpenAPI does not declare response %s", status)
			}
			if ref, ok := response["$ref"].(string); ok {
				response = root.Components.Responses[strings.TrimPrefix(ref, "#/components/responses/")]
				if response == nil {
					t.Fatalf("unresolved response reference %s", ref)
				}
			}
			req := httptest.NewRequest(method, target, strings.NewReader(tc.body))
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			switch tc.auth {
			case "player":
				req.Header.Set("Authorization", "Bearer contract-session")
			case "admin":
				req.Header.Set("X-Admin-Key", contractAdminKey)
			}

			rec := httptest.NewRecorder()
			newRESTContractRouter(t).ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status %d, want %d: %s", rec.Code, tc.status, rec.Body.String())
			}
			if req.Pattern != tc.operation {
				t.Fatalf("request matched %q, want %q", req.Pattern, tc.operation)
			}
			if rec.Code == http.StatusNoContent {
				if rec.Body.Len() != 0 || response["content"] != nil {
					t.Fatal("204 must have no payload or content schema")
				}
				return
			}

			mediaType, _, err := mime.ParseMediaType(rec.Header().Get("Content-Type"))
			if err != nil || mediaType != "application/json" {
				t.Fatalf("expected JSON content type, got %q", rec.Header().Get("Content-Type"))
			}
			content, _ := response["content"].(map[string]any)
			media, _ := content[mediaType].(map[string]any)
			schema, ok := media["schema"].(map[string]any)
			if !ok {
				t.Fatal("OpenAPI response has no JSON schema")
			}
			var payload any
			decoder := json.NewDecoder(rec.Body)
			decoder.UseNumber()
			if err := decoder.Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if err := checkOpenAPIPayload(root.Components.Schemas, schema, payload); err != nil {
				t.Fatal(err)
			}
			if ref, ok := schema["$ref"].(string); ok {
				schema, _ = root.Components.Schemas[strings.TrimPrefix(ref, "#/components/schemas/")].(map[string]any)
			}
			if obj, ok := payload.(map[string]any); ok {
				if required, _ := schema["required"].([]any); len(required) > 0 {
					delete(obj, required[0].(string))
					if checkOpenAPIPayload(root.Components.Schemas, schema, obj) == nil {
						t.Fatal("schema accepted a missing required response property")
					}
				}
			}
		})
	}

	for path, operations := range root.Paths {
		for method, operation := range operations {
			key := strings.ToUpper(method) + " " + path
			if reason, ok := skipped[key]; ok {
				t.Logf("excluded %s: %s", key, reason)
				delete(skipped, key)
				continue
			}
			for status := range operation.Responses {
				if strings.HasPrefix(status, "2") && !covered[key+"/"+status] {
					t.Errorf("%s is missing a response fixture for %s", key, status)
				}
			}
		}
	}
	for key := range skipped {
		t.Errorf("remove the OpenAPI response exclusion for retired operation %s", key)
	}
}

func TestOpenAPIConstraintBoundaries(t *testing.T) {
	var root map[string]any
	decoder := json.NewDecoder(strings.NewReader(string(gamehttp.OpenAPISpec())))
	decoder.UseNumber()
	if err := decoder.Decode(&root); err != nil {
		t.Fatal(err)
	}
	schemas := root["components"].(map[string]any)["schemas"].(map[string]any)
	for _, tc := range []struct {
		schema, field, payload string
		valid                  bool
	}{
		{"AlchemyCompendium", "entries", `null`, true},
		{"AlchemyCompendium", "entries", `[]`, true},
		{"AlchemyCompendium", "entries", `[{}]`, false},
		{"CasinoRoomView", "room", `{"password_hash":"secret"}`, false},
	} {
		t.Run(tc.schema+"/"+tc.field+"/"+tc.payload, func(t *testing.T) {
			schema := schemas[tc.schema].(map[string]any)
			if tc.field != "" {
				schema = schema["properties"].(map[string]any)[tc.field].(map[string]any)
			}
			var value any
			decoder := json.NewDecoder(strings.NewReader(tc.payload))
			decoder.UseNumber()
			if err := decoder.Decode(&value); err != nil {
				t.Fatal(err)
			}
			if err := checkOpenAPIPayload(schemas, schema, value); (err == nil) != tc.valid {
				t.Fatalf("valid=%t: %v", tc.valid, err)
			}
		})
	}
}

// minLength counts Unicode characters, independently of any nonblank pattern.
func TestOpenAPIPayloadMinLengthCountsCharacters(t *testing.T) {
	for _, tc := range []struct {
		value string
		valid bool
	}{{"", false}, {"あ", false}, {"あい", true}} {
		schema := map[string]any{"type": "string", "minLength": json.Number("2")}
		if err := checkOpenAPIPayload(nil, schema, tc.value); (err == nil) != tc.valid {
			t.Errorf("minLength for %q: valid=%t: %v", tc.value, tc.valid, err)
		}
	}
}

func TestOpenAPIAuthRateLimit429Contract(t *testing.T) {
	var root map[string]any
	decoder := json.NewDecoder(strings.NewReader(string(gamehttp.OpenAPISpec())))
	decoder.UseNumber()
	if err := decoder.Decode(&root); err != nil {
		t.Fatal(err)
	}
	components := root["components"].(map[string]any)
	schemas := components["schemas"].(map[string]any)
	responses := components["responses"].(map[string]any)
	paths := root["paths"].(map[string]any)

	limiter := ratelimit.NewMemoryLimiter()
	h, err := gamehttp.NewHandler(
		&stubPlayerService{
			registerFn: func(_ context.Context, username, _ string) (coreplayer.Player, error) {
				return coreplayer.Player{ID: "p1", Username: username}, nil
			},
			loginFn: func(_ context.Context, _, _ string) (coreplayer.Session, error) {
				return coreplayer.Session{ID: "s1", PlayerID: "p1"}, nil
			},
		},
		&stubCharacterService{}, &stubAdventureService{}, &stubShopService{},
		gamehttp.WithRateLimiter(limiter, gamehttp.RateLimitConfig{
			PublicLimit:  1,
			PublicWindow: time.Minute,
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	router := h.Router()
	body := `{"username":"alice","password":"password123"}`

	for _, path := range []string{"/players", "/sessions"} {
		t.Run("POST "+path, func(t *testing.T) {
			for i := range 2 {
				req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.RemoteAddr = "203.0.113.10:12345"
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				if i == 0 {
					if rec.Code != http.StatusCreated {
						t.Fatalf("first request status = %d, want 201", rec.Code)
					}
					continue
				}
				if rec.Code != http.StatusTooManyRequests {
					t.Fatalf("second request status = %d, want 429: %s", rec.Code, rec.Body.String())
				}

				op := paths[path].(map[string]any)["post"].(map[string]any)
				rawResp, ok := op["responses"].(map[string]any)["429"].(map[string]any)
				if !ok {
					t.Fatalf("POST %s missing 429 OpenAPI response", path)
				}
				ref, ok := rawResp["$ref"].(string)
				if !ok {
					t.Fatalf("POST %s 429 response should use a shared $ref, got %v", path, rawResp)
				}
				resp := responses[strings.TrimPrefix(ref, "#/components/responses/")].(map[string]any)

				schema := resp["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
				var payload any
				dec := json.NewDecoder(rec.Body)
				dec.UseNumber()
				if err := dec.Decode(&payload); err != nil {
					t.Fatal(err)
				}
				if err := checkOpenAPIPayload(schemas, schema, payload); err != nil {
					t.Fatalf("429 body mismatch: %v", err)
				}

				declaredHeaders, _ := resp["headers"].(map[string]any)
				for _, name := range []string{"Retry-After", "X-RateLimit-Limit", "X-RateLimit-Remaining", "X-RateLimit-Reset"} {
					hdrSpec, ok := declaredHeaders[name].(map[string]any)
					if !ok {
						t.Fatalf("OpenAPI 429 response missing header %s", name)
					}
					val := rec.Header().Get(name)
					if val == "" {
						t.Fatalf("response missing header %s", name)
					}
					if err := checkOpenAPIPayload(schemas, hdrSpec["schema"].(map[string]any), json.Number(val)); err != nil {
						t.Fatalf("header %s=%q violates OpenAPI schema: %v", name, val, err)
					}
				}
			}
		})
	}
}
