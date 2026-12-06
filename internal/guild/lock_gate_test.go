package guild_test

import (
	"context"
	"database/sql"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/guild"
)

// guildGateRepo wraps database.GuildRepository with optional deterministic
// lock/disband hooks for guild integration tests.
type guildGateRepo struct {
	*database.GuildRepository
	t               *testing.T
	beforeLock      func(context.Context)
	beforeGuildLock func(ctx context.Context, guildID string, call int)
	// afterLocked skips Leave's unlocked roster discovery and fires once the guild row is locked.
	afterLocked   func(context.Context)
	beforeDisband func(ctx context.Context, guildID string)

	guildLockCalls atomic.Int64
}

func (r *guildGateRepo) LockCharacterForUpdate(ctx context.Context, characterID string) error {
	if r.beforeLock != nil {
		r.beforeLock(ctx)
	}
	var start time.Time
	if r.t != nil {
		start = time.Now()
	}
	err := r.GuildRepository.LockCharacterForUpdate(ctx, characterID)
	if r.t != nil {
		r.t.Logf("LockCharacterForUpdate SQL: %s, err=%v", time.Since(start), err)
	}
	return err
}

func (r *guildGateRepo) GetGuildForUpdate(ctx context.Context, guildID string) (guild.Guild, []guild.Member, error) {
	call := int(r.guildLockCalls.Add(1))
	if r.beforeLock != nil {
		r.beforeLock(ctx)
	}
	if r.beforeGuildLock != nil {
		r.beforeGuildLock(ctx, guildID, call)
	}
	var start time.Time
	if r.t != nil {
		start = time.Now()
	}
	g, members, err := r.GuildRepository.GetGuildForUpdate(ctx, guildID)
	if r.t != nil {
		r.t.Logf("GetGuildForUpdate SQL: %s, err=%v", time.Since(start), err)
	}
	if err == nil && r.afterLocked != nil {
		if r.t != nil {
			start = time.Now()
		}
		r.afterLocked(ctx)
		if r.t != nil {
			r.t.Logf("GetGuildForUpdate barrier: %s", time.Since(start))
		}
	}
	return g, members, err
}

func (r *guildGateRepo) DisbandGuild(ctx context.Context, guildID string) error {
	if r.beforeDisband != nil {
		r.beforeDisband(ctx, guildID)
	}
	return r.GuildRepository.DisbandGuild(ctx, guildID)
}

func awaitGuildSignal(ctx context.Context, ch <-chan struct{}) error {
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func startGuildWorker(t *testing.T, ctx context.Context, cancel context.CancelFunc, db *sql.DB, stopTimeout time.Duration, name string, fn func() error) func() error {
	t.Helper()
	result, stopped := make(chan error, 1), make(chan struct{})
	go func() {
		defer close(stopped)
		start := time.Now()
		err := fn()
		if db != nil {
			t.Logf("%s worker (including gates): %s, err=%v; pool: %+v", name, time.Since(start), err, db.Stats())
		} else {
			t.Logf("%s worker (including gates): %s, err=%v", name, time.Since(start), err)
		}
		result <- err
	}()
	if stopTimeout <= 0 {
		stopTimeout = 5 * time.Second
	}
	join := func() {
		t.Helper()
		select {
		case <-stopped:
			return
		case <-ctx.Done():
		}
		select {
		case <-stopped:
		case <-time.After(stopTimeout):
			t.Error(name + " worker did not stop after cancellation")
			// Keep fixture cleanup behind worker termination, even after the diagnostic.
			<-stopped
		}
	}
	t.Cleanup(func() {
		cancel() // Releases every context-aware barrier before fixture cleanup.
		join()
	})
	return func() error {
		join()
		return <-result
	}
}
