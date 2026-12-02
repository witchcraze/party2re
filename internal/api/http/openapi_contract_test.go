package http_test

import (
	"cmp"
	"context"
	"encoding/json"
	"mime"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	gamehttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/maintenance"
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
		{"POST /eventplaza/merchant/purchase", "", "player", `{"character_id":"c1","item_id":"item-1"}`, 200},
		{"POST /eventplaza/presence", "", "player", `{"character_id":"c1"}`, 200},
		{"GET /guilds", "", "", "", 200},
		{"GET /gvg/rooms", "", "", "", 200},
		{"GET /gvg/rooms/{room_id}", "/gvg/rooms/gvg-room-1", "", "", 200},
		{"GET /gvg/standings/{guild_id}", "/gvg/standings/g1", "", "", 200},
		{"GET /health", "", "", "", 200},
		{"GET /homes/{id}", "", "", "", 200},
		{"GET /homes/{id}", "/homes/c1?visitor_id=c1", "", "", 200},
		{"GET /homes/{id}", "/homes/char-not-found", "", "", 404},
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

func TestOpenAPIPayloadConst(t *testing.T) {
	schema := map[string]any{"type": "string", "const": "MAINTENANCE_MODE"}
	if err := checkOpenAPIPayload(nil, schema, "MAINTENANCE_MODE"); err != nil {
		t.Errorf("matching const rejected: %v", err)
	}
	if checkOpenAPIPayload(nil, schema, "RATE_LIMITED") == nil {
		t.Error("schema accepted a value other than its const")
	}
}

type denyAllLimiter struct{}

func (denyAllLimiter) Allow(context.Context, string, int64, time.Duration) (ratelimit.Result, error) {
	return ratelimit.Result{Limit: 1, ResetAfter: 30 * time.Second}, nil
}

// TestOpenAPIMiddlewareResponses derives each operation's 429/503 declaration from the middleware's actual behavior.
func TestOpenAPIMiddlewareResponses(t *testing.T) {
	var root struct {
		Paths      map[string]map[string]struct{ Responses map[string]map[string]any }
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
	pathParam := regexp.MustCompile(`\{[^}]+\}`)

	for _, tc := range []struct {
		status   int
		response string
		headers  []string
		option   gamehttp.Option
	}{
		{http.StatusTooManyRequests, "RateLimitExceeded", []string{"Retry-After", "X-RateLimit-Limit", "X-RateLimit-Remaining", "X-RateLimit-Reset"}, gamehttp.WithRateLimiter(denyAllLimiter{}, gamehttp.RateLimitConfig{
			PublicLimit: 1, PublicWindow: time.Minute, GeneralLimit: 1, GeneralWindow: time.Minute,
		})},
		{http.StatusServiceUnavailable, "ServiceUnavailable", []string{"Retry-After"}, gamehttp.WithMaintenance(&stubMaintenanceService{
			status: maintenance.Status{Enabled: true}, isEnable: true,
		})},
	} {
		t.Run(tc.response, func(t *testing.T) {
			h, err := gamehttp.NewHandler(&stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{}, tc.option)
			if err != nil {
				t.Fatal(err)
			}
			router := h.Router()
			shared := root.Components.Responses[tc.response]
			status := strconv.Itoa(tc.status)
			declaredHeaders, _ := shared["headers"].(map[string]any)
			for _, name := range tc.headers {
				if header, _ := declaredHeaders[name].(map[string]any); header["required"] != true {
					t.Errorf("%s must declare required header %s", tc.response, name)
				}
			}
			for path, operations := range root.Paths {
				for method, operation := range operations {
					label := strings.ToUpper(method) + " " + path
					req := httptest.NewRequest(strings.ToUpper(method), pathParam.ReplaceAllString(path, "x"), nil)
					req.Header.Set("Authorization", "Bearer contract-session")
					rec := httptest.NewRecorder()
					router.ServeHTTP(rec, req)

					declared, ok := operation.Responses[status]
					if (rec.Code == tc.status) != ok {
						t.Errorf("%s: middleware returned %d, OpenAPI declares %s: %t", label, rec.Code, status, ok)
						continue
					}
					if !ok {
						continue
					}
					if declared["$ref"] != "#/components/responses/"+tc.response {
						t.Errorf("%s %s: reference #/components/responses/%s, got %v", label, status, tc.response, declared)
						continue
					}
					schema := shared["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
					var payload any
					body := json.NewDecoder(rec.Body)
					body.UseNumber()
					if err := body.Decode(&payload); err != nil {
						t.Fatalf("%s: %v", label, err)
					}
					if err := checkOpenAPIPayload(root.Components.Schemas, schema, payload); err != nil {
						t.Errorf("%s %s body: %v", label, status, err)
					}
					for name, raw := range declaredHeaders {
						value := rec.Header().Get(name)
						headerSchema := raw.(map[string]any)["schema"].(map[string]any)
						if err := checkOpenAPIPayload(root.Components.Schemas, headerSchema, json.Number(value)); value == "" || err != nil {
							t.Errorf("%s %s header %s=%q: %v", label, status, name, value, err)
						}
					}
				}
			}
		})
	}
}
