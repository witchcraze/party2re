package main

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/scheduling"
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
	f := newHookWiringFixture(t, client)
	ctx := t.Context()
	rooms, err := casino.NewValkeyRoomRepository(client)
	if err != nil {
		t.Fatal(err)
	}
	roomID, actor := id.New(), f.char.ID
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
		for _, category := range []string{timer.CategorySleep, timer.CategoryAsleep} {
			if err := f.soc.timer.ReleaseLock(cleanupCtx, category, actor); err != nil {
				t.Error(err)
			}
		}
	})

	f.soc.worker = scheduling.NewWorker(f.soc.schedRepo, 20*time.Millisecond, logging.Nop())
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
	sleepKey := timer.PrefixTimer + timer.CategorySleep + ":" + actor
	deadline, err := client.Do(ctx, client.B().Pexpiretime().Key(sleepKey).Build()).ToInt64()
	if err != nil || deadline != lastAction.Add(time.Hour).UnixMilli() {
		t.Fatalf("sleep deadline=%d err=%v, want %d", deadline, err, lastAction.Add(time.Hour).UnixMilli())
	}
	pc := newPlayerContext(f.core, f.soc, f.econ, f.cmbt, f.misc)
	after, err := pc.Query(ctx, actor, f.char.PlayerID)
	if err != nil || !after.Snapshot.Sleeping || after.Snapshot.CanWake || len(after.Snapshot.Activities) != 0 {
		t.Fatalf("post-timeout player context: %+v, %v", after, err)
	}
	if _, err := f.soc.home.Wake(ctx, actor); !errors.Is(err, home.ErrStillSleeping) {
		t.Fatalf("early wake=%v, want ErrStillSleeping", err)
	}
	if err := f.soc.timer.ReleaseLock(ctx, timer.CategorySleep, actor); err != nil {
		t.Fatal(err)
	}
	if state, err := f.soc.home.GetSleepStatus(ctx, actor); err != nil || state.Sleeping || !state.CanWake {
		t.Fatalf("elapsed timer state=%+v err=%v, want explicit Wake", state, err)
	}
	if wake, err := f.soc.home.Wake(ctx, actor); err != nil || !wake.Recovered {
		t.Fatalf("explicit Wake failed: %+v %v", wake, err)
	}
}
