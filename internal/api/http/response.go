package http

import (
	"log/slog"
	"net/http"
)

// failureWriter carries the cause of a 5xx response from the response helpers to
// failureLogMiddleware, which knows the route.
type failureWriter struct {
	http.ResponseWriter
	status int
	cause  error
}

func recordFailure(w http.ResponseWriter, status int, cause error) {
	if fw, ok := w.(*failureWriter); ok {
		fw.status, fw.cause = status, cause
	}
}

// failureLogMiddleware logs the internal cause of a 5xx response once per request.
func (h *Handler) failureLogMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fw := &failureWriter{ResponseWriter: w}
		next.ServeHTTP(fw, r)
		if fw.cause != nil {
			h.logger.Error(r.Context(), "http.request", fw.cause, slog.String("route", r.Pattern), slog.Int("status", fw.status))
		}
	})
}

// ErrorDetail contains machine-readable error codes for client/agent branching
// alongside user-facing explanation messages.
type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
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
