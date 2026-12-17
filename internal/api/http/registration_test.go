package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type fakePopulation struct {
	registered, limit int
	err               error
}

func (f fakePopulation) Population(context.Context) (int, int, error) {
	return f.registered, f.limit, f.err
}

func getRegistration(t *testing.T, opts ...Option) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	newGatewayFixture(t).router("rescue_request", timertest.NewMemoryService(), opts...).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/registration", nil))
	return w
}

func TestGetRegistration(t *testing.T) {
	for _, tc := range []struct {
		name       string
		population fakePopulation
		retention  time.Duration
		want       string
	}{
		{"deletion enabled", fakePopulation{registered: 12, limit: 999}, 30 * 24 * time.Hour,
			`{"registered_count":12,"registration_limit":999,"inactivity_retention":{"days":30,"beginner_days":7}}`},
		{"deletion disabled and unlimited", fakePopulation{registered: 3}, 0,
			`{"registered_count":3,"registration_limit":null,"inactivity_retention":null}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := getRegistration(t, WithRegistration(tc.population, tc.retention))
			if w.Code != http.StatusOK || w.Body.String() != tc.want+"\n" {
				t.Fatalf("%d %s, want %s", w.Code, w.Body, tc.want)
			}
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("registration is cacheable")
			}
		})
	}
	if w := getRegistration(t, WithRegistration(fakePopulation{err: errors.New("boom")}, 0)); w.Code != http.StatusInternalServerError {
		t.Fatalf("failed count: %d %s", w.Code, w.Body)
	}
	if w := getRegistration(t); w.Code != http.StatusNotImplemented {
		t.Fatalf("unconfigured service: %d", w.Code)
	}
}
