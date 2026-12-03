package timer

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"testing"
	"time"

	valkey "github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/testutil/valkeytest"
)

func TestAbsoluteLockDeadline(t *testing.T) {
	s := NewMemoryService()
	until := time.Now().Add(time.Hour)
	for range 2 {
		if err := s.SetLockUntil(context.Background(), CategorySleep, "actor", until); err != nil {
			t.Fatal(err)
		}
		actual := s.(*memoryService).memory[PrefixTimer+CategorySleep+":actor"].expiresAt
		if !actual.Equal(until) {
			t.Fatal("deadline changed", actual)
		}
	}
	if err := s.SetLockUntil(context.Background(), CategorySleep, "actor", time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if locked, err := s.IsLocked(context.Background(), CategorySleep, "actor"); err != nil || locked {
		t.Fatal(locked, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.SetLockUntil(ctx, CategorySleep, "actor", until); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestAbsoluteLockDeadlineValkey(t *testing.T) {
	until := time.Now().Add(time.Hour)
	var commands []string
	client := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		commands = append([]string(nil), cmd.Commands()...)
		return valkeytest.MakeOKResult()
	}))
	if err := NewService(client).SetLockUntil(context.Background(), CategorySleep, "actor", until); err != nil {
		t.Fatal(err)
	}
	want := []string{"SET", PrefixTimer + CategorySleep + ":actor", "1", "PXAT", strconv.FormatInt(until.UnixMilli(), 10)}
	if !reflect.DeepEqual(commands, want) {
		t.Fatal(commands)
	}
}

func TestWakeDeadlineSurvivesMissingTimedLock(t *testing.T) {
	s := NewMemoryService().(*memoryService)
	ctx := t.Context()
	claimCtx := WithClaim(ctx, CategoryWaking, "owner")
	until := time.Now().Add(time.Hour).Truncate(time.Millisecond)
	if err := s.SetWakeDeadline(claimCtx, "actor", until); !errors.Is(err, ErrClaimLost) {
		t.Fatalf("publish without claim=%v, want ErrClaimLost", err)
	}
	if claimed, err := s.TryLockWithToken(ctx, CategoryWaking, "actor", "owner", time.Minute); err != nil || !claimed {
		t.Fatalf("claimed=%t, err=%v", claimed, err)
	}
	if err := s.SetWakeDeadline(claimCtx, "actor", until); err != nil {
		t.Fatal(err)
	}
	if err := s.SetWakeDeadline(claimCtx, "actor", until.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	key := PrefixTimer + CategoryAsleep + ":actor"
	if deadline := wakeDeadline(s.memory[key].value); !deadline.Equal(until) {
		t.Fatalf("stored deadline=%v, want %v", deadline, until)
	}
	if locked, err := s.IsLocked(ctx, CategorySleep, "actor"); err != nil || !locked {
		t.Fatalf("sleep locked=%t, err=%v, want active marker deadline", locked, err)
	}
	if remaining, err := s.GetRemainingLock(ctx, CategorySleep, "actor"); err != nil || remaining <= 0 {
		t.Fatalf("sleep remaining=%v, err=%v, want active marker deadline", remaining, err)
	}
}
