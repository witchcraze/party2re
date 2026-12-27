package runhost_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

// A request has a 15-second deadline, which must not turn a taken name into a server error.
func TestQuestNames_BusyNameIsTakenBeforeTheRequestEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		locks := timertest.NewMemoryService()
		if ok, err := locks.TryLockWithToken(t.Context(), timer.CategoryQuestName, "name", "another", time.Minute); err != nil || !ok {
			t.Fatal(ok, err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		err := runhost.NewQuestNames(locks).Hold(ctx, "name", func(context.Context) error {
			t.Error("created a quest under a busy name")
			return nil
		})
		if !errors.Is(err, runhost.ErrNameTaken) || ctx.Err() != nil {
			t.Fatalf("err = %v, request = %v", err, ctx.Err())
		}
	})
}
