package http_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	apihttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/maintenance"
)

func TestWebClient(t *testing.T) {
	client := fstest.MapFS{
		"index.html":    {Data: []byte("<!doctype html><title>Party2</title>")},
		"assets/app.js": {Data: []byte("export {};")},
	}
	maint := &stubMaintenanceService{status: maintenance.Status{Enabled: true}}
	serve := func(t *testing.T, h *apihttp.Handler, path string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		h.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	h := newTestHandler(t, &stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{},
		apihttp.WithWebClient(client), apihttp.WithMaintenance(maint))

	for _, tc := range []struct{ path, contentType, csp string }{
		{"/", "text/html", "frame-ancestors 'none'"},
		{"/assets/app.js", "javascript", "default-src 'none'"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := serve(t, h, tc.path)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 during maintenance: %s", rec.Code, rec.Body)
			}
			if got := rec.Header().Get("Content-Type"); !strings.Contains(got, tc.contentType) {
				t.Errorf("Content-Type = %q, want %s", got, tc.contentType)
			}
			for header, want := range map[string]string{
				"Content-Security-Policy": tc.csp,
				"X-Frame-Options":         "DENY",
				"X-Content-Type-Options":  "nosniff",
				"Cache-Control":           "no-cache",
			} {
				if got := rec.Header().Get(header); got != want {
					t.Errorf("%s = %q, want %q", header, got, want)
				}
			}
		})
	}

	for _, path := range []string{"/assets/missing.js", "/index.html", "/assets/"} {
		if rec := serve(t, h, path); rec.Code == http.StatusOK {
			t.Errorf("GET %s = 200, want no client file", path)
		}
	}

	if rec := serve(t, h, "/api/v1/presence"); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("maintenance still guards the API: status = %d, want 503", rec.Code)
	}

	for _, tc := range []struct {
		name string
		opts []apihttp.Option
	}{
		{"nil webClient", nil},
		{"missing index.html", []apihttp.Option{apihttp.WithWebClient(fstest.MapFS{})}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			unbuilt := newTestHandler(t, &stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{}, tc.opts...)
			rec := serve(t, unbuilt, "/")
			if rec.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404", rec.Code)
			}
			if got := rec.Header().Get("Content-Security-Policy"); got != "default-src 'none'" {
				t.Errorf("Content-Security-Policy = %q, want %q", got, "default-src 'none'")
			}
		})
	}
}
