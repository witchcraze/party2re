package http_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	apihttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/assets"
	"github.com/witchcraze/party2re/internal/maintenance"
	"github.com/witchcraze/party2re/internal/ratelimit"
)

func drawing(fill string) string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 8 8"><path fill="` + fill + `" d="M0 0h8v8z"/></svg>`
}

// writePack makes a pack in dir with one drawing for each ID.
func writePack(t *testing.T, dir string, fills map[string]string) string {
	t.Helper()
	var images []string
	for id, fill := range fills {
		if err := os.WriteFile(filepath.Join(dir, id+".svg"), []byte(drawing(fill)), 0600); err != nil {
			t.Fatal(err)
		}
		images = append(images, fmt.Sprintf(`%q:{"file":"%s.svg","unit":"all"}`, id, id))
	}
	pack := `{"format":1,"id":"test","name":"Test","version":"1","units":{"all":{"methods":["draw"],"tools":["pen"],"models":[],"creator":"A","date":"2026-01-01",
		"license":"LicenseRef-A","license_text":"All terms.","credits":["By A"],"sources":[],"record":"https://example.org/a"}},"images":{` + strings.Join(images, ",") + `}}`
	if err := os.WriteFile(filepath.Join(dir, "pack.json"), []byte(pack), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestAssetImages(t *testing.T) {
	// A server under maintenance to a client over its limit, as one screen asks for many images.
	server := func(dirs ...string) func(method, path, etag string) *httptest.ResponseRecorder {
		t.Helper()
		library, err := assets.Open(dirs)
		if err != nil {
			t.Fatal(err)
		}
		limiter := &stubRateLimiter{allowFn: func(context.Context, string, int64, time.Duration) (ratelimit.Result, error) {
			return ratelimit.Result{}, nil
		}}
		router := newTestHandler(t, &stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{},
			apihttp.WithAssets(library), apihttp.WithRateLimiter(limiter),
			apihttp.WithMaintenance(&stubMaintenanceService{status: maintenance.Status{Enabled: true}})).Router()
		return func(method, path, etag string) *httptest.ResponseRecorder {
			req := httptest.NewRequest(method, path, nil)
			if etag != "" {
				req.Header.Set("If-None-Match", etag)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			return rec
		}
	}
	first := writePack(t, t.TempDir(), map[string]string{"chr_012": "red"})
	second := writePack(t, t.TempDir(), map[string]string{"chr_012": "blue", "chr_013": "blue"})
	const farm, one, other = "/assets/images/bg_farm", "/assets/images/chr_012", "/assets/images/chr_013"

	serve := server(first, second)
	get := func(path, etag string) *httptest.ResponseRecorder { return serve(http.MethodGet, path, etag) }
	if rec := serve(http.MethodPost, one, ""); rec.Code != http.StatusTooManyRequests {
		t.Errorf("POST = %d, want 429", rec.Code)
	}
	for path, want := range map[string]string{one: drawing("red"), other: drawing("blue"), farm: "<svg"} {
		rec := get(path, "")
		if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), want) {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
		for header, want := range map[string]string{
			"Content-Type": "image/svg+xml", "Cache-Control": "no-cache", "X-Content-Type-Options": "nosniff",
			"Content-Security-Policy": "default-src 'none'", // no script runs in an image opened by itself
		} {
			if got := rec.Header().Get(header); got != want {
				t.Errorf("%s: %s = %q, want %q", path, header, got, want)
			}
		}
	}
	for _, path := range []string{"/assets/images/chr_999", "/assets/images/pack.json", "/assets/images/..%2fpack.json", "/assets/images/chr_012.svg", "/assets/images/"} {
		if rec := get(path, ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", path, rec.Code)
		}
	}

	versions := func() map[string]assets.Listing {
		t.Helper()
		library, err := assets.Open([]string{first, second})
		if err != nil {
			t.Fatal(err)
		}
		listings, _ := library.Listings("")
		return listings
	}
	listed := versions()
	version := listed["chr_012"].Version
	for query, cache := range map[string]string{"?v=" + version: "public, max-age=31536000, immutable", "?v=old": "no-cache", "?v=": "no-cache"} {
		if rec := get(one+query, ""); rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != cache {
			t.Errorf("%s: %d %q, want %q", query, rec.Code, rec.Header().Get("Cache-Control"), cache)
		}
	}

	oneTag, otherTag := get(one, "").Header().Get("ETag"), get(other, "").Header().Get("ETag")
	if rec := get(one, oneTag); oneTag == "" || rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Errorf("unchanged image: %d with ETag %q", rec.Code, oneTag)
	}
	writePack(t, first, map[string]string{"chr_012": "green"})
	serve = server(first, second)
	if rec := get(one, oneTag); rec.Code != http.StatusOK || rec.Body.String() != drawing("green") {
		t.Errorf("replaced image: %d %s", rec.Code, rec.Body)
	}
	// Only the picture that changed gets another version.
	relisted := versions()
	if relisted["chr_012"].Version == version || relisted["chr_013"] != listed["chr_013"] {
		t.Errorf("versions after the change: %+v", relisted["chr_012"])
	}
	if rec := get(other, otherTag); rec.Code != http.StatusNotModified {
		t.Errorf("image kept across a restart: %d, want 304", rec.Code)
	}
	if rec := server()(http.MethodGet, one, oneTag); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "green") {
		t.Errorf("without packs: %d %s, want the fallback", rec.Code, rec.Body)
	}
}

func TestAssetImageList(t *testing.T) {
	router := newTestHandler(t, &stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{}).Router()
	get := func(etag string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/asset-images", nil)
		req.Header.Set("If-None-Match", etag)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	rec := get("")
	var listed struct{ Images map[string]assets.Listing }
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil || rec.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("list: %d %v %q", rec.Code, err, rec.Header().Get("Cache-Control"))
	}
	if slime := listed.Images["mon_002"]; slime.Display != "small" || slime.BossDisplay != "large" || slime.Version == "" {
		t.Errorf("mon_002 = %+v", slime)
	}
	if again := get(rec.Header().Get("ETag")); again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Errorf("unchanged list: %d", again.Code)
	}
}

// The top page changes with the hour, and an image of a named pack never comes from another one's cached address.
func TestAssetHours(t *testing.T) {
	day := writePack(t, t.TempDir(), map[string]string{"chr_012": "white"})
	night := writePack(t, t.TempDir(), map[string]string{"chr_012": "black"})
	body, err := os.ReadFile(filepath.Join(night, "pack.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(night, "pack.json"), []byte(strings.Replace(string(body), `"id":"test"`, `"id":"night"`, 1)), 0600); err != nil {
		t.Fatal(err)
	}
	get := func(path string, hours ...assets.Hour) *httptest.ResponseRecorder {
		t.Helper()
		library, err := assets.Open([]string{day, night}, hours...)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		newTestHandler(t, &stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{},
			apihttp.WithAssets(library)).Router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	version := func(pack string) string {
		return strings.Trim(get("/assets/images/chr_012?pack="+pack).Header().Get("ETag"), `"`)[:12]
	}
	for query, want := range map[string]struct{ fill, cache string }{
		"":                                  {"white", "no-cache"},
		"?pack=test":                        {"white", "no-cache"},
		"?pack=night":                       {"black", "no-cache"},
		"?pack=night&v=" + version("night"): {"black", "public, max-age=31536000, immutable"},
		"?pack=night&v=" + version("test"):  {"black", "no-cache"},
	} {
		if rec := get("/assets/images/chr_012" + query); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want.fill) || rec.Header().Get("Cache-Control") != want.cache {
			t.Errorf("%q: %d %q %s, want %+v", query, rec.Code, rec.Header().Get("Cache-Control"), rec.Body, want)
		}
	}
	if rec := get("/assets/images/chr_012?pack=dawn"); rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "night") {
		t.Errorf("a pack not in use: %d %s, want 404 without the others' names", rec.Code, rec.Body)
	}
	const list = "/api/v1/asset-images"
	if !strings.Contains(get(list+"?pack=night").Body.String(), version("night")) || strings.Contains(get(list).Body.String(), version("night")) {
		t.Errorf("a pack's list does not hold its own versions")
	}
	if rec := get(list + "?pack=dawn"); rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "night") {
		t.Errorf("the list of a pack not in use: %d %s", rec.Code, rec.Body)
	}
	if body := get(list).Body.String(); strings.Contains(body, "hours") {
		t.Errorf("without hours the list names some")
	}
	if body := get(list, assets.Hour{From: 19, Pack: "night"}).Body.String(); !strings.Contains(body, `"hours":[{"from":19,"pack":"night"}]`) {
		t.Errorf("the list does not name the hours")
	}
}
