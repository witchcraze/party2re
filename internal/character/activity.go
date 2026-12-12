package character

import (
	"context"
	"errors"
	"sync/atomic"
	"time"
)

type activityKey struct{}

// Activity marks the character whose own command the context carries. The first
// root SQL transaction to commit under it also records that character's gameplay
// save (legacy write_user, lib/system.cgi:29-46); see database.RunInTx.
type Activity struct {
	CharacterID string
	now         func() time.Time
	saved       atomic.Bool
}

// Now is the UTC save instant, read when the transaction is about to commit.
func (a *Activity) Now() time.Time { return a.now().UTC() }

// MarkSaved is called once the recording transaction has committed.
func (a *Activity) MarkSaved() { a.saved.Store(true) }

func withActivity(ctx context.Context, characterID string, now func() time.Time) context.Context {
	return context.WithValue(ctx, activityKey{}, &Activity{CharacterID: characterID, now: now})
}

// withoutActivity detaches ctx from its command, whose save its transactions then leave pending.
func withoutActivity(ctx context.Context) context.Context {
	return context.WithValue(ctx, activityKey{}, nil)
}

// PendingActivity returns the context's activity until a commit has recorded it.
func PendingActivity(ctx context.Context) *Activity {
	if a, ok := ctx.Value(activityKey{}).(*Activity); ok && !a.saved.Load() {
		return a
	}
	return nil
}

// ActivityReader reads the gameplay save clock.
type ActivityReader interface {
	// LastSave returns the zero time when only a rollout baseline, or nothing, is stored.
	LastSave(ctx context.Context, characterID string) (time.Time, error)
}

// ActivityService records gameplay saves at the owned command boundary.
type ActivityService struct {
	ActivityReader
	tx  TransactionProvider
	now func() time.Time
}

// NewActivityService builds the service; now defaults to time.Now.
func NewActivityService(reader ActivityReader, tx TransactionProvider, now func() time.Time) (*ActivityService, error) {
	if reader == nil || tx == nil {
		return nil, errors.New("activity reader and transaction provider are required")
	}
	if now == nil {
		now = time.Now
	}
	return &ActivityService{ActivityReader: reader, tx: tx, now: now}, nil
}

// Begin marks ctx as an authenticated command of characterID.
func (s *ActivityService) Begin(ctx context.Context, characterID string) context.Context {
	return withActivity(ctx, characterID, s.now)
}

// Save records the command's save when none of its transactions did, as for an
// unchanged screen refresh or a domain rejection.
// Transaction: RunInTx (joins an ambient transaction)
// Lock Order: character_activity(9)
func (s *ActivityService) Save(ctx context.Context, characterID string) error {
	if _, begun := ctx.Value(activityKey{}).(*Activity); !begun {
		ctx = s.Begin(ctx, characterID)
	}
	if PendingActivity(ctx) == nil {
		return nil
	}
	return s.tx.RunInTx(ctx, func(context.Context) error { return nil })
}
