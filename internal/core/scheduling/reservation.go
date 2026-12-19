package scheduling

import (
	"context"
	"fmt"
	"time"

	"github.com/witchcraze/party2re/internal/id"
)

// Scheduler is the queue access a recurring action needs to reserve its next run.
type Scheduler interface {
	ScheduleWithID(ctx context.Context, id, actionType, actorID string, params map[string]string, executeAt time.Time) error
	FindPendingByActorID(ctx context.Context, actorID string) ([]ScheduledAction, error)
	RequeuePending(ctx context.Context, action ScheduledAction) error
}

// Reservation is the next run of a recurring action.
type Reservation struct {
	ActionType string
	ActorID    string
	// IDPrefix starts the ID of a new reservation; a nonce completes it.
	IDPrefix  string
	Params    map[string]string
	ExecuteAt time.Time
}

// HasReservation reports whether an unfinished action exists for r (matching
// ActionType, ActorID, and ExecuteAt). An action already Processing is left
// alone whatever else is found; a Pending match has its queue entry restored,
// as do Pending actions of the same type that are overdue at now.
func HasReservation(ctx context.Context, s Scheduler, now time.Time, r Reservation) (bool, error) {
	actions, err := s.FindPendingByActorID(ctx, r.ActorID)
	if err != nil {
		return false, fmt.Errorf("discover %s reservation: %w", r.ActionType, err)
	}
	var pending *ScheduledAction
	processing := false
	for _, action := range actions {
		switch {
		case action.ActionType != r.ActionType:
		case action.ExecuteAt.Equal(r.ExecuteAt):
			if action.State == StateProcessing {
				processing = true
			} else if action.State == StatePending && pending == nil {
				pending = &action
			}
		case action.State == StatePending && !action.ExecuteAt.After(now):
			if err := s.RequeuePending(ctx, action); err != nil {
				return false, fmt.Errorf("requeue %s reservation: %w", r.ActionType, err)
			}
		}
	}
	if processing {
		return true, nil
	}
	if pending != nil {
		if err := s.RequeuePending(ctx, *pending); err != nil {
			return false, fmt.Errorf("requeue %s reservation: %w", r.ActionType, err)
		}
		return true, nil
	}
	return false, nil
}

// Reserve ensures one unfinished action exists for r. An action already Processing is
// left alone whatever else is found; a Pending one only has its queue entry restored, as
// do Pending actions of the same type that are overdue at now.
func Reserve(ctx context.Context, s Scheduler, now time.Time, r Reservation) error {
	found, err := HasReservation(ctx, s, now, r)
	if err != nil || found {
		return err
	}
	// Discovery and enqueue are not atomic: a fresh nonce prevents overwriting a concurrent Processing payload.
	if err := s.ScheduleWithID(ctx, r.IDPrefix+":"+id.New(), r.ActionType, r.ActorID, r.Params, r.ExecuteAt); err != nil {
		return fmt.Errorf("enqueue %s: %w", r.ActionType, err)
	}
	return nil
}
