package http

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/witchcraze/party2re/internal/logging"
)

// failureWriter carries 5xx diagnostics from the response helpers to
// failureLogMiddleware, which knows the route.
type failureWriter struct {
	http.ResponseWriter
	status int
	cause  error
	action string
}

func recordFailure(w http.ResponseWriter, status int, cause error, action string) {
	if fw, ok := w.(*failureWriter); ok {
		fw.status, fw.cause, fw.action = status, cause, action
	}
}

// failureLogMiddleware logs the internal cause of a 5xx response once per request.
func (h *Handler) failureLogMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fw := &failureWriter{ResponseWriter: w}
		next.ServeHTTP(fw, r)
		if fw.cause != nil {
			attrs := []slog.Attr{slog.String("route", r.Pattern), slog.Int("status", fw.status)}
			if fw.action != "" {
				attrs = append(attrs, slog.String("action", fw.action))
			}
			h.logger.Error(r.Context(), "http.request", fw.cause, attrs...)
		}
	})
}

// ErrorDetail contains machine-readable error codes for client/agent branching
// alongside user-facing explanation messages.
type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	// unsaved marks a rejection that legacy ends through &error before write_user.
	unsaved bool
}

// StructuredErrorResponse defines the standardized envelope for API errors.
type StructuredErrorResponse struct {
	Error ErrorDetail `json:"error"`
}

// writeAppError encodes a StructuredErrorResponse into JSON and writes it to the response writer.
func writeAppError(w http.ResponseWriter, status int, code string, message string) {
	writeJSON(w, status, StructuredErrorResponse{
		Error: ErrorDetail{
			Code:    code,
			Message: message,
		},
	})
}

// WithLogger records the internal cause of each 5xx response.
func WithLogger(logger logging.Logger) Option {
	return func(h *Handler) {
		if logger != nil {
			h.logger = logger
		}
	}
}

type errorResponse struct {
	Error string `json:"error"`
}

func writeError(w http.ResponseWriter, status int, err error) {
	if status >= http.StatusInternalServerError {
		recordFailure(w, status, err, "")
		writeJSON(w, status, errorResponse{Error: "internal server error"})
		return
	}
	writeJSON(w, status, errorResponse{Error: err.Error()})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
