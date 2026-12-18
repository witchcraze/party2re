package party

import (
	"context"
	"time"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/id"
)

const (
	// DefaultAdventureLockKeyPrefix is the Valkey key prefix for party adventure distributed locks (Rank 0).
	DefaultAdventureLockKeyPrefix = "party2:party:lock:adventure:"
	// DefaultAdventureLockTTL is the distributed lock expiration safety TTL.
	DefaultAdventureLockTTL = 10 * time.Second
)

// WithPartyAdventureLock executes fn inside an exclusive distributed party adventure lock in Valkey Master.
// If another adventure invocation is currently running for this party, it immediately fails with ErrPartyNotRecruiting.
// It supports reentrant calls within the same context.
func (r *ValkeyRepository) WithPartyAdventureLock(ctx context.Context, partyID string, fn func(ctx context.Context) error) error {
	if partyID == "" {
		return fn(ctx)
	}

	if isPartyAdventureLocked(ctx, partyID) {
		return fn(ctx)
	}

	token := id.New()
	lockKey := DefaultAdventureLockKeyPrefix + partyID
	lockTTL := int64(DefaultAdventureLockTTL.Seconds())
	if lockTTL < 1 {
		lockTTL = 1
	}

	cmd := r.client.B().Set().Key(lockKey).Value(token).Nx().ExSeconds(lockTTL).Build()
	res := r.client.Do(ctx, cmd)
	if res.Error() != nil {
		if valkey.IsValkeyNil(res.Error()) {
			return ErrPartyNotRecruiting
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return res.Error()
	}

	defer func() {
		relCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = r.client.Do(relCtx, r.client.B().Delifeq().Key(lockKey).Value(token).Build())
	}()

	lockedCtx := withPartyAdventureLockedContext(ctx, partyID)
	return fn(lockedCtx)
}
