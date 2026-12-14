package timer_test

import (
	"context"
	"errors"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"os"
	"testing"
	"time"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/id"
)

func TestImposeLockUntil(t *testing.T) {
	ctx := context.Background()
	until := time.Now().Add(time.Minute).Truncate(time.Millisecond)

	t.Run("missing creates imposed lock", func(t *testing.T) {
		s := timertest.NewMemoryService()
		if err := s.ImposeLockUntil(ctx, timer.CategoryActionWait, "actor", until); err != nil {
			t.Fatal(err)
		}
		key := timer.PrefixTimer + timer.CategoryActionWait + ":actor"
		if got, _ := s.Entry(key); got.Value != "1" || !got.ExpiresAt.Equal(until) {
			t.Fatalf("entry=%+v, want value=1 expiresAt=%v", got, until)
		}
	})

	t.Run("shorter claim token is superseded and release cannot delete imposed wait", func(t *testing.T) {
		s := timertest.NewMemoryService()
		ok, err := s.TryLockWithToken(ctx, timer.CategoryActionWait, "actor", "claim-token", 18*time.Second)
		if err != nil || !ok {
			t.Fatalf("TryLockWithToken: ok=%v err=%v", ok, err)
		}
		if err := s.ImposeLockUntil(ctx, timer.CategoryActionWait, "actor", until); err != nil {
			t.Fatal(err)
		}
		released, err := s.ReleaseLockWithToken(ctx, timer.CategoryActionWait, "actor", "claim-token")
		if err != nil || released {
			t.Fatalf("superseded claim released wait: released=%v err=%v", released, err)
		}
		if rem, err := s.GetRemainingLock(ctx, timer.CategoryActionWait, "actor"); err != nil || rem <= 50*time.Second {
			t.Fatalf("imposed wait lost: rem=%v err=%v", rem, err)
		}
	})

	t.Run("longer active claim preserves expiry while superseding token", func(t *testing.T) {
		s := timertest.NewMemoryService()
		ok, err := s.TryLockWithToken(ctx, timer.CategoryActionWait, "actor", "long-token", 2*time.Minute)
		if err != nil || !ok {
			t.Fatalf("TryLockWithToken: ok=%v err=%v", ok, err)
		}
		if err := s.ImposeLockUntil(ctx, timer.CategoryActionWait, "actor", until); err != nil {
			t.Fatal(err)
		}
		released, err := s.ReleaseLockWithToken(ctx, timer.CategoryActionWait, "actor", "long-token")
		if err != nil || released {
			t.Fatalf("longer superseded claim released wait: released=%v err=%v", released, err)
		}
		if rem, err := s.GetRemainingLock(ctx, timer.CategoryActionWait, "actor"); err != nil || rem <= time.Minute {
			t.Fatalf("longer wait shortened or lost: rem=%v err=%v", rem, err)
		}
	})

	t.Run("longer imposed wait, persistent lock, and expired deadline are preserved", func(t *testing.T) {
		s := timertest.NewMemoryService()
		longer := until.Add(time.Hour)
		if err := s.SetLockUntil(ctx, timer.CategoryActionWait, "longer", longer); err != nil {
			t.Fatal(err)
		}
		if err := s.ImposeLockUntil(ctx, timer.CategoryActionWait, "longer", until); err != nil {
			t.Fatal(err)
		}
		keyLonger := timer.PrefixTimer + timer.CategoryActionWait + ":longer"
		if gotLonger, _ := s.Entry(keyLonger); !gotLonger.ExpiresAt.Equal(longer) {
			t.Fatalf("longer wait changed: %v", gotLonger.ExpiresAt)
		}

		if err := s.SetLock(ctx, timer.CategoryActionWait, "persistent", 0); err != nil {
			t.Fatal(err)
		}
		keyPersist := timer.PrefixTimer + timer.CategoryActionWait + ":persistent"
		s.SetEntry(keyPersist, "token", time.Time{})
		if err := s.ImposeLockUntil(ctx, timer.CategoryActionWait, "persistent", until); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.Entry(keyPersist); got.Value != "token" || !got.ExpiresAt.IsZero() {
			t.Fatalf("persistent lock modified: %+v", got)
		}

		if err := s.ImposeLockUntil(ctx, timer.CategoryActionWait, "expired-missing", time.Now().Add(-time.Second)); err != nil {
			t.Fatal(err)
		}
		if rem, err := s.GetRemainingLock(ctx, timer.CategoryActionWait, "expired-missing"); err != nil || rem != 0 {
			t.Fatalf("expired deadline revived timer: rem=%v err=%v", rem, err)
		}

		if ok, err := s.TryLockWithToken(ctx, timer.CategoryActionWait, "expired-claim", "keep-token", 18*time.Second); err != nil || !ok {
			t.Fatalf("TryLockWithToken: ok=%v err=%v", ok, err)
		}
		if err := s.ImposeLockUntil(ctx, timer.CategoryActionWait, "expired-claim", time.Now().Add(-time.Second)); err != nil {
			t.Fatal(err)
		}
		released, err := s.ReleaseLockWithToken(ctx, timer.CategoryActionWait, "expired-claim", "keep-token")
		if err != nil || !released {
			t.Fatalf("expired impose broke active claim: released=%v err=%v", released, err)
		}
	})

	t.Run("validation and context errors", func(t *testing.T) {
		s := timertest.NewMemoryService()
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		for _, tc := range []struct {
			ctx          context.Context
			category, id string
			want         error
		}{
			{cancelled, timer.CategoryActionWait, "actor", context.Canceled},
			{ctx, "", "actor", timer.ErrInvalidCategory},
			{ctx, timer.CategoryActionWait, "", timer.ErrEmptyID},
			{timer.WithClaim(ctx, timer.CategoryWaking, "token"), timer.CategoryActionWait, "actor", timer.ErrInvalidAction},
		} {
			if err := s.ImposeLockUntil(tc.ctx, tc.category, tc.id, until); !errors.Is(err, tc.want) {
				t.Fatalf("error=%v, want %v", err, tc.want)
			}
		}
	})
}

func TestImposeLockUntilRealValkey(t *testing.T) {
	addr := os.Getenv("PARTY2_VALKEY_ADDR")
	if addr == "" {
		t.Skip("PARTY2_VALKEY_ADDR is not configured")
	}
	client, err := valkey.NewClient(valkey.ClientOption{InitAddress: []string{addr}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	s := timer.NewService(client)
	until := time.Now().Add(time.Minute).Truncate(time.Millisecond)

	newActor := func(t *testing.T) (string, string) {
		t.Helper()
		actor := id.New()
		key, err := timer.PrefixTimer+timer.CategoryActionWait+":"+actor, error(nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := s.ReleaseLock(context.Background(), timer.CategoryActionWait, actor); err != nil {
				t.Error(err)
			}
		})
		return actor, key
	}

	t.Run("shorter claim token superseded and protected from ReleaseLockWithToken", func(t *testing.T) {
		actor, key := newActor(t)
		ok, err := s.TryLockWithToken(ctx, timer.CategoryActionWait, actor, "claim-token", 18*time.Second)
		if err != nil || !ok {
			t.Fatalf("TryLockWithToken: ok=%v err=%v", ok, err)
		}
		if err := s.ImposeLockUntil(ctx, timer.CategoryActionWait, actor, until); err != nil {
			t.Fatal(err)
		}
		released, err := s.ReleaseLockWithToken(ctx, timer.CategoryActionWait, actor, "claim-token")
		if err != nil || released {
			t.Fatalf("superseded claim deleted imposed wait: released=%v err=%v", released, err)
		}
		actual, err := client.Do(ctx, client.B().Pexpiretime().Key(key).Build()).AsInt64()
		if err != nil || actual != until.UnixMilli() {
			t.Fatalf("deadline=%d err=%v, want %d", actual, err, until.UnixMilli())
		}
		val, err := client.Do(ctx, client.B().Get().Key(key).Build()).ToString()
		if err != nil || val != "1" {
			t.Fatalf("value=%q err=%v, want 1", val, err)
		}
	})

	t.Run("longer claim token superseded without shortening expiry", func(t *testing.T) {
		actor, key := newActor(t)
		ok, err := s.TryLockWithToken(ctx, timer.CategoryActionWait, actor, "long-token", 2*time.Minute)
		if err != nil || !ok {
			t.Fatalf("TryLockWithToken: ok=%v err=%v", ok, err)
		}
		beforeExpiry, err := client.Do(ctx, client.B().Pexpiretime().Key(key).Build()).AsInt64()
		if err != nil || beforeExpiry <= until.UnixMilli() {
			t.Fatalf("beforeExpiry=%d err=%v", beforeExpiry, err)
		}
		if err := s.ImposeLockUntil(ctx, timer.CategoryActionWait, actor, until); err != nil {
			t.Fatal(err)
		}
		released, err := s.ReleaseLockWithToken(ctx, timer.CategoryActionWait, actor, "long-token")
		if err != nil || released {
			t.Fatalf("longer claim deleted wait: released=%v err=%v", released, err)
		}
		afterExpiry, err := client.Do(ctx, client.B().Pexpiretime().Key(key).Build()).AsInt64()
		if err != nil || afterExpiry != beforeExpiry {
			t.Fatalf("afterExpiry=%d, want %d (err=%v)", afterExpiry, beforeExpiry, err)
		}
	})

	t.Run("missing, longer imposed, persistent, and expired", func(t *testing.T) {
		aMissing, kMissing := newActor(t)
		if err := s.ImposeLockUntil(ctx, timer.CategoryActionWait, aMissing, until); err != nil {
			t.Fatal(err)
		}
		if p, err := client.Do(ctx, client.B().Pexpiretime().Key(kMissing).Build()).AsInt64(); err != nil || p != until.UnixMilli() {
			t.Fatalf("missing=%d err=%v", p, err)
		}

		aLonger, kLonger := newActor(t)
		longer := until.Add(time.Hour)
		if err := s.SetLockUntil(ctx, timer.CategoryActionWait, aLonger, longer); err != nil {
			t.Fatal(err)
		}
		if err := s.ImposeLockUntil(ctx, timer.CategoryActionWait, aLonger, until); err != nil {
			t.Fatal(err)
		}
		if p, err := client.Do(ctx, client.B().Pexpiretime().Key(kLonger).Build()).AsInt64(); err != nil || p != longer.UnixMilli() {
			t.Fatalf("longer=%d err=%v, want %d", p, err, longer.UnixMilli())
		}

		aPersist, kPersist := newActor(t)
		if err := s.SetLock(ctx, timer.CategoryActionWait, aPersist, 0); err != nil {
			t.Fatal(err)
		}
		if err := s.ImposeLockUntil(ctx, timer.CategoryActionWait, aPersist, until); err != nil {
			t.Fatal(err)
		}
		if p, err := client.Do(ctx, client.B().Pexpiretime().Key(kPersist).Build()).AsInt64(); err != nil || p != -1 {
			t.Fatalf("persistent=%d err=%v, want -1", p, err)
		}

		aExpired, kExpired := newActor(t)
		if err := s.ImposeLockUntil(ctx, timer.CategoryActionWait, aExpired, time.Now().Add(-time.Minute)); err != nil {
			t.Fatal(err)
		}
		if p, err := client.Do(ctx, client.B().Pexpiretime().Key(kExpired).Build()).AsInt64(); err != nil || p != -2 {
			t.Fatalf("expired=%d err=%v, want -2", p, err)
		}
	})
}
