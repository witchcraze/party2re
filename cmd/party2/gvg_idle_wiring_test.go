package main

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/scheduling"
)

// An idle GvG waiting room puts its members to sleep once (quest.cgi:172–184),
// even when a sweep stops before or after its commit and a member has already
// woken before the worker finishes it.
func TestGvGIdleTimeoutProductionWiring(t *testing.T) {
	fault := &valkeyCommandFault{Client: newIsolatedValkeyClient(t)}
	f := newHookWiringFixture(t, fault)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	peer, err := database.CreateTestCharacter(ctx, f.db, "")
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, f.db, peer)
	actors := []string{f.char.ID, peer.ID}
	slices.Sort(actors)
	for _, actor := range actors {
		if _, err := f.db.ExecContext(ctx, `UPDATE characters SET hp = 5, max_hp = 30, mp = 1, max_mp = 6, tired = 40 WHERE id = ?`, actor); err != nil {
			t.Fatal(err)
		}
	}

	rooms, err := gvg.NewValkeyRoomRepository(fault)
	if err != nil {
		t.Fatal(err)
	}
	idleSince := time.Now().UTC().Add(-31 * time.Minute)
	room := gvg.GvGRoom{ID: id.New(), Name: "Idle", LeaderCharacterID: actors[0], MaxMembers: 4, TargetWins: 1, Status: gvg.StatusRecruiting, CreatedAt: idleSince, UpdatedAt: idleSince}
	var members []gvg.GvGMember
	// A member deleted while waiting must not block the others' penalty.
	for i, actor := range append(slices.Clone(actors), id.New()) {
		members = append(members, gvg.GvGMember{RoomID: room.ID, CharacterID: actor, JoinID: id.New(), IsLeader: i == 0, JoinedAt: idleSince})
	}
	if err := rooms.SaveRoom(ctx, room, members); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := f.db.ExecContext(context.Background(), `DELETE FROM runs WHERE run_id = ?`, f.cmbt.gvgRuns.ID("party:"+room.ID)); err != nil {
			t.Error(err)
		}
	})
	load := func(actor string) corecharacter.Character {
		t.Helper()
		c, err := f.core.charRepo.FindByID(ctx, actor)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	deadline := func(actor string) int64 {
		t.Helper()
		ms, err := fault.Do(ctx, fault.B().Pexpiretime().Key(timer.PrefixTimer+timer.CategorySleep+":"+actor).Build()).AsInt64()
		if err != nil {
			t.Fatal(err)
		}
		return ms
	}
	interrupt := func(command, key string) {
		t.Helper()
		lost := errors.New(command + " failed")
		fault.before = func(_ context.Context, args []string) error {
			if len(args) >= 2 && args[0] == command && args[1] == key {
				return lost
			}
			return nil
		}
		if err := f.cmbt.gvg.SweepIdle(ctx); !errors.Is(err, lost) {
			t.Fatalf("interrupted sweep = %v", err)
		}
		fault.before = nil
		if _, err := rooms.GetRoom(ctx, room.ID); err != nil {
			t.Fatalf("interrupted sweep lost the retry evidence: %v", err)
		}
	}

	interrupt("SET", timer.PrefixTimer+timer.CategorySleep+":"+actors[1])
	for _, actor := range actors {
		if load(actor).PendingWake {
			t.Fatalf("%s owes a wake before every sleep was published", actor)
		}
	}
	if err := f.cmbt.gvg.RenewRoom(ctx, room.ID, actors[0], nil); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatalf("renewed a room being removed: %v", err)
	}
	until := deadline(actors[0])

	interrupt("DEL", gvg.DefaultRoomKeyPrefix+room.ID)
	for _, actor := range actors {
		if c := load(actor); !c.PendingWake || c.Stats.HP != 5 || c.Tired != 40 || deadline(actor) != until {
			t.Fatalf("%s after the commit: %+v, deadline %d, want %d", actor, c, deadline(actor), until)
		}
		if _, err := f.soc.home.Wake(ctx, actor); !errors.Is(err, home.ErrStillSleeping) {
			t.Fatalf("early wake = %v", err)
		}
		if err := f.soc.timer.ReleaseLock(ctx, timer.CategorySleep, actor); err != nil {
			t.Fatal(err)
		}
		if woke, err := f.soc.home.Wake(ctx, actor); err != nil || !woke.Recovered || woke.Character.Stats.HP != 30 {
			t.Fatalf("wake = %+v %v", woke, err)
		}
	}

	soc := *f.soc
	soc.guild = nil // The daily decay would change every guild in the shared database.
	soc.worker = scheduling.NewWorker(soc.schedRepo, 50*time.Millisecond, logging.Nop())
	if err := registerWorkers(&soc, &cmbtServices{gvg: f.cmbt.gvg}, &miscServices{}); err != nil {
		t.Fatal(err)
	}
	workerCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		soc.worker.Run(workerCtx)
	}()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		_, err := rooms.GetRoom(ctx, room.ID)
		if errors.Is(err, gvg.ErrRoomNotFound) {
			break
		}
		select {
		case <-ctx.Done():
			stop()
			<-done
			t.Fatalf("the worker did not finish the sweep: %v", err)
		case <-tick.C:
		}
	}
	stop()
	<-done
	for _, actor := range actors {
		if again, err := f.soc.home.Wake(ctx, actor); err != nil || again.Recovered {
			t.Fatalf("second wake = %+v %v", again, err)
		}
		if remaining := deadline(actor); remaining > 0 {
			t.Fatalf("%s was put to sleep again until %d", actor, remaining)
		}
	}
}
