package timer_test

import (
	"context"
	"errors"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"reflect"
	"strconv"
	"testing"
	"time"

	valkey "github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/testutil/valkeytest"
)

func TestAbsoluteLockDeadline(t *testing.T) {
	s := timertest.NewMemoryService()
	until := time.Now().Add(time.Hour)
	for range 2 {
		if err := s.SetLockUntil(context.Background(), timer.CategorySleep, "actor", until); err != nil {
			t.Fatal(err)
		}
		entry, _ := s.Entry(timer.PrefixTimer + timer.CategorySleep + ":actor")
		actual := entry.ExpiresAt
		if !actual.Equal(until) {
			t.Fatal("deadline changed", actual)
		}
	}
	if err := s.SetLockUntil(context.Background(), timer.CategorySleep, "actor", time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if locked, err := s.IsLocked(context.Background(), timer.CategorySleep, "actor"); err != nil || locked {
		t.Fatal(locked, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.SetLockUntil(ctx, timer.CategorySleep, "actor", until); !errors.Is(err, context.Canceled) {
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
	if err := timer.NewService(client).SetLockUntil(context.Background(), timer.CategorySleep, "actor", until); err != nil {
		t.Fatal(err)
	}
	want := []string{"SET", timer.PrefixTimer + timer.CategorySleep + ":actor", "1", "PXAT", strconv.FormatInt(until.UnixMilli(), 10)}
	if !reflect.DeepEqual(commands, want) {
		t.Fatal(commands)
	}
}
