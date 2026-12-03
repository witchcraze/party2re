package timer

import (
	"context"
	_ "embed"
	"strconv"
	"time"

	"github.com/valkey-io/valkey-go"
)

//go:embed lua/impose_lock_until.lua
var imposeLockUntilLua string

var imposeLockUntilScript = valkey.NewLuaScript(imposeLockUntilLua)

type DeadlineLockService interface {
	SetLockUntil(context.Context, string, string, time.Time) error
	ExtendLockUntil(context.Context, string, string, time.Time) error
	ImposeLockUntil(context.Context, string, string, time.Time) error
	SetWakeDeadline(ctx context.Context, targetID string, until time.Time) error
}

func wakeDeadlineTarget(ctx context.Context, targetID string, until time.Time) (claimSpec, string, bool, error) {
	if err := ctx.Err(); err != nil {
		return claimSpec{}, "", false, err
	}
	claim, ok := ctx.Value(claimContextKey{}).(claimSpec)
	if !ok || claim.category != CategoryWaking {
		return claimSpec{}, "", false, ErrClaimLost
	}
	key, err := timerKey(CategoryAsleep, targetID)
	if err != nil {
		return claimSpec{}, "", false, err
	}
	return claim, key, until.After(time.Now()), nil
}

func deadlineKey(ctx context.Context, category, targetID string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if _, ok := ctx.Value(claimContextKey{}).(claimSpec); ok {
		return "", ErrInvalidAction
	}
	return timerKey(category, targetID)
}

// SetWakeDeadline records a pending Wake together with its earliest recovery time.
// Sleep checks honor this deadline even when publishing the timed lock fails.
func (s *service) SetWakeDeadline(ctx context.Context, targetID string, until time.Time) error {
	claim, key, active, err := wakeDeadlineTarget(ctx, targetID, until)
	if err != nil || !active {
		return err
	}
	return s.setLockWithClaim(ctx, claim, key, targetID, 365*24*time.Hour, until)
}

// ExtendLockUntil publishes an absolute deadline without shortening a concurrent
// sleep, reviving an expired obligation, or replacing a persistent lock.
func (s *service) ExtendLockUntil(ctx context.Context, category, targetID string, until time.Time) error {
	k, err := deadlineKey(ctx, category, targetID)
	if err != nil {
		return err
	}
	err = s.client.Do(ctx, s.client.B().Set().Key(k).Value("1").Nx().Pxat(until).Build()).Error()
	if err != nil && !valkey.IsValkeyNil(err) {
		return err
	}
	return s.client.Do(ctx, s.client.B().Pexpireat().Key(k).MillisecondsTimestamp(until.UnixMilli()).Gt().Build()).Error()
}

// SetLockUntil projects a durable absolute deadline without adding transport or
// retry latency. Claim-bound callers must use the existing claim operations.
func (s *service) SetLockUntil(ctx context.Context, category, targetID string, until time.Time) error {
	k, err := deadlineKey(ctx, category, targetID)
	if err != nil {
		return err
	}
	return s.client.Do(ctx, s.client.B().Set().Key(k).Value("1").Pxat(until).Build()).Error()
}

// ImposeLockUntil extends an ephemeral lock to at least until and takes
// non-claim ownership ("1") so an in-flight claim's Release cannot delete an
// imposed wait. Persistent locks, longer active waits, and expired deadlines
// are preserved without modification.
func (s *service) ImposeLockUntil(ctx context.Context, category, targetID string, until time.Time) error {
	k, err := deadlineKey(ctx, category, targetID)
	if err != nil {
		return err
	}
	now := time.Now()
	return imposeLockUntilScript.Exec(ctx, s.client, []string{k}, []string{
		strconv.FormatInt(until.UnixMilli(), 10),
		strconv.FormatInt(now.UnixMilli(), 10),
	}).Error()
}
