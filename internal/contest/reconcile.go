package contest

import (
	"context"
	"errors"
	"fmt"
	"time"

	core_scheduling "github.com/witchcraze/party2re/internal/core/scheduling"
)

// ReconcileSettlementSchedule ensures a settlement is reserved at the end of the current contest
// round: the active round, or the preparing round if none is active.
func (s *Service) ReconcileSettlementSchedule(ctx context.Context) error {
	return s.reconcileSettlementSchedule(ctx, false)
}

func (s *Service) reconcileSettlementSchedule(ctx context.Context, useCache bool) error {
	if s.scheduler == nil {
		return nil
	}

	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()

	now := s.nowFunc().UTC()
	if useCache && s.verifiedRound > 0 && now.Before(s.verifiedEndTime) {
		ok, err := s.hasSettlementReservation(ctx, s.verifiedEndTime)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrScheduleFailed, err)
		}
		if ok {
			return nil
		}
	}

	round, err := s.contests.GetActiveRound(ctx)
	if errors.Is(err, ErrContestNotFound) {
		if round, err = s.EnsurePreparingRound(ctx); err != nil {
			return fmt.Errorf("ensure preparing contest round: %w", err)
		}
	} else if err != nil {
		return fmt.Errorf("read active contest round: %w", err)
	}
	if round.EndTime.IsZero() {
		return nil
	}
	s.verifiedRound, s.verifiedEndTime = round.Round, round.EndTime

	// Matching by time alone is enough: every round change sets a new end time, and Handle
	// discards an action whose round is no longer current.
	if err := core_scheduling.Reserve(ctx, s.scheduler, now, core_scheduling.Reservation{
		ActionType: ActionTypeContestSettlement,
		ActorID:    s.SettlementActorID(),
		IDPrefix:   SettlementActionID(s.verifiedRound, s.verifiedEndTime),
		ExecuteAt:  s.verifiedEndTime,
	}); err != nil {
		return fmt.Errorf("%w: %w", ErrScheduleFailed, err)
	}
	return nil
}

func (s *Service) hasSettlementReservation(ctx context.Context, executeAt time.Time) (bool, error) {
	actions, err := s.scheduler.FindPendingByActorID(ctx, s.SettlementActorID())
	if err != nil {
		return false, fmt.Errorf("discover %s reservation: %w", ActionTypeContestSettlement, err)
	}
	var pending core_scheduling.ScheduledAction
	hasPending := false
	for _, action := range actions {
		if action.ActionType != ActionTypeContestSettlement || !action.ExecuteAt.Equal(executeAt) {
			continue
		}
		if action.State == core_scheduling.StateProcessing {
			return true, nil
		}
		if action.State == core_scheduling.StatePending && !hasPending {
			pending = action
			hasPending = true
		}
	}
	if hasPending {
		if err := s.scheduler.RequeuePending(ctx, pending); err != nil {
			return false, fmt.Errorf("requeue %s reservation: %w", ActionTypeContestSettlement, err)
		}
		return true, nil
	}
	return false, nil
}
