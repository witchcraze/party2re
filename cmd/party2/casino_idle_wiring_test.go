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
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/scheduling"
	"github.com/witchcraze/party2re/internal/testutil"
	vk "github.com/witchcraze/party2re/internal/valkey"
)

func createAdditionalTestCharacter(t *testing.T, f hookWiringFixture) corecharacter.Character {
	t.Helper()
	char, err := database.CreateTestCharacter(t.Context(), f.db, "")
	if err != nil {
		t.Fatal(err)
	}
	players, err := database.NewPlayerRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		if err := f.core.charRepo.Delete(cleanupCtx, char.ID); err != nil {
			t.Error(err)
			return
		}
		if err := players.Delete(cleanupCtx, char.PlayerID); err != nil {
			t.Error(err)
		}
	})
	return char
}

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

	// Ensure actor.ID < peer.ID so LockInOrder publishes actor before failing on peer.
	other := createAdditionalTestCharacter(t, f)
	actorChar, peerChar := f.char, other
	if actorChar.ID > peerChar.ID {
		actorChar, peerChar = peerChar, actorChar
	}
	elapsedChar := createAdditionalTestCharacter(t, f)
	spectatorChar := createAdditionalTestCharacter(t, f)

	roomID := id.New()
	actor, peer, elapsed, spectator := actorChar.ID, peerChar.ID, elapsedChar.ID, spectatorChar.ID
	lastAction := time.Now().Add(-35 * time.Minute)
	elapsedAction := time.Now().Add(-65 * time.Minute)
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
		for _, participant := range []string{actor, peer, elapsed, spectator} {
			for _, category := range []string{timer.CategorySleep, timer.CategoryAsleep} {
				if err := f.soc.timer.ReleaseLock(cleanupCtx, category, participant); err != nil {
					t.Error(err)
				}
			}
		}
	})
	for _, m := range []casino.RoomMember{
		{RoomID: roomID, CharacterID: peer, JoinedAt: lastAction},
		{RoomID: roomID, CharacterID: elapsed, JoinedAt: elapsedAction, LastActionAt: elapsedAction},
		{RoomID: roomID, CharacterID: spectator, IsSpectator: true, JoinedAt: lastAction},
	} {
		if err := rooms.AddMember(ctx, m); err != nil {
			t.Fatal(err)
		}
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

	// Failure between participants rolls back SQL pending_wake for everyone.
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
	if detail, err := rooms.GetRoomForPurge(ctx, roomID); err != nil || len(detail.Members) != 4 {
		t.Fatalf("failed sweep roster=%+v, err=%v", detail, err)
	}
	for _, cid := range []string{actor, peer, elapsed, spectator} {
		c, err := f.core.charRepo.FindByID(ctx, cid)
		if err != nil {
			t.Fatal(err)
		}
		if c.PendingWake {
			t.Fatalf("participant %s had PendingWake committed after failed sweep", cid)
		}
	}
	if wake, err := f.soc.home.Wake(ctx, elapsed); err != nil || wake.Recovered {
		t.Fatalf("elapsed wake after failed sweep=%+v, err=%v, want no recovery", wake, err)
	}
	firstDeadline, err := client.Do(ctx, client.B().Pexpiretime().Key(sleepKey).Build()).ToInt64()
	if err != nil || firstDeadline != lastAction.Add(time.Hour).UnixMilli() {
		t.Fatalf("first participant deadline=%d, err=%v, want %d", firstDeadline, err, lastAction.Add(time.Hour).UnixMilli())
	}

	soc := *f.soc
	soc.guild = nil // The daily decay would change every guild in the shared database.
	soc.worker = scheduling.NewWorker(soc.schedRepo, 100*time.Millisecond, logging.Nop())
	if err := registerWorkers(&soc, &cmbtServices{}, &miscServices{casino: f.misc.casino}); err != nil {
		t.Fatal(err)
	}
	workerCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		soc.worker.Run(workerCtx)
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

	// Unexpired participants retain their sleep deadlines and cannot Wake early.
	deadline, err := client.Do(ctx, client.B().Pexpiretime().Key(sleepKey).Build()).ToInt64()
	if err != nil || deadline != firstDeadline {
		t.Fatalf("retried deadline=%d, err=%v, want %d", deadline, err, firstDeadline)
	}
	peerDeadline, err := client.Do(ctx, client.B().Pexpiretime().Key(peerSleepKey).Build()).ToInt64()
	if err != nil || peerDeadline != longerSleep.UnixMilli() {
		t.Fatalf("peer deadline=%d, err=%v, want %d", peerDeadline, err, longerSleep.UnixMilli())
	}
	pc := newPlayerContext(f.core, f.soc, f.econ, f.cmbt, f.misc)
	after, err := pc.Query(ctx, actor, actorChar.PlayerID)
	if err != nil || !after.Snapshot.Sleeping || after.Snapshot.CanWake || len(after.Snapshot.Activities) != 0 {
		t.Fatalf("post-timeout player context: %+v, %v", after, err)
	}
	if _, err := f.soc.home.Wake(ctx, actor); !errors.Is(err, home.ErrStillSleeping) {
		t.Fatalf("early wake actor=%v, want ErrStillSleeping", err)
	}
	if _, err := f.soc.home.Wake(ctx, peer); !errors.Is(err, home.ErrStillSleeping) {
		t.Fatalf("early wake peer=%v, want ErrStillSleeping", err)
	}

	// Elapsed participant can Wake immediately once the room is removed.
	if state, err := f.soc.home.GetSleepStatus(ctx, elapsed); err != nil || state.Sleeping || !state.CanWake {
		t.Fatalf("elapsed sleep status=%+v, err=%v, want CanWake", state, err)
	}
	if wake, err := f.soc.home.Wake(ctx, elapsed); err != nil || !wake.Recovered {
		t.Fatalf("elapsed wake=%+v, err=%v, want recovery", wake, err)
	}

	// Spectator is unaffected.
	if state, err := f.soc.home.GetSleepStatus(ctx, spectator); err != nil || state.Sleeping || state.CanWake {
		t.Fatalf("spectator sleep status=%+v, err=%v, want unaffected", state, err)
	}
	if wake, err := f.soc.home.Wake(ctx, spectator); err != nil || wake.Recovered {
		t.Fatalf("spectator wake=%+v, err=%v, want no recovery", wake, err)
	}

	// Losing Valkey after room removal does not lose the SQL recovery obligation.
	if err := client.Do(ctx, client.B().Del().Key(sleepKey).Build()).Error(); err != nil {
		t.Fatal(err)
	}
	if state, err := f.soc.home.GetSleepStatus(ctx, actor); err != nil || state.Sleeping || !state.CanWake {
		t.Fatalf("actor status after Valkey loss=%+v, err=%v, want CanWake", state, err)
	}
	if wake, err := f.soc.home.Wake(ctx, actor); err != nil || !wake.Recovered {
		t.Fatalf("actor wake after Valkey loss=%+v, err=%v, want recovery", wake, err)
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
