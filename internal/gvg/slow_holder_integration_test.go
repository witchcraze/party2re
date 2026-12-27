package gvg_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

// addPrize rereads and saves the room under its lock, as every lobby change does.
func addPrize(ctx context.Context, repo *gvg.ValkeyRoomRepository, beforeSave func(ctx context.Context)) error {
	return repo.WithRoomLock(ctx, "slow", func(ctx context.Context) error {
		detail, err := repo.GetRoom(ctx, "slow")
		if err != nil {
			return err
		}
		beforeSave(ctx)
		detail.Room.PrizePool++
		return repo.SaveRoom(ctx, detail.Room, detail.Members)
	})
}

func TestGVG_SlowHolderDoesNotOverwriteOthers(t *testing.T) {
	t.Parallel()
	newRoom := func(t *testing.T) (*gvg.ValkeyRoomRepository, func(args ...string), func() int) {
		client := testutil.OpenIsolatedValkey(t, "party2:test:gvg:")
		repo, err := gvg.NewValkeyRoomRepository(client)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now().UTC()
		if err := repo.SaveRoom(t.Context(), gvg.GvGRoom{ID: "slow", Name: "slow", PrizePool: 1, CreatedAt: now, UpdatedAt: now}, nil); err != nil {
			t.Fatal(err)
		}
		command := func(args ...string) {
			t.Helper()
			if err := client.Do(t.Context(), client.B().Arbitrary(args...).Build()).Error(); err != nil {
				t.Error(err)
			}
		}
		prize := func() int {
			detail, err := repo.GetRoom(t.Context(), "slow")
			if err != nil {
				t.Fatal(err)
			}
			return detail.Room.PrizePool
		}
		return repo, command, prize
	}
	lock := gvg.DefaultRoomLockKeyPrefix + "slow"

	t.Run("a renewed lock keeps both changes", func(t *testing.T) {
		t.Parallel()
		repo, command, prize := newRoom(t)
		read, slow := make(chan struct{}), make(chan error, 1)
		go func() {
			slow <- addPrize(t.Context(), repo, func(context.Context) {
				command("PEXPIRE", lock, timertest.ShortLease)
				close(read)
				time.Sleep(timertest.PastShortLease)
			})
		}()
		<-read
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		if err := addPrize(ctx, repo, func(context.Context) {}); err != nil {
			t.Fatal(err)
		}
		if err := <-slow; err != nil {
			t.Fatal(err)
		}
		if got := prize(); got != 3 {
			t.Fatalf("prize pool = %d after two additions to 1", got)
		}
	})

	t.Run("a lost lock rejects the late save", func(t *testing.T) {
		t.Parallel()
		repo, command, prize := newRoom(t)
		err := addPrize(t.Context(), repo, func(ctx context.Context) {
			command("SET", lock, "another holder")
			<-ctx.Done() // the next renewal notices
		})
		if !errors.Is(err, timer.ErrLockLost) {
			t.Fatalf("got %v, want ErrLockLost", err)
		}
		if got := prize(); got != 1 {
			t.Fatalf("prize pool = %d, the late save was applied", got)
		}
	})
}
