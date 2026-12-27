package party

import (
	"context"
	"testing"

	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

func TestPartyAdventureLock_KeptWhileHeld(t *testing.T) {
	t.Parallel()
	client := testutil.OpenIsolatedValkey(t, "party2:test:party:")
	repo := NewValkeyRepository(client)
	timertest.CheckLockKeptWhileHeld(t, client, DefaultAdventureLockKeyPrefix+"slow", func(ctx context.Context, fn func(context.Context) error) error {
		return repo.WithPartyAdventureLock(ctx, "slow", fn)
	})
}
