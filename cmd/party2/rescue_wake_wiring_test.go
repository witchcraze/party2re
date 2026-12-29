package main

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/runhost"
)

// Rescue penalty sleep ends in sleep.cgi's recovery (rescue.cgi:53-60, party.cgi:14,
// sleep.cgi:19-38), settles across interrupted retries, leaves idle rescues unchanged,
// and restores vitality via Wake before resuming/exiting a run when an owed penalty resumes in-run.
func TestRescuePenaltyWakeProductionWiring(t *testing.T) {
	t.Run("interrupted penalty settles with Wake recovery once", func(t *testing.T) {
		fault := &valkeyCommandFault{Client: newIsolatedValkeyClient(t)}
		f := newHookWiringFixture(t, fault)
		ctx := t.Context()
		actor := f.char.ID
		t.Cleanup(func() {
			cleanupCtx := context.Background()
			if err := f.soc.timer.ReleaseLock(cleanupCtx, timer.CategorySleep, actor); err != nil {
				t.Error(err)
			}
			if _, err := f.db.ExecContext(cleanupCtx, `DELETE FROM rescue_records WHERE character_id = ?`, actor); err != nil {
				t.Error(err)
			}
		})

		if _, err := f.db.ExecContext(ctx, `UPDATE characters SET hp = 5, max_hp = 30, mp = 1, max_mp = 6, tired = 40 WHERE id = ?`, actor); err != nil {
			t.Fatal(err)
		}
		if err := f.core.navigation.Save(ctx, actor, playercontext.Selection{Destination: "quest"}); err != nil {
			t.Fatal(err)
		}

		load := func() corecharacter.Character {
			t.Helper()
			c, err := f.core.charRepo.FindByID(ctx, actor)
			if err != nil {
				t.Fatal(err)
			}
			return c
		}

		sleepErr := errors.New("sleep write failed")
		fault.before = func(_ context.Context, command []string) error {
			if len(command) >= 2 && command[0] == "SET" && command[1] == timer.PrefixTimer+timer.CategorySleep+":"+actor {
				return sleepErr
			}
			return nil
		}
		if _, err := f.misc.rescue.EmergencyRescue(ctx, actor, "stuck", time.Now().UTC()); !errors.Is(err, sleepErr) {
			t.Fatalf("interrupted rescue = %v, want %v", err, sleepErr)
		}
		if inTown, err := f.core.navigation.InTown(ctx, actor); err != nil || !inTown {
			t.Fatalf("interrupted rescue did not reset the scene first: %v", err)
		}
		if c := load(); c.PendingWake || c.Stats.HP != 5 || c.Tired != 40 {
			t.Fatalf("interrupted rescue mutated character before sleep published: %+v", c)
		}
		if woke, err := f.soc.home.Wake(ctx, actor); err != nil || woke.Recovered {
			t.Fatalf("wake before settlement = %+v %v", woke, err)
		}

		fault.before = nil
		if _, err := f.misc.rescue.EmergencyRescue(ctx, actor, "retry", time.Now().UTC()); err != nil {
			t.Fatalf("retry rescue = %v", err)
		}
		if c := load(); !c.PendingWake || c.Stats.HP != 5 || c.Tired != 40 {
			t.Fatalf("after rescue settlement: %+v", c)
		}
		if _, err := f.soc.home.Wake(ctx, actor); !errors.Is(err, home.ErrStillSleeping) {
			t.Fatalf("early wake = %v, want ErrStillSleeping", err)
		}

		if err := f.soc.timer.ReleaseLock(ctx, timer.CategorySleep, actor); err != nil {
			t.Fatal(err)
		}
		if state, err := f.soc.home.GetSleepStatus(ctx, actor); err != nil || state.Sleeping || !state.CanWake {
			t.Fatalf("after sleep ends: %+v %v", state, err)
		}
		woke, err := f.soc.home.Wake(ctx, actor)
		if err != nil || !woke.Recovered {
			t.Fatalf("wake = %+v %v", woke, err)
		}
		if c := load(); c.PendingWake || c.Stats.HP != 30 || c.Stats.MP != 6 || c.Tired != 0 {
			t.Fatalf("after wake: %+v", c)
		}
		if again, err := f.soc.home.Wake(ctx, actor); err != nil || again.Recovered {
			t.Fatalf("second wake = %+v %v", again, err)
		}
	})

	t.Run("idle rescue changes nothing", func(t *testing.T) {
		f := newHookWiringFixture(t, newIsolatedValkeyClient(t))
		ctx := t.Context()
		actor := f.char.ID
		if _, err := f.db.ExecContext(ctx, `UPDATE characters SET hp = 5, max_hp = 30, mp = 1, max_mp = 6, tired = 40 WHERE id = ?`, actor); err != nil {
			t.Fatal(err)
		}
		rec, err := f.misc.rescue.EmergencyRescue(ctx, actor, "idle", time.Now().UTC())
		if err != nil || rec.ID != "" || rec.PenaltySeconds != 0 {
			t.Fatalf("idle rescue = %+v %v", rec, err)
		}
		if state, err := f.soc.home.GetSleepStatus(ctx, actor); err != nil || state.Sleeping || state.CanWake {
			t.Fatalf("idle rescue sleep state = %+v %v", state, err)
		}
		if woke, err := f.soc.home.Wake(ctx, actor); err != nil || woke.Recovered {
			t.Fatalf("idle rescue wake = %+v %v", woke, err)
		}
		c, err := f.core.charRepo.FindByID(ctx, actor)
		if err != nil || c.PendingWake || c.Stats.HP != 5 || c.Stats.MP != 1 || c.Tired != 40 {
			t.Fatalf("idle rescue mutated character: %+v %v", c, err)
		}
	})

	t.Run("administrator unstuck leaves the realm and the saved scene without sleep", func(t *testing.T) {
		f := newHookWiringFixture(t, newIsolatedValkeyClient(t))
		ctx := t.Context()
		actor := f.char.ID
		if _, err := f.db.ExecContext(ctx, `UPDATE characters SET god_visit = ? WHERE id = ?`, corecharacter.GodVisitHeaven, actor); err != nil {
			t.Fatal(err)
		}
		// The subject no longer exists.
		saved := playercontext.Selection{Destination: "guild", Subject: playercontext.Subject{Kind: "guild", ID: "gone"}}
		if err := f.core.navigation.Save(ctx, actor, saved); err != nil {
			t.Fatal(err)
		}
		if err := f.misc.rescue.Unstuck(ctx, actor); err != nil {
			t.Fatal(err)
		}
		observed, err := newPlayerContext(f.core, f.soc, f.econ, f.cmbt, f.misc, 0).Query(ctx, actor, f.char.PlayerID)
		if err != nil || observed.Snapshot.LocationID != playercontext.LocationTown || observed.Snapshot.Sleeping || observed.Snapshot.Character.GodVisit != "" {
			t.Fatalf("after unstuck: %+v %v", observed.Snapshot, err)
		}
	})

	t.Run("resuming owed penalty in a run recovers vitality via Wake then exits cleanly", func(t *testing.T) {
		fault := &valkeyCommandFault{Client: newIsolatedValkeyClient(t)}
		f := newHookWiringFixture(t, fault)
		ctx := t.Context()
		actor := f.char.ID
		var runID string
		t.Cleanup(func() {
			cleanupCtx := context.Background()
			if err := f.soc.timer.ReleaseLock(cleanupCtx, timer.CategorySleep, actor); err != nil {
				t.Error(err)
			}
			if _, err := f.db.ExecContext(cleanupCtx, `DELETE FROM rescue_records WHERE character_id = ?`, actor); err != nil {
				t.Error(err)
			}
			if runID != "" {
				if _, err := f.db.ExecContext(cleanupCtx, `DELETE FROM runs WHERE run_id = ?`, runID); err != nil {
					t.Error(err)
				}
			}
		})

		if _, err := f.db.ExecContext(ctx, `UPDATE characters SET hp = 5, max_hp = 30, mp = 1, max_mp = 6, tired = 40 WHERE id = ?`, actor); err != nil {
			t.Fatal(err)
		}
		if err := f.core.navigation.Save(ctx, actor, playercontext.Selection{Destination: "quest"}); err != nil {
			t.Fatal(err)
		}
		sleepErr := errors.New("sleep write failed")
		fault.before = func(_ context.Context, command []string) error {
			if len(command) >= 2 && command[0] == "SET" && command[1] == timer.PrefixTimer+timer.CategorySleep+":"+actor {
				return sleepErr
			}
			return nil
		}
		if _, err := f.misc.rescue.EmergencyRescue(ctx, actor, "stuck", time.Now().UTC()); !errors.Is(err, sleepErr) {
			t.Fatalf("interrupted rescue = %v, want %v", err, sleepErr)
		}
		fault.before = nil

		// The actor walks back to the quest counter and enters a normal run while the owed rescue record is still unconfirmed.
		if err := f.core.navigation.Save(ctx, actor, playercontext.Selection{Destination: "quest"}); err != nil {
			t.Fatal(err)
		}
		entry, err := f.cmbt.normal.Enroll(ctx, f.char.PlayerID, id.New(), runhost.Admission{
			ActorID: actor, Name: questName("InRunResume"), StageID: adventure.StarterAdventure, Mode: adventure.CrawlModeNormal, Speed: 18,
		})
		if err != nil {
			t.Fatalf("enroll normal run: %v", err)
		}
		runID = entry.Command.RunID

		// Resuming the owed penalty applies both the sleep timer and PendingWake.
		if _, err := f.misc.rescue.EmergencyRescue(ctx, actor, "resume in run", time.Now().UTC()); err != nil {
			t.Fatalf("in-run rescue resume = %v", err)
		}
		c, err := f.core.charRepo.FindByID(ctx, actor)
		if err != nil || !c.PendingWake || c.Stats.HP != 5 || c.Stats.MP != 1 || c.Tired != 40 {
			t.Fatalf("in-run resume must set PendingWake without early recovery: %+v %v", c, err)
		}

		pc := newPlayerContext(f.core, f.soc, f.econ, f.cmbt, f.misc, 0)
		observed, err := pc.Query(ctx, actor, f.char.PlayerID)
		if err != nil {
			t.Fatalf("query sleeping context: %v", err)
		}
		if observed.Snapshot.LocationID != "sleep" || !observed.Snapshot.Sleeping || observed.Snapshot.CanWake ||
			slices.Contains(observed.AvailableActions, "run_operation") || slices.Contains(observed.AvailableActions, "run_exit") {
			t.Fatalf("sleeping in-run context = %+v actions=%v", observed.Snapshot, observed.AvailableActions)
		}

		// Once the owed sleep expires, home_wake is offered and restores vitality before resuming the run.
		if err := f.soc.timer.ReleaseLock(ctx, timer.CategorySleep, actor); err != nil {
			t.Fatal(err)
		}
		observed, err = pc.Query(ctx, actor, f.char.PlayerID)
		if err != nil {
			t.Fatalf("query wakeable context: %v", err)
		}
		if observed.Snapshot.LocationID != "sleep" || !observed.Snapshot.CanWake ||
			!slices.Contains(observed.AvailableActions, "home_wake") ||
			slices.Contains(observed.AvailableActions, "run_operation") || slices.Contains(observed.AvailableActions, "run_exit") {
			t.Fatalf("wakeable in-run context = %+v actions=%v", observed.Snapshot, observed.AvailableActions)
		}

		woke, err := f.soc.home.Wake(ctx, actor)
		if err != nil || !woke.Recovered {
			t.Fatalf("in-run wake = %+v %v", woke, err)
		}
		c, err = f.core.charRepo.FindByID(ctx, actor)
		if err != nil || c.PendingWake || c.Stats.HP != 30 || c.Stats.MP != 6 || c.Tired != 0 {
			t.Fatalf("after in-run wake: %+v %v", c, err)
		}

		observed, err = pc.Query(ctx, actor, f.char.PlayerID)
		if err != nil {
			t.Fatalf("query resumed run context: %v", err)
		}
		if observed.Snapshot.LocationID != "adventure" || observed.Snapshot.Sleeping || observed.Snapshot.CanWake ||
			!slices.Contains(observed.AvailableActions, "run_operation") || !slices.Contains(observed.AvailableActions, "run_exit") {
			t.Fatalf("resumed run context = %+v actions=%v", observed.Snapshot, observed.AvailableActions)
		}
		if _, err := f.cmbt.normal.Command(ctx, runhost.Command{
			PlayerID: f.char.PlayerID, ActorID: actor, RunID: runID, ID: id.New(), Version: entry.Version, Action: "exit",
		}); err != nil {
			t.Fatalf("exit run after in-run penalty sleep: %v", err)
		}
	})
}
