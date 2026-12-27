package http

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/maintenance"
)

// MaintenanceService defines the operations exposed by the maintenance domain for HTTP endpoints.
type MaintenanceService interface {
	GetStatus(ctx context.Context) (maintenance.Status, error)
	SetMaintenance(ctx context.Context, enabled bool, message string, estimatedEndTime *time.Time) (maintenance.Status, error)
}

// setMaintenanceRequest represents the payload for enabling/disabling maintenance mode.
type setMaintenanceRequest struct {
	Enabled          bool       `json:"enabled"`
	Message          string     `json:"message"`
	EstimatedEndTime *time.Time `json:"estimated_end_time,omitempty"`
}

// handleGetMaintenance returns the current public maintenance status.
func (h *Handler) handleGetMaintenance(w http.ResponseWriter, r *http.Request) {

	status, err := h.maintenance.GetStatus(r.Context())
	if err != nil {
		writeServerError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// handleAdminSetMaintenance configures the maintenance mode state (requires admin API key).
func (h *Handler) handleAdminSetMaintenance(w http.ResponseWriter, r *http.Request) {
	if !h.authenticateAdmin(w, r) {
		return
	}

	var req setMaintenanceRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	status, err := h.maintenance.SetMaintenance(r.Context(), req.Enabled, req.Message, req.EstimatedEndTime)
	if err != nil {
		if errors.Is(err, maintenance.ErrInvalidMessage) {
			writeAppError(w, http.StatusBadRequest, "MAINTENANCE_INVALID_MESSAGE", "Maintenance message is invalid or exceeds 500 characters.")
			return
		}
		writeServerError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusOK, status)
}

// isAdminRequest checks if the request includes valid administrator credentials without writing an error response.
func (h *Handler) isAdminRequest(r *http.Request) bool {
	if strings.TrimSpace(h.adminAPIKey) == "" {
		return false
	}

	providedKey := adminAPIKeyFromRequest(r)
	if providedKey == "" {
		return false
	}

	return subtle.ConstantTimeCompare([]byte(providedKey), []byte(h.adminAPIKey)) == 1
}

// isSystemPath reports the paths that skip the maintenance check and a failed quota check, so that the
// browser client can load and report either state. /maintenance still fails when the status is unreadable.
func isSystemPath(path string) bool {
	return path == "/health" || path == "/openapi.json" || path == "/maintenance" || path == "/" || strings.HasPrefix(path, "/assets/")
}

// maintenanceMiddleware responds with 503 Service Unavailable during active maintenance, except to system
// paths and authorized administrator requests. An unreadable status fails the request.
func (h *Handler) maintenanceMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.maintenance == nil || isSystemPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		st, err := h.maintenance.GetStatus(r.Context())
		if err != nil {
			writeServerError(w, http.StatusInternalServerError, err)
			return
		}
		if !st.Enabled || h.isAdminRequest(r) {
			next.ServeHTTP(w, r)
			return
		}

		msg := "The system is currently undergoing maintenance. Please try again later."
		if st.Message != "" {
			msg = st.Message
		}

		w.Header().Set("Retry-After", "300")
		writeJSON(w, http.StatusServiceUnavailable, maintenanceErrorResponse{
			Error: ErrorDetail{
				Code:    "MAINTENANCE_MODE",
				Message: msg,
			},
			EstimatedEndTime: st.EstimatedEndTime,
		})
	})
}

type maintenanceErrorResponse struct {
	Error            ErrorDetail `json:"error"`
	EstimatedEndTime *time.Time  `json:"estimated_end_time"`
}

// WithMaintenance configures the maintenance service for the Handler.
func WithMaintenance(maintenance MaintenanceService) Option {
	return func(h *Handler) {
		h.maintenance = maintenance
	}
}
