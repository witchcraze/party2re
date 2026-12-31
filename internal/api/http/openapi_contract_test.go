package http_test

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	gamehttp "github.com/witchcraze/party2re/internal/api/http"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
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
		"POST /api/v1/characters/{id}/actions": "covered by the shared Gateway request helpers",
		"GET /share/characters/{id}":           "HTML, covered by TestCharacterShareCard",
		"GET /share/homes/{id}":                "HTML, covered by TestHomeShareCard",
		"GET /share/preview.png":               "PNG, covered by TestCharacterShareCard",
		"GET /":                                "browser client, covered by TestWebClient",
		"GET /assets/{file}":                   "browser client, covered by TestWebClient",
		"GET /assets/images/{id}":              "images, covered by TestAssetImages",
		"GET /api/v1/characters/{id}/context":  "covered by the shared Gateway request helpers",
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
		{"GET /api/v1/asset-images", "", "", "", 200},
		{"GET /api/v1/asset-packs", "", "", "", 200},
		{"GET /api/v1/presence", "", "", "", 200},
		{"GET /api/v1/registration", "", "", "", 200},
		{"GET /challenges/hall-of-fame", "", "", "", 200},
		{"GET /challenges/hall-of-fame/{tier_id}", "/challenges/hall-of-fame/0", "", "", 200},
		{"GET /challenges/tiers", "", "", "", 200},
		{"GET /characters/{id}", "", "player", "", 200},
		{"GET /characters/{id}/monster-book", "", "", "", 200},
		{"GET /characters/{id}/profile", "", "", "", 200},
		{"GET /characters/{id}/trajectory", "", "", "", 200},
		{"GET /contest/legends", "", "", "", 200},
		{"GET /contest/past", "", "", "", 200},
		{"POST /contest/settle", "", "admin", `{"force":false}`, 200},
		{"POST /contest/settle", "", "admin", `{"force":true}`, 202},
		{"GET /contest/venue", "", "", "", 200},
		{"GET /guilds", "", "", "", 200},
		{"GET /health", "", "", "", 200},
		{"GET /homes/{id}", "", "", "", 200},
		{"GET /homes/{id}", "/homes/c1?visitor_id=c1", "", "", 200},
		{"GET /homes/{id}", "/homes/char-not-found", "", "", 404},
		{"GET /legends", "", "", "", 200},
		{"GET /legends/{category}", "/legends/comp_job", "", "", 200},
		{"GET /maintenance", "", "", "", 200},
		{"GET /news", "", "", "", 200},
		{"POST /news", "", "admin", `{"category":"announcement","title":"Update","content":"Update notes"}`, 201},
		{"GET /news/{id}", "/news/news-1", "", "", 200},
		{"GET /openapi.json", "", "", "", 200},
		{"GET /player/token", "", "player", "", 200},
		{"DELETE /player/token", "", "player", "", 204},
		{"DELETE /player/token", "", "pat", "", 403},
		{"POST /players", "", "", `{"username":"alice","password":"some-long-secret","job_id":"job-01","gender":"m"}`, 201},
		{"DELETE /players/me", "", "player", `{"password":"test-password"}`, 200},
		{"GET /players/me/character", "", "player", "", 200},
		{"DELETE /players/{id}", "/players/p1", "player", `{"password":"test-password"}`, 200},
		{"GET /rankings/job-popularity", "", "", "", 200},
		{"GET /rankings/player-list", "", "", "", 200},
		{"POST /rankings/refresh", "", "admin", "", 200},
		{"GET /rankings/weekly-job-change", "", "", "", 200},
		{"GET /rankings/{type}", "/rankings/pvp_victory", "", "", 200},
		{"GET /screenshots", "", "", "", 200},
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
			case "pat":
				req.Header.Set("Authorization", "Bearer "+coreplayer.APITokenPrefix+"contract")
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
				if extra := schema["additionalProperties"]; schema["properties"] != nil && (extra == nil || extra == false) {
					const undocumented = "_undocumented_response_field"
					obj[undocumented] = true
					if err := checkOpenAPIPayload(root.Components.Schemas, schema, obj); err == nil || !strings.Contains(err.Error(), "undocumented property "+undocumented) {
						t.Errorf("expected the contract to reject an undocumented response property, got %v", err)
					}
					delete(obj, undocumented)
				}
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
		{"CharacterResponse", "stats", `{"agility":1,"attack":1,"defense":1,"hp":1,"max_hp":1,"max_mp":1,"mp":1,"undocumented":true}`, false},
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

type allowAllLimiter struct{}

func (allowAllLimiter) Allow(_ context.Context, _ string, limit int64, window time.Duration) (ratelimit.Result, error) {
	return ratelimit.Result{Allowed: true, Limit: limit, Remaining: limit - 1, ResetAfter: window}, nil
}

var rateLimitHeaderNames = []string{
	"X-RateLimit-Limit",
	"X-RateLimit-Remaining",
	"X-RateLimit-Reset",
}

func resolveOpenAPIResponse(responses map[string]map[string]any, raw map[string]any) (map[string]any, error) {
	ref, ok := raw["$ref"].(string)
	if !ok {
		return raw, nil
	}
	name := strings.TrimPrefix(ref, "#/components/responses/")
	if name == ref {
		return nil, fmt.Errorf("unexpected response $ref %q", ref)
	}
	target, ok := responses[name]
	if !ok {
		return nil, fmt.Errorf("unresolved response $ref %q", ref)
	}
	return target, nil
}

func resolveOpenAPIHeader(headers map[string]map[string]any, raw any) (map[string]any, error) {
	hdr, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("header entry is %T, want object", raw)
	}
	if ref, ok := hdr["$ref"].(string); ok {
		name := strings.TrimPrefix(ref, "#/components/headers/")
		if name == ref {
			return nil, fmt.Errorf("unexpected header $ref %q", ref)
		}
		target, ok := headers[name]
		if !ok {
			return nil, fmt.Errorf("unresolved header $ref %q", ref)
		}
		return target, nil
	}
	return hdr, nil
}

func resolveOpenAPIHeaderSchema(headers map[string]map[string]any, responses map[string]map[string]any, header map[string]any) (map[string]any, error) {
	schema, ok := header["schema"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("header missing schema")
	}
	ref, ok := schema["$ref"].(string)
	if !ok {
		return schema, nil
	}
	if name, ok := strings.CutPrefix(ref, "#/components/headers/"); ok {
		hdrName, suffix, hasSuffix := strings.Cut(name, "/")
		if !hasSuffix || suffix != "schema" {
			return nil, fmt.Errorf("unexpected header schema $ref %q", ref)
		}
		target, ok := headers[hdrName]
		if !ok {
			return nil, fmt.Errorf("unresolved header schema $ref %q", ref)
		}
		resolved, ok := target["schema"].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("target header %q missing schema", hdrName)
		}
		return resolved, nil
	}
	if rest, ok := strings.CutPrefix(ref, "#/components/responses/"); ok {
		parts := strings.Split(rest, "/")
		if len(parts) != 4 || parts[1] != "headers" || parts[3] != "schema" {
			return nil, fmt.Errorf("unexpected response header schema $ref %q", ref)
		}
		resp, ok := responses[parts[0]]
		if !ok {
			return nil, fmt.Errorf("unresolved response %q in %q", parts[0], ref)
		}
		respHeaders, _ := resp["headers"].(map[string]any)
		hdr, ok := respHeaders[parts[2]].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("unresolved header %q in %q", parts[2], ref)
		}
		return resolveOpenAPIHeaderSchema(headers, responses, hdr)
	}
	return nil, fmt.Errorf("unsupported header schema $ref %q", ref)
}

func checkAdmittedRateLimitHeaders(
	headers map[string]map[string]any,
	responses map[string]map[string]any,
	schemas map[string]any,
	opResponses map[string]map[string]any,
	emitted http.Header,
) error {
	for status, rawResp := range opResponses {
		if rawResp["$ref"] == "#/components/responses/RateLimitExceeded" {
			continue
		}
		resp, err := resolveOpenAPIResponse(responses, rawResp)
		if err != nil {
			return fmt.Errorf("status %s: %w", status, err)
		}
		respHeaders, _ := resp["headers"].(map[string]any)
		for _, name := range rateLimitHeaderNames {
			val := emitted.Get(name)
			if val == "" {
				continue
			}
			entry, ok := respHeaders[name].(map[string]any)
			if !ok {
				return fmt.Errorf("status %s emitted %s without declaration", status, name)
			}
			wantRef := "#/components/headers/" + name
			if entry["$ref"] != wantRef || len(entry) != 1 {
				return fmt.Errorf("status %s header %s must reference %s, got %v", status, name, wantRef, entry)
			}
			shared, err := resolveOpenAPIHeader(headers, entry)
			if err != nil {
				return fmt.Errorf("status %s header %s: %w", status, name, err)
			}
			if shared["required"] == true {
				return fmt.Errorf("status %s shared header %s must be optional", status, name)
			}
			hdrSchema, err := resolveOpenAPIHeaderSchema(headers, responses, shared)
			if err != nil {
				return fmt.Errorf("status %s header %s: %w", status, name, err)
			}
			if err := checkOpenAPIPayload(schemas, hdrSchema, json.Number(val)); err != nil {
				return fmt.Errorf("status %s header %s=%q: %w", status, name, val, err)
			}
		}
	}
	return nil
}

// TestOpenAPIMiddlewareResponses derives each operation's 429/503 and rate-limit header declarations from middleware behavior.
// serveMiddleware observes what the middleware answers or adds; a request it
// admits may panic in a handler, whose services the test leaves out.
func serveMiddleware(router http.Handler, rec *httptest.ResponseRecorder, req *http.Request) {
	defer func() { _ = recover() }()
	router.ServeHTTP(rec, req)
}

func TestOpenAPIMiddlewareResponses(t *testing.T) {
	var root struct {
		Paths      map[string]map[string]struct{ Responses map[string]map[string]any }
		Components struct {
			Schemas   map[string]any
			Headers   map[string]map[string]any
			Responses map[string]map[string]any
		}
	}
	decoder := json.NewDecoder(strings.NewReader(string(gamehttp.OpenAPISpec())))
	decoder.UseNumber()
	if err := decoder.Decode(&root); err != nil {
		t.Fatal(err)
	}
	pathParam := regexp.MustCompile(`\{[^}]+\}`)

	for _, name := range rateLimitHeaderNames {
		hdr, ok := root.Components.Headers[name]
		if !ok {
			t.Fatalf("components.headers missing %s", name)
		}
		if hdr["required"] != false {
			t.Errorf("components.headers.%s must declare required: false", name)
		}
		if _, ok := hdr["schema"].(map[string]any); !ok {
			t.Errorf("components.headers.%s missing schema", name)
		}
	}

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
			status: maintenance.Status{Enabled: true},
		})},
	} {
		t.Run(tc.response, func(t *testing.T) {
			h, err := gamehttp.NewTestHandler(&stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{}, tc.option)
			if err != nil {
				t.Fatal(err)
			}
			router := h.Router()
			shared := root.Components.Responses[tc.response]
			status := strconv.Itoa(tc.status)
			declaredHeaders, _ := shared["headers"].(map[string]any)
			for _, name := range tc.headers {
				header, _ := declaredHeaders[name].(map[string]any)
				if header["required"] != true {
					t.Errorf("%s must declare required header %s", tc.response, name)
				}
				if tc.response == "RateLimitExceeded" && strings.HasPrefix(name, "X-RateLimit-") {
					schema, _ := header["schema"].(map[string]any)
					wantSchemaRef := "#/components/headers/" + name + "/schema"
					if schema["$ref"] != wantSchemaRef {
						t.Errorf("%s header %s schema $ref = %v, want %s", tc.response, name, schema["$ref"], wantSchemaRef)
					}
				}
			}
			if tc.response == "ServiceUnavailable" {
				for _, name := range rateLimitHeaderNames {
					entry, _ := declaredHeaders[name].(map[string]any)
					if entry["$ref"] != "#/components/headers/"+name {
						t.Errorf("ServiceUnavailable header %s must reference #/components/headers/%s, got %v", name, name, entry)
					}
				}
			}
			for path, operations := range root.Paths {
				for method, operation := range operations {
					label := strings.ToUpper(method) + " " + path
					req := httptest.NewRequest(strings.ToUpper(method), pathParam.ReplaceAllString(path, "x"), nil)
					req.Header.Set("Authorization", "Bearer contract-session")
					rec := httptest.NewRecorder()
					serveMiddleware(router, rec, req)

					declared, ok := operation.Responses[status]
					if (rec.Code == tc.status) != ok {
						t.Errorf("%s: middleware returned %d, OpenAPI declares %s: %t", label, rec.Code, status, ok)
						continue
					}
					if !ok {
						continue
					}
					response := shared
					if tc.status == http.StatusTooManyRequests && label == "POST /api/v1/characters/{id}/actions" {
						// Action throttling shares 429 with middleware, but has a rejection body and optional middleware headers.
						response = declared
						headers, _ := declared["headers"].(map[string]any)
						retryHeader, _ := headers["Retry-After"].(map[string]any)
						retrySchema, _ := retryHeader["schema"].(map[string]any)
						if retryHeader["required"] == true || retrySchema["$ref"] != "#/components/responses/RateLimitExceeded/headers/Retry-After/schema" {
							t.Errorf("%s must declare optional middleware header Retry-After", label)
						}
						for _, name := range rateLimitHeaderNames {
							entry, _ := headers[name].(map[string]any)
							if entry["$ref"] != "#/components/headers/"+name {
								t.Errorf("%s must declare optional middleware header %s via $ref", label, name)
							}
						}
					} else if declared["$ref"] != "#/components/responses/"+tc.response {
						t.Errorf("%s %s: reference #/components/responses/%s, got %v", label, status, tc.response, declared)
						continue
					}
					schema := response["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
					var payload any
					body := json.NewDecoder(rec.Body)
					body.UseNumber()
					if err := body.Decode(&payload); err != nil {
						t.Fatalf("%s: %v", label, err)
					}
					if err := checkOpenAPIPayload(root.Components.Schemas, schema, payload); err != nil {
						t.Errorf("%s %s body: %v", label, status, err)
					}
					respHeaders, _ := response["headers"].(map[string]any)
					for name, raw := range respHeaders {
						hdr, err := resolveOpenAPIHeader(root.Components.Headers, raw)
						if err != nil {
							t.Errorf("%s %s header %s: %v", label, status, name, err)
							continue
						}
						value := rec.Header().Get(name)
						if value == "" {
							if hdr["required"] == true {
								t.Errorf("%s %s missing required header %s", label, status, name)
							}
							continue
						}
						headerSchema, err := resolveOpenAPIHeaderSchema(root.Components.Headers, root.Components.Responses, hdr)
						if err != nil {
							t.Errorf("%s %s header %s: %v", label, status, name, err)
							continue
						}
						if err := checkOpenAPIPayload(root.Components.Schemas, headerSchema, json.Number(value)); err != nil {
							t.Errorf("%s %s header %s=%q: %v", label, status, name, value, err)
						}
					}
				}
			}
		})
	}

	t.Run("AdmittedRateLimitHeaders", func(t *testing.T) {
		rateCfg := gamehttp.RateLimitConfig{
			PublicLimit: 10, PublicWindow: time.Minute, GeneralLimit: 60, GeneralWindow: time.Minute,
		}
		players := &stubPlayerService{
			registerFn: func(context.Context, string, string, corecharacter.CreationOptions) (coreplayer.Player, error) {
				return coreplayer.Player{}, nil
			},
			logoutFn:       func(context.Context, string) error { return nil },
			authenticateFn: alwaysAuthPlayer(coreplayer.Player{ID: "p1", Username: "alice"}),
		}
		h, err := gamehttp.NewTestHandler(players, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{},
			gamehttp.WithRateLimiter(allowAllLimiter{}, rateCfg),
		)
		if err != nil {
			t.Fatal(err)
		}
		router := h.Router()
		for path, operations := range root.Paths {
			if path == "/assets/images/{id}" {
				continue // not limited
			}
			for method, operation := range operations {
				label := strings.ToUpper(method) + " " + path
				req := httptest.NewRequest(strings.ToUpper(method), pathParam.ReplaceAllString(path, "x"), nil)
				req.Header.Set("Authorization", "Bearer contract-session")
				rec := httptest.NewRecorder()
				serveMiddleware(router, rec, req)

				if rec.Code == http.StatusTooManyRequests {
					t.Fatalf("%s unexpectedly returned 429 under allowAllLimiter", label)
				}
				for _, name := range rateLimitHeaderNames {
					if rec.Header().Get(name) == "" {
						t.Fatalf("%s did not emit %s on admitted request", label, name)
					}
				}
				if err := checkAdmittedRateLimitHeaders(root.Components.Headers, root.Components.Responses, root.Components.Schemas, operation.Responses, rec.Header()); err != nil {
					t.Errorf("%s: %v", label, err)
				}
			}
		}

		// Rate-limited maintenance 503 also emits X-RateLimit-* alongside Retry-After.
		mh, err := gamehttp.NewTestHandler(&stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{},
			gamehttp.WithRateLimiter(allowAllLimiter{}, rateCfg),
			gamehttp.WithMaintenance(&stubMaintenanceService{status: maintenance.Status{Enabled: true}}),
		)
		if err != nil {
			t.Fatal(err)
		}
		mRouter := mh.Router()
		svcHeaders, _ := root.Components.Responses["ServiceUnavailable"]["headers"].(map[string]any)
		for path, operations := range root.Paths {
			if path == "/assets/images/{id}" {
				continue // not limited
			}
			for method, operation := range operations {
				if _, ok := operation.Responses["503"]; !ok {
					continue
				}
				label := strings.ToUpper(method) + " " + path
				req := httptest.NewRequest(strings.ToUpper(method), pathParam.ReplaceAllString(path, "x"), nil)
				req.Header.Set("Authorization", "Bearer contract-session")
				rec := httptest.NewRecorder()
				mRouter.ServeHTTP(rec, req)

				if rec.Code != http.StatusServiceUnavailable {
					t.Errorf("%s: got status %d, want 503", label, rec.Code)
					continue
				}
				for _, name := range append([]string{"Retry-After"}, rateLimitHeaderNames...) {
					val := rec.Header().Get(name)
					if val == "" {
						t.Errorf("%s 503 missing header %s", label, name)
						continue
					}
					hdr, err := resolveOpenAPIHeader(root.Components.Headers, svcHeaders[name])
					if err != nil {
						t.Errorf("%s 503 header %s: %v", label, name, err)
						continue
					}
					hdrSchema, err := resolveOpenAPIHeaderSchema(root.Components.Headers, root.Components.Responses, hdr)
					if err != nil {
						t.Errorf("%s 503 header %s: %v", label, name, err)
						continue
					}
					if err := checkOpenAPIPayload(root.Components.Schemas, hdrSchema, json.Number(val)); err != nil {
						t.Errorf("%s 503 header %s=%q: %v", label, name, val, err)
					}
				}
			}
		}

		// Negative self-checks: undeclared headers and per-response copies must fail.
		emitted := http.Header{
			"X-Ratelimit-Limit":     []string{"60"},
			"X-Ratelimit-Remaining": []string{"59"},
			"X-Ratelimit-Reset":     []string{"60"},
		}
		missingDecl := map[string]map[string]any{
			"200": {"description": "OK"},
		}
		if err := checkAdmittedRateLimitHeaders(root.Components.Headers, root.Components.Responses, root.Components.Schemas, missingDecl, emitted); err == nil {
			t.Error("expected missing header declaration to fail")
		}
		inlineCopy := map[string]map[string]any{
			"200": {
				"description": "OK",
				"headers": map[string]any{
					"X-RateLimit-Limit":     map[string]any{"required": false, "schema": map[string]any{"type": "integer", "minimum": json.Number("1")}},
					"X-RateLimit-Remaining": map[string]any{"$ref": "#/components/headers/X-RateLimit-Remaining"},
					"X-RateLimit-Reset":     map[string]any{"$ref": "#/components/headers/X-RateLimit-Reset"},
				},
			},
		}
		if err := checkAdmittedRateLimitHeaders(root.Components.Headers, root.Components.Responses, root.Components.Schemas, inlineCopy, emitted); err == nil {
			t.Error("expected inline header copy instead of shared $ref to fail")
		}
	})
}
