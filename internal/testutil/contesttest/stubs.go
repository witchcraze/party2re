// Package contesttest supplies contest dependencies for tests.
package contesttest

import (
	"context"
	"errors"
	"time"

	"github.com/witchcraze/party2re/internal/contest"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

// WithStubs sets the dependencies a test does not exercise. No character is in
// a guild, reservations are accepted, news and records are dropped, and prizes fail until the test supplies a
// delivery. Options passed after it replace them.
func WithStubs() contest.Option {
	return func(s *contest.Service) {
		contest.WithTransactionProvider(txtest.Passthrough{})(s)
		contest.WithGuildService(stub{})(s)
		contest.WithPrizeDelivery(stub{})(s)
		contest.WithServiceScheduler(stub{})(s)
		contest.WithNewsPublisher(func(context.Context, string, string) error { return nil })(s)
		contest.WithMemoryRecorder(func(context.Context, string, corecharacter.MemoryKind, string) error { return nil })(s)
	}
}

var errUnused = errors.New("unexpected prize delivery on contesttest stubs")

type stub struct{}

func (stub) GuildOf(context.Context, string) (contest.GuildRef, bool, error) {
	return contest.GuildRef{}, false, nil
}
func (stub) AddPoints(context.Context, string, int64) error { return nil }
func (stub) HoldContestGold(context.Context, string, int, int, int) error {
	return errUnused
}
func (stub) DeliverContestMedals(context.Context, corecharacter.Character, string, int, int) error {
	return errUnused
}
func (stub) ScheduleWithID(context.Context, string, string, string, map[string]string, time.Time) error {
	return nil
}
func (stub) FindPendingByActorID(context.Context, string) ([]scheduling.ScheduledAction, error) {
	return nil, nil
}
func (stub) RequeuePending(context.Context, scheduling.ScheduledAction) error { return nil }
