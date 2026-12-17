package http

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/witchcraze/party2re/internal/character"
)

// RegistrationPopulation reads the registered player count and limit (0 when unlimited).
type RegistrationPopulation interface {
	Population(ctx context.Context) (registered, limit int, err error)
}

// WithRegistration serves the entry page's capacity and retention notice. A zero
// retention means inactivity deletion is disabled.
func WithRegistration(population RegistrationPopulation, retention time.Duration) Option {
	return func(h *Handler) {
		h.population = population
		h.retention = retention
	}
}

type registrationResponse struct {
	RegisteredCount     int                  `json:"registered_count"`
	RegistrationLimit   *int                 `json:"registration_limit"`
	InactivityRetention *inactivityRetention `json:"inactivity_retention"`
}

type inactivityRetention struct {
	Days         int64 `json:"days"`
	BeginnerDays int64 `json:"beginner_days"`
}

// handleGetRegistration is the legacy top page's capacity and retention notice (index.cgi:24-26).
func (h *Handler) handleGetRegistration(w http.ResponseWriter, r *http.Request) {
	if h.population == nil {
		writeError(w, http.StatusNotImplemented, errors.New("registration population not configured"))
		return
	}
	registered, limit, err := h.population.Population(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	resp := registrationResponse{RegisteredCount: registered}
	if limit > 0 {
		resp.RegistrationLimit = &limit
	}
	if h.retention > 0 {
		const day = 24 * time.Hour
		resp.InactivityRetention = &inactivityRetention{Days: int64(h.retention / day), BeginnerDays: int64(character.BeginnerRetention / day)}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, resp)
}
