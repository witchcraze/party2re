package chapel

import (
	"context"

	core_scheduling "github.com/witchcraze/party2re/internal/core/scheduling"
)

const (
	// ActionTypeChapelReset is the scheduled action type for resetting character blessings.
	ActionTypeChapelReset = "chapel_reset"
)

// ResetHandler implements scheduling.ActionHandler for residual chapel_reset actions.
// Under Issue #1163, daily midnight reset of blessings has been eliminated in favor
// of sleep-based lifecycle clearing. Any residual scheduled action dispatched here
// is handled as a no-op migration without clearing blessings or re-enqueuing.
type ResetHandler struct{}

// NewResetHandler creates a new ResetHandler.
func NewResetHandler() *ResetHandler {
	return &ResetHandler{}
}

// Handle executes residual scheduled actions safely without modifying blessings or re-enqueuing.
func (h *ResetHandler) Handle(ctx context.Context, action core_scheduling.ScheduledAction) error {
	return nil
}
