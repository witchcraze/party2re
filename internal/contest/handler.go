package contest

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	core_scheduling "github.com/witchcraze/party2re/internal/core/scheduling"
)

const (
	// ActionTypeContestSettlement is the scheduled action type for executing periodic contest settlements.
	ActionTypeContestSettlement = "contest_settlement"
)

// SettlementActionID returns the deterministic scheduled action ID for a contest round and execution time.
func SettlementActionID(round int, targetTime time.Time) string {
	return fmt.Sprintf("contest_settlement:%d:%d", round, targetTime.Unix())
}

// ParseSettlementActionID parses a deterministic contest settlement action ID into its round number and target execution time.
// Supports both base format "contest_settlement:<round>:<unixSec>" and nonce-suffixed format "contest_settlement:<round>:<unixSec>:<nonce>".
func ParseSettlementActionID(actionID string) (int, time.Time, bool) {
	parts := strings.Split(actionID, ":")
	if len(parts) < 3 || parts[0] != "contest_settlement" {
		return 0, time.Time{}, false
	}
	round, err := strconv.Atoi(parts[1])
	if err != nil || round <= 0 {
		return 0, time.Time{}, false
	}
	unixSec, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || unixSec <= 0 {
		return 0, time.Time{}, false
	}
	return round, time.Unix(unixSec, 0).UTC(), true
}

// ContestSettlementHandler implements scheduling.ActionHandler to execute periodic contest settlements.
type ContestSettlementHandler struct {
	service *Service
}

// NewContestSettlementHandler creates a new ContestSettlementHandler.
func NewContestSettlementHandler(service *Service) (*ContestSettlementHandler, error) {
	if service == nil {
		return nil, ErrMissingDependency
	}
	return &ContestSettlementHandler{service: service}, nil
}

// Reconcile runs on every worker tick. It settles a round that has ended, so a reservation that a
// killed server left Processing cannot stop the contests, and otherwise keeps the current one reserved.
func (h *ContestSettlementHandler) Reconcile(ctx context.Context) error {
	ended, err := h.service.reconcileSettlementSchedule(ctx, true)
	if err != nil || !ended {
		return err
	}
	if _, err := h.service.SettleContest(ctx, false); err != nil && !errors.Is(err, ErrContestNotReadyToSettle) {
		return err
	}
	return nil
}

// Handle executes the contest settlement logic and schedules the next settlement check.
// If the action references an already-settled, deleted or already-postponed round, it avoids replaying
// completed settlements and ensures the current active/preparing round schedule is maintained.
func (h *ContestSettlementHandler) Handle(ctx context.Context, action core_scheduling.ScheduledAction) error {
	if round, targetTime, ok := ParseSettlementActionID(action.ID); ok {
		r, err := h.service.GetRoundByNumber(ctx, round)
		if err != nil {
			if errors.Is(err, ErrContestNotFound) {
				// Round does not exist in SQL: stale / unknown action, reconcile the current round schedule
				return h.service.ReconcileSettlementSchedule(ctx)
			}
			// Storage error checking round state: propagate to prevent settling arbitrary round
			return fmt.Errorf("verify contest round %d state: %w", round, err)
		}

		if r.Status == StatusSettled {
			return h.service.ReconcileSettlementSchedule(ctx)
		}
		if (r.Status == StatusPreparing || r.Status == StatusActive) && targetTime.Before(r.EndTime) {
			return h.service.ReconcileSettlementSchedule(ctx)
		}
	}

	_, err := h.service.SettleContest(ctx, false)
	if err != nil {
		// If a concurrent duplicate action completed settlement or postponement
		// while this action ran or waited for locks, safely reconcile and complete.
		if round, targetTime, ok := ParseSettlementActionID(action.ID); ok {
			r, rErr := h.service.GetRoundByNumber(ctx, round)
			if errors.Is(rErr, ErrContestNotFound) || rErr == nil && (r.Status == StatusSettled || targetTime.Before(r.EndTime)) {
				return h.service.ReconcileSettlementSchedule(ctx)
			}
		}
		return err
	}

	return nil
}
