package http

import (
	"net/http"
)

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
