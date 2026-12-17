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
		ok, err := s.hasSettlementReservation(ctx, now, s.verifiedEndTime)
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
		s.verifiedRound, s.verifiedEndTime = 0, time.Time{}
		return nil
	}

	// Matching by time alone is enough: every round change sets a new end time, and Handle
	// discards an action whose round is no longer current.
	if err := core_scheduling.Reserve(ctx, s.scheduler, now, core_scheduling.Reservation{
		ActionType: ActionTypeContestSettlement,
		ActorID:    s.SettlementActorID(),
		IDPrefix:   SettlementActionID(round.Round, round.EndTime),
		ExecuteAt:  round.EndTime,
	}); err != nil {
		return fmt.Errorf("%w: %w", ErrScheduleFailed, err)
	}
	s.verifiedRound, s.verifiedEndTime = round.Round, round.EndTime
	return nil
}

func (s *Service) hasSettlementReservation(ctx context.Context, now, executeAt time.Time) (bool, error) {
	actions, err := s.scheduler.FindPendingByActorID(ctx, s.SettlementActorID())
	if err != nil {
		return false, fmt.Errorf("discover %s reservation: %w", ActionTypeContestSettlement, err)
	}
	var pending core_scheduling.ScheduledAction
	hasPending := false
	processing := false
	for _, action := range actions {
		switch {
		case action.ActionType != ActionTypeContestSettlement:
		case action.ExecuteAt.Equal(executeAt):
			if action.State == core_scheduling.StateProcessing {
				processing = true
			} else if action.State == core_scheduling.StatePending && !hasPending {
				pending = action
				hasPending = true
			}
		case action.State == core_scheduling.StatePending && !action.ExecuteAt.After(now):
			if err := s.scheduler.RequeuePending(ctx, action); err != nil {
				return false, fmt.Errorf("requeue %s reservation: %w", ActionTypeContestSettlement, err)
			}
		}
	}
	if processing {
		return true, nil
	}
	if hasPending {
		if err := s.scheduler.RequeuePending(ctx, pending); err != nil {
			return false, fmt.Errorf("requeue %s reservation: %w", ActionTypeContestSettlement, err)
		}
		return true, nil
	}
	return false, nil
}
