package party

import (
	"context"

	"github.com/witchcraze/party2re/internal/core/timer"
)

// DefaultAdventureLockKeyPrefix is the Valkey key prefix for party adventure distributed locks (Rank 0).
const DefaultAdventureLockKeyPrefix = "party2:party:lock:adventure:"

// WithPartyAdventureLock executes fn inside an exclusive distributed party adventure lock in Valkey Master.
// If another adventure invocation is currently running for this party, it immediately fails with ErrPartyNotRecruiting.
// It supports reentrant calls within the same context.
func (r *ValkeyRepository) WithPartyAdventureLock(ctx context.Context, partyID string, fn func(ctx context.Context) error) error {
	if partyID == "" || isPartyAdventureLocked(ctx, partyID) {
		return fn(ctx)
	}
	return timer.HoldLock(ctx, timer.KeyLock(r.client, DefaultAdventureLockKeyPrefix+partyID), true, ErrPartyNotRecruiting, func(ctx context.Context, _ string) error {
		return fn(withPartyAdventureLockedContext(ctx, partyID))
	})
}
