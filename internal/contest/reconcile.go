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
	_, err := s.reconcileSettlementSchedule(ctx, false)
	return err
}

// reconcileSettlementSchedule on a worker tick skips SQL while a verified reservation holds, and reports
// a round that has ended instead of reserving it.
func (s *Service) reconcileSettlementSchedule(ctx context.Context, onTick bool) (ended bool, err error) {
	if s.scheduler == nil {
		return false, nil
	}

	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()

	now := s.nowFunc().UTC()
	if onTick && s.verifiedRound > 0 && now.Before(s.verifiedEndTime) {
		ok, err := core_scheduling.HasReservation(ctx, s.scheduler, now, core_scheduling.Reservation{
			ActionType: ActionTypeContestSettlement,
			ActorID:    s.SettlementActorID(),
			ExecuteAt:  s.verifiedEndTime,
		})
		if err != nil {
			return false, fmt.Errorf("%w: %w", ErrScheduleFailed, err)
		}
		if ok {
			return false, nil
		}
	}

	round, err := s.contests.GetActiveRound(ctx)
	if errors.Is(err, ErrContestNotFound) {
		if round, err = s.EnsurePreparingRound(ctx); err != nil {
			return false, fmt.Errorf("ensure preparing contest round: %w", err)
		}
	} else if err != nil {
		return false, fmt.Errorf("read active contest round: %w", err)
	}
	if round.EndTime.IsZero() {
		s.verifiedRound, s.verifiedEndTime = 0, time.Time{}
		return false, nil
	}
	if onTick && !now.Before(round.EndTime) {
		return true, nil
	}

	// Matching by time alone is enough: every round change sets a new end time, and Handle
	// discards an action whose round is no longer current.
	if err := core_scheduling.Reserve(ctx, s.scheduler, now, core_scheduling.Reservation{
		ActionType: ActionTypeContestSettlement,
		ActorID:    s.SettlementActorID(),
		IDPrefix:   SettlementActionID(round.Round, round.EndTime),
		ExecuteAt:  round.EndTime,
	}); err != nil {
		return false, fmt.Errorf("%w: %w", ErrScheduleFailed, err)
	}
	s.verifiedRound, s.verifiedEndTime = round.Round, round.EndTime
	return false, nil
}
