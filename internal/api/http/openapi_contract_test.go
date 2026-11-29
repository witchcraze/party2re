package http_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	gamehttp "github.com/witchcraze/party2re/internal/api/http"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/ratelimit"
)

func TestOpenAPIResponsesMatchHandlers(t *testing.T) {
	var root map[string]any
	decoder := json.NewDecoder(strings.NewReader(string(gamehttp.OpenAPISpec())))
	decoder.UseNumber()
	if err := decoder.Decode(&root); err != nil {
		t.Fatal(err)
	}
	schemas := root["components"].(map[string]any)["schemas"].(map[string]any)
	paths := root["paths"].(map[string]any)
	char := corecharacter.Character{ID: "c1", PlayerID: "p1", Name: "Hero", Level: 10}
	h, err := gamehttp.NewHandler(
		&stubPlayerService{authenticateFn: alwaysAuthPlayer(coreplayer.Player{ID: "p1"})},
		&stubCharacterService{getFn: func(context.Context, string) (corecharacter.Character, error) { return char, nil }},
		&stubAdventureService{}, &stubShopService{},
		gamehttp.WithBank(&stubBankService{}),
		gamehttp.WithDepot(&stubDepotService{}), gamehttp.WithBlacksmith(&stubBlacksmithService{}),
		gamehttp.WithPvP(&stubColosseumPvPService{}), gamehttp.WithGvG(&stubGvGService{}),
		gamehttp.WithHome(&mockHomeService{}),
	)
	if err != nil {
		t.Fatal(err)
	}
	router := h.Router()
	for _, tc := range []struct {
		method, path, body, token string
		status                    int
	}{
		{"GET", "/health", "", "", 200},
		{"GET", "/pvp/rooms", "", "", 200},
		{"GET", "/pvp/rooms/{room_id}", "", "", 200},
		{"GET", "/gvg/rooms", "", "", 200},
		{"GET", "/gvg/rooms/{room_id}", "", "", 200},
		{"GET", "/gvg/leaderboard", "", "", 200},
		{"GET", "/homes/{id}", "", "", 200},
	} {
		t.Run(tc.method+" "+tc.path+"/"+strconv.Itoa(tc.status), func(t *testing.T) {
			url := strings.NewReplacer("{id}", "c1", "{town_id}", "town1", "{room_id}", "room-1").Replace(tc.path)
			if strings.HasPrefix(url, "/gvg/") {
				url = strings.ReplaceAll(url, "room-1", "gvg-room-1")
			}
			req := httptest.NewRequest(tc.method, url, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
			}
			op := paths[tc.path].(map[string]any)[strings.ToLower(tc.method)].(map[string]any)
			response := op["responses"].(map[string]any)[strconv.Itoa(rec.Code)].(map[string]any)
			if ref, ok := response["$ref"].(string); ok {
				response = root["components"].(map[string]any)["responses"].(map[string]any)[strings.TrimPrefix(ref, "#/components/responses/")].(map[string]any)
			}
			if tc.status == 204 {
				if rec.Body.Len() != 0 || response["content"] != nil {
					t.Fatal("204 must have no payload or content schema")
				}
				return
			}
			schema := response["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
			var payload any
			decoder := json.NewDecoder(rec.Body)
			decoder.UseNumber()
			if err := decoder.Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if err := checkOpenAPIPayload(schemas, schema, payload); err != nil {
				t.Fatal(err)
			}
			if ref, ok := schema["$ref"].(string); ok {
				schema = schemas[strings.TrimPrefix(ref, "#/components/schemas/")].(map[string]any)
			}
			if obj, ok := payload.(map[string]any); ok && schema["required"] != nil {
				key := schema["required"].([]any)[0].(string)
				delete(obj, key)
				if checkOpenAPIPayload(schemas, schema, obj) == nil {
					t.Fatal("schema accepted a missing required response property")
				}
			}
		})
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
