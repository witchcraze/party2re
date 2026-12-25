package http

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/runhost"
)

func TestRunBattleErrorClassesAtHTTPBoundary(t *testing.T) {
	t.Run("choice unavailable answers 422 without 5xx log", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			err  error
		}{
			{"ErrChoiceUnavailable", corebattle.ErrChoiceUnavailable},
			{"ErrNoBattleTarget", corebattle.ErrNoBattleTarget},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var logBuf bytes.Buffer
				f := newRunGatewayFixture(t)
				router := f.router(WithLogger(logging.NewJSON(&logBuf, slog.LevelInfo)))
				f.runs.err = fmt.Errorf("room rule: %w", tc.err)

				status, got := f.post(router, "run_operation", `{"run_id":"run","version":3,"command_id":"c1","operation":"attack"}`)
				if status != http.StatusUnprocessableEntity {
					t.Fatalf("status = %d, want 422; body = %v", status, got)
				}
				assertGatewayError(t, got, "RUN_OPERATION_UNAVAILABLE")
				if logBuf.Len() != 0 {
					t.Fatalf("unexpected 5xx log: %s", logBuf.String())
				}
			})
		}
	})

	for _, cause := range []error{corebattle.ErrInternal, runhost.ErrMissingDependency} {
		t.Run(cause.Error()+" on run_operation answers 500 EXECUTION_FAILED and logs cause", func(t *testing.T) {
			var logBuf bytes.Buffer
			f := newRunGatewayFixture(t)
			router := f.router(WithLogger(logging.NewJSON(&logBuf, slog.LevelInfo)))
			f.runs.err = cause

			status, got := f.post(router, "run_operation", `{"run_id":"run","version":3,"command_id":"c2","operation":"attack"}`)
			if status != http.StatusInternalServerError {
				t.Fatalf("status = %d, want 500; body = %v", status, got)
			}
			assertGatewayError(t, got, "EXECUTION_FAILED")
			var record map[string]any
			if err := json.Unmarshal(logBuf.Bytes(), &record); err != nil {
				t.Fatalf("expected single JSON log record, got %q: %v", logBuf.String(), err)
			}
			if record["status"] != float64(http.StatusInternalServerError) || record["action"] != "run_operation" || record["cause"] != cause.Error() {
				t.Fatalf("unexpected failure log: %v", record)
			}
		})
	}

	t.Run("internal error on ObserveRun answers 500 and logs cause", func(t *testing.T) {
		var logBuf bytes.Buffer
		f := newRunGatewayFixture(t)
		router := f.router(WithLogger(logging.NewJSON(&logBuf, slog.LevelInfo)))
		f.runs.observeErr = corebattle.ErrInternal

		req := httptest.NewRequest(http.MethodGet, "/api/v1/characters/hero/context", nil)
		req.Header.Set("Authorization", "Bearer session")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500; body = %s", rec.Code, rec.Body.String())
		}
		var record map[string]any
		if err := json.Unmarshal(logBuf.Bytes(), &record); err != nil {
			t.Fatalf("expected single JSON log record, got %q: %v", logBuf.String(), err)
		}
		if record["status"] != float64(http.StatusInternalServerError) || record["cause"] != corebattle.ErrInternal.Error() {
			t.Fatalf("unexpected failure log: %v", record)
		}
	})
}
