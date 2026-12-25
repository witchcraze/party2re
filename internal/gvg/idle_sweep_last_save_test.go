package gvg_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/gvgtest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type stubGvGActivity map[string]time.Time

func (a stubGvGActivity) LastSave(_ context.Context, characterID string) (time.Time, error) {
	return a[characterID], nil
}

type failingGvGSleepTimer struct {
	timer.Service
	failActor string
	failErr   error
}

func (f *failingGvGSleepTimer) ExtendLockUntil(ctx context.Context, category, actor string, until time.Time) error {
	if f.failErr != nil && actor == f.failActor {
		return f.failErr
	}
	return f.Service.ExtendLockUntil(ctx, category, actor, until)
}

func TestSweepIdle_LastSaveDeadlinesAndRetry(t *testing.T) {
	run := func(t *testing.T, useValkey bool) {
		ctx := t.Context()
		// Anchor fixed clock ahead of wall clock so timer.NewMemoryService (which checks time.Now())
		// tracks unexpired deadlines accurately.
		t0 := time.Now().UTC().Add(2 * time.Hour).Truncate(time.Second)
		now := t0

		var rooms gvg.RoomRepository
		if useValkey {
			var err error
			rooms, err = gvg.NewValkeyRoomRepository(testutil.OpenValkey(t))
			if err != nil {
				t.Fatal(err)
			}
		} else {
			rooms = gvg.NewMemoryRoomRepository()
		}

		cBefore := "gvg-bef-" + id.New()[:6]
		cAfter := "gvg-aft-" + id.New()[:6]
		cElapsed := "gvg-elp-" + id.New()[:6]
		cLonger := "gvg-lng-" + id.New()[:6]

		chars := newMockCharRepo()
		chars.characters[cBefore] = createTestCharacter(cBefore, "Before", 100, 0)
		chars.characters[cAfter] = createTestCharacter(cAfter, "After", 100, 0)
		chars.characters[cElapsed] = createTestCharacter(cElapsed, "Elapsed", 100, 0)
		chars.characters[cLonger] = createTestCharacter(cLonger, "Longer", 100, 0)

		guilds := newMockGuildRepo()
		g1 := "g1-" + id.New()[:6]
		g2 := "g2-" + id.New()[:6]
		guilds.guilds[g1] = guild.Guild{ID: g1, Name: "Crimson", Color: "#FF3366"}
		guilds.guilds[g2] = guild.Guild{ID: g2, Name: "Azure", Color: "#33CCFF"}
		guilds.charGuilds[cBefore] = g1
		guilds.charGuilds[cAfter] = g1
		guilds.charGuilds[cElapsed] = g2
		guilds.charGuilds[cLonger] = g2

		baseTimers := timertest.NewMemoryService()
		errSleep := errors.New("gvg sleep timer unavailable")
		timers := &failingGvGSleepTimer{Service: baseTimers, failActor: cAfter, failErr: errSleep}

		// Room last activity at t0; cleanup at t0 + 31m:
		// - cBefore:  lastSave = t0 - 10m (before room activity) -> deadline t0 + 50m (unexpired)
		// - cAfter:   lastSave = t0 + 20m (after room activity)  -> deadline t0 + 80m (unexpired)
		// - cElapsed: lastSave = t0 - 40m (> 1h before cleanup)  -> deadline t0 + 20m (elapsed at t0+31m)
		// - cLonger:  lastSave = t0 - 10m, but holds an existing longer sleep (t0 + 180m)
		activity := stubGvGActivity{
			cBefore:  t0.Add(-10 * time.Minute),
			cAfter:   t0.Add(20 * time.Minute),
			cElapsed: t0.Add(-40 * time.Minute),
			cLonger:  t0.Add(-10 * time.Minute),
		}

		claims := gvgtest.NewMemoryExitClaims()
		svc, err := gvg.NewService(
			rooms,
			guilds,
			chars,
			gvgtest.WithStubs(),
			gvg.WithSleepTimer(timers),
			gvg.WithActivityReader(activity),
			gvg.WithClock(func() time.Time { return now }),
			gvg.WithExitClaimRepository(claims),
			gvg.WithTransactionProvider(claims),
		)
		if err != nil {
			t.Fatal(err)
		}

		room, err := svc.CreateRoom(ctx, cBefore, gvg.CreateRoomRequest{
			Name: "LastSaveGvG", Stage: 1, Speed: gvg.DefaultSpeed, MaxMembers: 4, TargetWins: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = rooms.DeleteRoom(context.Background(), room.Room.ID) })
		for _, cid := range []string{cAfter, cElapsed, cLonger} {
			if _, err := svc.JoinRoom(ctx, cid, room.Room.ID, ""); err != nil {
				t.Fatal(err)
			}
		}

		// Anchor room UpdatedAt explicitly to t0.
		detail, err := rooms.GetRoom(ctx, room.Room.ID)
		if err != nil {
			t.Fatal(err)
		}
		detail.Room.UpdatedAt = t0
		if err := rooms.SaveRoom(ctx, detail.Room, detail.Members); err != nil {
			t.Fatal(err)
		}

		longerSleep := t0.Add(180 * time.Minute)
		if err := baseTimers.SetLockUntil(ctx, timer.CategorySleep, cLonger, longerSleep); err != nil {
			t.Fatal(err)
		}

		// First sweep at t0 + 31m fails while publishing cAfter's timer.
		cleanupAt := t0.Add(31 * time.Minute)
		now = cleanupAt
		if err := svc.SweepIdle(ctx); !errors.Is(err, errSleep) {
			t.Fatalf("first SweepIdle err = %v, want %v", err, errSleep)
		}

		// Advance clock and mutate last_save before retry; retry MUST reuse frozen deadlines.
		now = cleanupAt.Add(10 * time.Minute)
		activity[cBefore] = now
		activity[cAfter] = now
		activity[cElapsed] = now
		activity[cLonger] = now
		timers.failErr = nil

		if err := svc.SweepIdle(ctx); err != nil {
			t.Fatalf("retry SweepIdle: %v", err)
		}

		// Room is removed after retry completes.
		if _, err := rooms.GetRoom(ctx, room.Room.ID); !errors.Is(err, gvg.ErrRoomNotFound) {
			t.Fatalf("room lookup after retry = %v, want ErrRoomNotFound", err)
		}

		// Every member — including the already-elapsed one — receives pending_wake = true.
		for _, cid := range []string{cBefore, cAfter, cElapsed, cLonger} {
			ch := chars.characters[cid]
			if !ch.PendingWake {
				t.Fatalf("member %s PendingWake = false, want true", cid)
			}
		}

		// Elapsed member never gets a sleep lock.
		if locked, err := baseTimers.IsLocked(ctx, timer.CategorySleep, cElapsed); err != nil || locked {
			t.Fatalf("cElapsed IsLocked = %v (err=%v), want false", locked, err)
		}

		assertApproxDeadline := func(cid string, want time.Time) {
			t.Helper()
			rem, err := baseTimers.GetRemainingLock(ctx, timer.CategorySleep, cid)
			if err != nil {
				t.Fatalf("GetRemainingLock(%s): %v", cid, err)
			}
			got := time.Now().UTC().Add(rem)
			if diff := got.Sub(want); diff < -2*time.Second || diff > 2*time.Second {
				t.Fatalf("member %s deadline = %s, want %s (diff=%s)", cid, got, want, diff)
			}
		}
		assertApproxDeadline(cBefore, t0.Add(50*time.Minute))
		assertApproxDeadline(cAfter, t0.Add(80*time.Minute))
		assertApproxDeadline(cLonger, longerSleep)
	}

	t.Run("memory", func(t *testing.T) { run(t, false) })
	t.Run("valkey", func(t *testing.T) { run(t, true) })
}
