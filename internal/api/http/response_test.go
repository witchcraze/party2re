package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/logging"
)

func TestRejectionMessages(t *testing.T) {
	for _, tc := range []struct {
		reject        func(error) (int, ErrorDetail)
		err           error
		code, message string
	}{
		{casinoActionRejection, casino.ErrInvalidAmount, "CASINO_INVALID_INPUT", "amount must be positive"},
		{guildRejection, guild.ErrInvalidMark, "GUILD_INVALID_INPUT", "invalid guild mark"},
	} {
		status, detail := tc.reject(fmt.Errorf("private lookup: %w", tc.err))
		if status != http.StatusBadRequest || detail.Code != tc.code || detail.Message != tc.message {
			t.Errorf("rejection = %d %+v", status, detail)
		}
	}
}

func TestWriteAppError(t *testing.T) {
	t.Run("writes structured error with code and message", func(t *testing.T) {
		rec := httptest.NewRecorder()
		code := "INSUFFICIENT_FUNDS"
		msg := "所持金が不足しています。"

		writeAppError(rec, http.StatusUnprocessableEntity, code, msg)

		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected status %d, got %d", http.StatusUnprocessableEntity, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
			t.Fatalf("expected Content-Type application/json, got %q", ct)
		}

		var resp StructuredErrorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("failed to decode error response: %v", err)
		}

		if resp.Error.Code != code {
			t.Errorf("expected code %q, got %q", code, resp.Error.Code)
		}
		if resp.Error.Message != msg {
			t.Errorf("expected message %q, got %q", msg, resp.Error.Message)
		}
	})
}

func TestWriteServerErrorAndFailureLog(t *testing.T) {
	for _, tt := range []struct {
		status int
		code   string
		msg    string
		logged string
	}{
		{http.StatusBadRequest, "INVALID_REQUEST_BODY", "Invalid request.", ""},
		{http.StatusUnprocessableEntity, "INVALID_NAME", "Invalid request.", ""},
		{http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", "Internal server error.", "save '[REDACTED]': invalid"},
		{http.StatusServiceUnavailable, "INTERNAL_SERVER_ERROR", "Internal server error.", "save '[REDACTED]': invalid"},
	} {
		t.Run(http.StatusText(tt.status), func(t *testing.T) {
			var output bytes.Buffer
			h := &Handler{logger: logging.NewJSON(&output, slog.LevelInfo)}
			mux := http.NewServeMux()
			mux.HandleFunc("GET /things/{id}", func(w http.ResponseWriter, r *http.Request) {
				if tt.status >= http.StatusInternalServerError {
					writeServerError(w, tt.status, errors.New("save 'secret-value': invalid"))
				} else {
					writeAppError(w, tt.status, tt.code, tt.msg)
				}
			})
			rec := httptest.NewRecorder()
			h.failureLogMiddleware(mux).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/things/private-id?token=secret-value", nil))

			var resp StructuredErrorResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if rec.Code != tt.status || resp.Error.Code != tt.code || resp.Error.Message != tt.msg {
				t.Errorf("response = %d %+v, want %d %q %q", rec.Code, resp.Error, tt.status, tt.code, tt.msg)
			}
			if tt.logged == "" {
				if output.Len() != 0 {
					t.Errorf("unexpected log: %s", output.String())
				}
				return
			}
			var record map[string]any
			if err := json.Unmarshal(output.Bytes(), &record); err != nil { // also rejects a second record
				t.Fatalf("decode log %q: %v", output.String(), err)
			}
			if record["cause"] != tt.logged || record["route"] != "GET /things/{id}" || record["status"] != float64(tt.status) {
				t.Errorf("log = %v", record)
			}
			if strings.Contains(output.String(), "secret-value") || strings.Contains(output.String(), "private-id") {
				t.Errorf("log contains request or error values: %s", output.String())
			}
		})
	}
}

func TestWithLoggerIgnoresNil(t *testing.T) {
	h := &Handler{logger: logging.Nop()}
	WithLogger(nil)(h)
	if h.logger == nil {
		t.Fatal("nil logger replaced the default")
	}
}
