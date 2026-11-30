package main

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	valkeygo "github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/scheduling"
	"github.com/witchcraze/party2re/internal/testutil"
	vk "github.com/witchcraze/party2re/internal/valkey"
)

func TestCasinoIdleSweepProductionWiring(t *testing.T) {
	if os.Getenv("PARTY2_VALKEY_ADDR") == "" {
		t.Skip("PARTY2_VALKEY_ADDR is not configured")
	}
	cfg := vk.ConfigFromEnvironment()
	cfg.DB = 9 // Keep the worker's global queue and room index isolated from other suites.
	client, err := vk.NewClientWithConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	fault := &valkeyCommandFault{Client: client}
	f := newHookWiringFixture(t, fault)
	ctx := t.Context()
	rooms, err := casino.NewValkeyRoomRepository(client)
	if err != nil {
		t.Fatal(err)
	}
	roomID, actor, peer := id.New(), f.char.ID, id.New()
	lastAction := time.Now().Add(-35 * time.Minute)
	room := casino.Room{ID: roomID, Status: casino.RoomStatusWaiting, UpdatedAt: lastAction}
	member := casino.RoomMember{RoomID: roomID, CharacterID: actor, JoinedAt: lastAction}
	if err := rooms.CreateRoom(ctx, room, member); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx := context.WithoutCancel(ctx)
		if err := rooms.DeleteRoom(cleanupCtx, roomID); err != nil {
			t.Error(err)
		}
		for _, participant := range []string{actor, peer} {
			for _, category := range []string{timer.CategorySleep, timer.CategoryAsleep} {
				if err := f.soc.timer.ReleaseLock(cleanupCtx, category, participant); err != nil {
					t.Error(err)
				}
			}
		}
	})
	if err := rooms.AddMember(ctx, casino.RoomMember{RoomID: roomID, CharacterID: peer, JoinedAt: lastAction}); err != nil {
		t.Fatal(err)
	}
	if err := rooms.UpdateRoom(ctx, room); err != nil {
		t.Fatal(err)
	}
	sleepKey := timer.PrefixTimer + timer.CategorySleep + ":" + actor
	peerSleepKey := timer.PrefixTimer + timer.CategorySleep + ":" + peer
	longerSleep := lastAction.Add(2 * time.Hour)
	if err := f.soc.timer.SetLockUntil(ctx, timer.CategorySleep, peer, longerSleep); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("peer timed write rejected")
	fault.before = func(_ context.Context, args []string) error {
		if args[0] == "SET" && args[1] == peerSleepKey {
			return failure
		}
		return nil
	}
	if err := f.misc.casino.PurgeIdleRooms(ctx); !errors.Is(err, failure) {
		t.Fatalf("sweep error=%v, want %v", err, failure)
	}
	fault.before = nil
	if detail, err := rooms.GetRoomForPurge(ctx, roomID); err != nil || len(detail.Members) != 2 {
		t.Fatalf("failed sweep roster=%+v, err=%v", detail, err)
	}
	firstDeadline, err := client.Do(ctx, client.B().Pexpiretime().Key(sleepKey).Build()).ToInt64()
	if err != nil || firstDeadline != lastAction.Add(time.Hour).UnixMilli() {
		t.Fatalf("first participant deadline=%d, err=%v, want %d", firstDeadline, err, lastAction.Add(time.Hour).UnixMilli())
	}

	f.soc.worker = scheduling.NewWorker(f.soc.schedRepo, 100*time.Millisecond, logging.Nop())
	if err := registerWorkers(f.soc, &cmbtServices{}, &miscServices{casino: f.misc.casino}); err != nil {
		t.Fatal(err)
	}
	workerCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.soc.worker.Run(workerCtx)
	}()
	defer func() {
		stop()
		<-done
	}()

	// The worker must complete without a lobby or character observation.
	watchCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	roomKey := casino.DefaultRoomKeyPrefix + roomID
	for {
		exists, err := client.Do(watchCtx, client.B().Exists().Key(roomKey).Build()).ToInt64()
		if err != nil {
			t.Fatal(err)
		}
		if exists == 0 {
			break
		}
		select {
		case <-watchCtx.Done():
			t.Fatal("worker did not remove the idle room")
		case <-tick.C:
		}
	}
	deadline, err := client.Do(ctx, client.B().Pexpiretime().Key(sleepKey).Build()).ToInt64()
	if err != nil || deadline != firstDeadline {
		t.Fatalf("retried deadline=%d, err=%v, want %d", deadline, err, firstDeadline)
	}
	peerDeadline, err := client.Do(ctx, client.B().Pexpiretime().Key(peerSleepKey).Build()).ToInt64()
	if err != nil || peerDeadline != longerSleep.UnixMilli() {
		t.Fatalf("peer deadline=%d, err=%v, want %d", peerDeadline, err, longerSleep.UnixMilli())
	}
	pc := newPlayerContext(f.core, f.soc, f.econ, f.cmbt, f.misc)
	after, err := pc.Query(ctx, actor, f.char.PlayerID)
	if err != nil || !after.Snapshot.Sleeping || after.Snapshot.CanWake || len(after.Snapshot.Activities) != 0 {
		t.Fatalf("post-timeout player context: %+v, %v", after, err)
	}
	if _, err := f.soc.home.Wake(ctx, actor); !errors.Is(err, home.ErrStillSleeping) {
		t.Fatalf("early wake=%v, want ErrStillSleeping", err)
	}
}

type valkeyCommandFault struct {
	valkeygo.Client
	before func(context.Context, []string) error
	after  func([]string) error
}

func (c *valkeyCommandFault) Do(ctx context.Context, cmd valkeygo.Completed) valkeygo.ValkeyResult {
	if c.before != nil {
		if err := c.before(ctx, cmd.Commands()); err != nil {
			return valkeygo.NewErrorResult(err)
		}
	}
	if c.after != nil {
		args := slices.Clone(cmd.Commands())
		result := c.Client.Do(ctx, cmd)
		if result.Error() != nil {
			return result
		}
		if err := c.after(args); err != nil {
			return valkeygo.NewErrorResult(err)
		}
		return result
	}
	return c.Client.Do(ctx, cmd)
}

func TestCasinoIdleSleepWakeAfterDeadline(t *testing.T) {
	failure := errors.New("timer write failed")
	for _, tc := range []struct {
		name        string
		failsBefore bool
		failsAfter  bool
		failsMarker bool
	}{
		{name: "timed write rejected", failsBefore: true},
		{name: "timed write response lost", failsAfter: true},
		{name: "wake marker rejected", failsMarker: true},
		{name: "healthy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			client := &valkeyCommandFault{Client: testutil.OpenValkey(t)}
			f := newHookWiringFixture(t, client)
			ctx, actor := t.Context(), f.char.ID
			sleepKey := timer.PrefixTimer + timer.CategorySleep + ":" + actor
			asleepKey := timer.PrefixTimer + timer.CategoryAsleep + ":" + actor
			t.Cleanup(func() {
				if err := client.Client.Do(context.WithoutCancel(ctx), client.B().Del().Key(sleepKey, asleepKey).Build()).Error(); err != nil {
					t.Error(err)
				}
			})
			client.before = func(_ context.Context, args []string) error {
				markerWrite := (args[0] == "EVAL" || args[0] == "EVALSHA") && len(args) >= 7 && args[4] == asleepKey
				if (tc.failsMarker && markerWrite) || (tc.failsBefore && args[0] == "SET" && args[1] == sleepKey) {
					return failure
				}
				return nil
			}
			client.after = func(args []string) error {
				if tc.failsAfter && args[0] == "SET" && args[1] == sleepKey {
					return failure
				}
				return nil
			}
			var wantErr error
			if tc.failsBefore || tc.failsAfter || tc.failsMarker {
				wantErr = failure
			}
			until := time.Now().Add(1200 * time.Millisecond).Truncate(time.Millisecond)
			if err := sleepIdleCasinoCharacter(ctx, f.soc.timer, actor, until); !errors.Is(err, wantErr) {
				t.Fatalf("publish error=%v, want %v", err, wantErr)
			}
			client.before, client.after = nil, nil
			wantDeadline := int64(-2)
			if !tc.failsBefore && !tc.failsMarker {
				wantDeadline = until.UnixMilli()
			}
			if deadline, err := client.Do(ctx, client.B().Pexpiretime().Key(sleepKey).Build()).ToInt64(); err != nil || deadline != wantDeadline {
				t.Fatalf("timed lock deadline=%d err=%v, want %d", deadline, err, wantDeadline)
			}
			if state, err := f.soc.home.GetSleepStatus(ctx, actor); err != nil || state.CanWake || state.Sleeping == tc.failsMarker {
				t.Fatalf("before deadline status=%+v, err=%v", state, err)
			}
			if !tc.failsMarker {
				if wake, err := f.soc.home.Wake(ctx, actor); !errors.Is(err, home.ErrStillSleeping) || wake.Recovered {
					t.Fatalf("early Wake=%+v, err=%v, want ErrStillSleeping", wake, err)
				}
			}
			<-time.After(time.Until(until) + time.Millisecond)
			if state, err := f.soc.home.GetSleepStatus(ctx, actor); err != nil || state.Sleeping || state.CanWake == tc.failsMarker {
				t.Fatalf("after deadline status=%+v, err=%v", state, err)
			}
			if wake, err := f.soc.home.Wake(ctx, actor); err != nil || wake.Recovered == tc.failsMarker {
				t.Fatalf("explicit Wake=%+v, err=%v", wake, err)
			}
			if err := sleepIdleCasinoCharacter(ctx, f.soc.timer, actor, until); err != nil {
				t.Fatal(err)
			}
			if wake, err := f.soc.home.Wake(ctx, actor); err != nil || wake.Recovered {
				t.Fatalf("Wake after elapsed retry=%+v, err=%v, want no recovery", wake, err)
			}
		})
	}
}

func TestHomeWakeBlocksWhileValkeySleepHasLessThanHalfSecond(t *testing.T) {
	client := testutil.OpenValkey(t)
	f := newHookWiringFixture(t, client)
	ctx, actor := t.Context(), f.char.ID
	if err := f.soc.timer.SetLock(ctx, timer.CategoryAsleep, actor, time.Minute); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := f.soc.timer.ReleaseLock(context.WithoutCancel(ctx), timer.CategoryAsleep, actor); err != nil {
			t.Error(err)
		}
	})
	until := time.Now().Add(450 * time.Millisecond).Truncate(time.Millisecond)
	if err := f.soc.timer.SetLockUntil(ctx, timer.CategorySleep, actor, until); err != nil {
		t.Fatal(err)
	}
	if state, err := f.soc.home.GetSleepStatus(ctx, actor); err != nil || !state.Sleeping || state.CanWake {
		t.Fatalf("while timer is live status=%+v, err=%v", state, err)
	}
	if wake, err := f.soc.home.Wake(ctx, actor); !errors.Is(err, home.ErrStillSleeping) || wake.Recovered {
		t.Fatalf("before deadline Wake=%+v, err=%v, want ErrStillSleeping", wake, err)
	}
	<-time.After(time.Until(until) + time.Millisecond)
	if wake, err := f.soc.home.Wake(ctx, actor); err != nil || !wake.Recovered {
		t.Fatalf("after deadline Wake=%+v, err=%v, want recovery", wake, err)
	}
}

func TestCasinoIdlePublicationDuringSleepObservation(t *testing.T) {
	for _, observer := range []string{"Home", "character context"} {
		t.Run(observer, func(t *testing.T) {
			client := &valkeyCommandFault{Client: testutil.OpenValkey(t)}
			f := newHookWiringFixture(t, client)
			ctx, actor := t.Context(), f.char.ID
			asleepKey := timer.PrefixTimer + timer.CategoryAsleep + ":" + actor
			t.Cleanup(func() {
				for _, category := range []string{timer.CategorySleep, timer.CategoryAsleep} {
					if err := f.soc.timer.ReleaseLock(context.WithoutCancel(ctx), category, actor); err != nil {
						t.Error(err)
					}
				}
			})
			published := false
			client.before = func(ctx context.Context, args []string) error {
				if args[0] == "EXISTS" && args[1] == asleepKey {
					published = true
					return sleepIdleCasinoCharacter(ctx, f.soc.timer, actor, time.Now().Add(time.Minute))
				}
				return nil
			}
			var canWake, sleeping bool
			if observer == "Home" {
				state, err := f.soc.home.GetSleepStatus(ctx, actor)
				if err != nil {
					t.Fatal(err)
				}
				canWake, sleeping = state.CanWake, state.Sleeping
			} else {
				pc := newPlayerContext(f.core, f.soc, f.econ, f.cmbt, f.misc)
				state, err := pc.Query(ctx, actor, f.char.PlayerID)
				if err != nil {
					t.Fatal(err)
				}
				canWake, sleeping = state.Snapshot.CanWake, state.Snapshot.Sleeping
			}
			if !published || canWake || !sleeping {
				t.Fatalf("published=%t, sleeping=%t, canWake=%t, want sleep without Wake", published, sleeping, canWake)
			}
		})
	}
}
