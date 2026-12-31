package http_test

import (
	"context"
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

	oneTag, otherTag := get(one, "").Header().Get("ETag"), get(other, "").Header().Get("ETag")
	if rec := get(one, oneTag); oneTag == "" || rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Errorf("unchanged image: %d with ETag %q", rec.Code, oneTag)
	}
	writePack(t, first, map[string]string{"chr_012": "green"})
	serve = server(first, second)
	if rec := get(one, oneTag); rec.Code != http.StatusOK || rec.Body.String() != drawing("green") {
		t.Errorf("replaced image: %d %s", rec.Code, rec.Body)
	}
	if rec := get(other, otherTag); rec.Code != http.StatusNotModified {
		t.Errorf("image kept across a restart: %d, want 304", rec.Code)
	}
	if rec := server()(http.MethodGet, one, oneTag); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "green") {
		t.Errorf("without packs: %d %s, want the fallback", rec.Code, rec.Body)
	}
}
