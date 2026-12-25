package playercontext

import (
	"context"
	"fmt"
)

// DepartureRecovery finishes a room departure that another command committed for
// the character but did not complete. Observations never run it.
type DepartureRecovery struct {
	Recover func(ctx context.Context, characterID string) error
	// Unfinished reports, given the outcome of the Query after Recover, a
	// departure that a concurrent command claimed in between.
	Unfinished func(ctx context.Context, characterID string, queryErr error) (bool, error)
}

// WithDepartureRecovery configures the recoveries QueryForCommand runs, in order.
func WithDepartureRecovery(recoveries ...DepartureRecovery) func(*Service) {
	return func(s *Service) { s.departures = recoveries }
}

// QueryForCommand is Query for a command about to be admitted: it finishes the
// owned actor's interrupted departures first, and once more when one was
// claimed concurrently.
func (s *Service) QueryForCommand(ctx context.Context, charID, ownerID string) (Result, error) {
	if len(s.departures) == 0 {
		return s.Query(ctx, charID, ownerID)
	}
	if ownerID == "" {
		return Result{}, ErrNavigationForbidden
	}
	char, err := s.characters.FindByID(ctx, charID)
	if err != nil {
		return Result{}, fmt.Errorf("load command character: %w", err)
	}
	if char.PlayerID != ownerID || char.ID != charID {
		return Result{}, ErrNavigationForbidden
	}
	for _, d := range s.departures {
		if err := d.Recover(ctx, charID); err != nil {
			return Result{}, fmt.Errorf("recover departure: %w", err)
		}
	}
	current, err := s.Query(ctx, charID, ownerID)
	for _, d := range s.departures {
		unfinished, checkErr := d.Unfinished(ctx, charID, err)
		if checkErr != nil {
			return Result{}, fmt.Errorf("check departure: %w", checkErr)
		}
		if !unfinished {
			continue
		}
		if err = d.Recover(ctx, charID); err != nil {
			return Result{}, fmt.Errorf("recover departure: %w", err)
		}
		current, err = s.Query(ctx, charID, ownerID)
	}
	return current, err
}
