package home

import (
	"context"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
)

// SleepPenaltyReader reads a durable sleep-penalty deadline and whether
// mandatory projection work still blocks Wake for the character.
type SleepPenaltyReader func(ctx context.Context, characterID string) (time.Time, bool, error)

// SetSleepPenaltyReaders registers authoritative durable penalty sources
// independently of the optional timer projection. pending forbids Wake until
// mandatory work completes.
func (s *Service) SetSleepPenaltyReaders(readers ...SleepPenaltyReader) {
	s.sleepPenalties = make([]SleepPenaltyReader, 0, len(readers))
	for _, read := range readers {
		if read != nil {
			s.sleepPenalties = append(s.sleepPenalties, read)
		}
	}
}

func (s *Service) SetSleepAdmissionCheck(check func(context.Context, string) error) {
	s.sleepAdmission = check
}

// GetRemainingSleep observes the sleep timer and merges all registered durable
// penalty sources (latest deadline, OR'd pending) without rounding deadlines.
func (s *Service) GetRemainingSleep(ctx context.Context, characterID string) (time.Duration, bool, error) {
	remaining, err := s.timer.GetRemainingLock(ctx, timer.CategorySleep, characterID)
	if err != nil {
		return 0, false, err
	}
	var latestUntil time.Time
	var pending bool
	for _, read := range s.sleepPenalties {
		until, p, err := read(ctx, characterID)
		if err != nil {
			return 0, false, err
		}
		if until.After(latestUntil) {
			latestUntil = until
		}
		pending = pending || p
	}
	if !latestUntil.IsZero() {
		remaining = max(remaining, latestUntil.Sub(s.nowFunc()))
	}
	return remaining, pending, nil
}
