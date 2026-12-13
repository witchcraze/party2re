package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/exile"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/runhost"
)

type exileWakeFixture struct {
	hookWiringFixture
	fault *valkeyCommandFault
}

func newExileWakeFixture(t *testing.T) exileWakeFixture {
	t.Helper()
	if os.Getenv("PARTY2_DB_DSN") == "" || os.Getenv("PARTY2_VALKEY_ADDR") == "" {
		t.Skip("requires MariaDB and Valkey")
	}
	tables, err := scenarioBaseTables()
	if err != nil {
		t.Fatal(err)
	}
	db := database.CreateTestDatabase(t, tables...)
	fault := &valkeyCommandFault{Client: newIsolatedValkeyClient(t)}
	core, err := newCoreServices(db, fault)
	if err != nil {
		t.Fatal(err)
	}
	econ, err := newEconServices(db, core)
	if err != nil {
		t.Fatal(err)
	}
	soc, err := newSocServices(db, core, econ, fault, logging.Nop())
	if err != nil {
		t.Fatal(err)
	}
	misc, err := newMiscServices(db, core, soc, econ, fault)
	if err != nil {
		t.Fatal(err)
	}
	cmbt, err := newCmbtServices(db, core, soc, econ, misc, fault)
	if err != nil {
		t.Fatal(err)
	}
	econ.initStore(core, soc.guildRepo, soc.timer, fault, storeDelivery{econ.depotRepo, soc.home, core.itemCatalog})
	wireHooks(core, cmbt, econ, misc, soc)

	if _, err := db.ExecContext(t.Context(), `INSERT IGNORE INTO exile_board (id, updated_at) VALUES ('global', ?)`, time.Now().UTC().Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	return exileWakeFixture{
		hookWiringFixture: hookWiringFixture{db: db, core: core, econ: econ, soc: soc, misc: misc, cmbt: cmbt},
		fault:             fault,
	}
}

func (f exileWakeFixture) newChar(t *testing.T, prefix string, jobLevel int) corecharacter.Character {
	t.Helper()
	ctx := t.Context()
	c, err := database.CreateTestCharacterWithFunds(ctx, f.db, prefix+"_"+id.New()[:6], 1000)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecContext(ctx, `UPDATE characters SET job_level = ? WHERE id = ?`, jobLevel, c.ID); err != nil {
		t.Fatal(err)
	}
	c.JobLevel = jobLevel
	return c
}

func (f exileWakeFixture) load(t *testing.T, id string) corecharacter.Character {
	t.Helper()
	c, err := f.core.charRepo.FindByID(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestExileVerdictWakeProductionWiring(t *testing.T) {
	t.Run("verdict sleep projects pending_wake after timer confirmation and recovers vitality once", func(t *testing.T) {
		f := newExileWakeFixture(t)
		ctx := t.Context()
		now := time.Now().UTC().Truncate(time.Second)

		app := f.newChar(t, "ExApp", exile.MinJobLevel)
		target := f.newChar(t, "ExTgt", 0)
		other := f.newChar(t, "ExOth", 0)
		voters := make([]corecharacter.Character, 11)
		for i := range voters {
			voters[i] = f.newChar(t, fmt.Sprintf("ExV%02d", i), exile.MinJobLevel)
		}

		if _, err := f.db.ExecContext(ctx, `UPDATE characters SET hp = 5, max_hp = 30, mp = 1, max_mp = 6, tired = 40 WHERE id IN (?, ?)`, target.ID, app.ID); err != nil {
			t.Fatal(err)
		}

		if _, err := f.soc.exile.Petition(ctx, app.ID, target.Name, "test", now); err != nil {
			t.Fatal(err)
		}
		for i := range 8 {
			if _, err := f.soc.exile.Vote(ctx, voters[i].ID, target.Name, true, now); err != nil {
				t.Fatal(err)
			}
		}

		sleepErr := errors.New("sleep write failed")
		f.fault.before = func(_ context.Context, command []string) error {
			if len(command) >= 2 && command[0] == "SET" && command[1] == timer.PrefixTimer+timer.CategorySleep+":"+target.ID {
				return sleepErr
			}
			return nil
		}
		res, err := f.soc.exile.Vote(ctx, voters[8].ID, target.Name, true, now)
		if err != nil || res.Verdict != exile.VerdictGuilty {
			t.Fatalf("guilty verdict = %+v %v", res, err)
		}
		if c := f.load(t, target.ID); c.PendingWake {
			t.Fatalf("PendingWake set before sleep timer published: %+v", c)
		}
		if woke, err := f.soc.home.Wake(ctx, target.ID); err != nil || woke.Recovered {
			t.Fatalf("wake before sleep publication = %+v %v", woke, err)
		}

		// Retry on next board command confirms sleep and sets PendingWake.
		f.fault.before = nil
		if _, err := f.soc.exile.Petition(ctx, voters[10].ID, other.Name, "retry", now.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		if c := f.load(t, target.ID); !c.PendingWake || c.Stats.HP != 5 || c.Tired != 40 {
			t.Fatalf("after sentence projection: %+v", c)
		}
		if _, err := f.soc.home.Wake(ctx, target.ID); !errors.Is(err, home.ErrStillSleeping) {
			t.Fatalf("early wake = %v, want ErrStillSleeping", err)
		}

		if err := f.soc.timer.ReleaseLock(ctx, timer.CategorySleep, target.ID); err != nil {
			t.Fatal(err)
		}
		if status, err := f.soc.home.GetSleepStatus(ctx, target.ID); err != nil || status.Sleeping || !status.CanWake {
			t.Fatalf("after sleep ends: %+v %v", status, err)
		}
		woke, err := f.soc.home.Wake(ctx, target.ID)
		if err != nil || !woke.Recovered {
			t.Fatalf("wake = %+v %v", woke, err)
		}
		if c := f.load(t, target.ID); c.PendingWake || c.Stats.HP != 30 || c.Stats.MP != 6 || c.Tired != 0 {
			t.Fatalf("after wake: %+v", c)
		}
		if again, err := f.soc.home.Wake(ctx, target.ID); err != nil || again.Recovered {
			t.Fatalf("second wake = %+v %v", again, err)
		}

		// Acquittal sets PendingWake on the applicant, and an already-elapsed
		// sentence row sets PendingWake without publishing an active sleep lock.
		if _, err := f.soc.exile.Petition(ctx, app.ID, target.Name, "acquittal", now.Add(2*time.Minute)); err != nil {
			t.Fatal(err)
		}
		for i := range 9 {
			if _, err := f.soc.exile.Vote(ctx, voters[i].ID, target.Name, false, now.Add(2*time.Minute)); err != nil {
				t.Fatal(err)
			}
		}
		res, err = f.soc.exile.Vote(ctx, voters[9].ID, target.Name, false, now.Add(2*time.Minute))
		if err != nil || res.Verdict != exile.VerdictAcquitted {
			t.Fatalf("acquittal verdict = %+v %v", res, err)
		}
		if c := f.load(t, app.ID); !c.PendingWake {
			t.Fatalf("acquittal missing PendingWake: %+v", c)
		}
		if err := f.soc.timer.ReleaseLock(ctx, timer.CategorySleep, app.ID); err != nil {
			t.Fatal(err)
		}
		if woke, err := f.soc.home.Wake(ctx, app.ID); err != nil || !woke.Recovered {
			t.Fatalf("applicant wake = %+v %v", woke, err)
		}

		// Elapsed sentence projected directly via SaveSentence + next board command.
		if _, err := f.db.ExecContext(ctx, `UPDATE characters SET hp = 4, max_hp = 30, mp = 2, max_mp = 6, tired = 55 WHERE id = ?`, other.ID); err != nil {
			t.Fatal(err)
		}
		if err := f.soc.exileRepo.SaveSentence(ctx, exile.Sentence{CharacterID: other.ID, SleepUntil: now.Add(-time.Minute)}); err != nil {
			t.Fatal(err)
		}
		if _, err := f.soc.exile.Vote(ctx, voters[0].ID, other.Name, true, now.Add(3*time.Minute)); err != nil {
			t.Fatal(err)
		}
		if c := f.load(t, other.ID); !c.PendingWake {
			t.Fatalf("elapsed sentence missing PendingWake: %+v", c)
		}
		if woke, err := f.soc.home.Wake(ctx, other.ID); err != nil || !woke.Recovered {
			t.Fatalf("elapsed sentence wake = %+v %v", woke, err)
		}
		if c := f.load(t, other.ID); c.PendingWake || c.Stats.HP != 30 || c.Stats.MP != 6 || c.Tired != 0 {
			t.Fatalf("elapsed sentence after wake: %+v", c)
		}
	})

	t.Run("verdict sleep during active normal run preempts actions and wakes back into run", func(t *testing.T) {
		f := newExileWakeFixture(t)
		ctx := t.Context()
		now := time.Now().UTC().Truncate(time.Second)

		app := f.newChar(t, "ExRunApp", exile.MinJobLevel)
		target := f.newChar(t, "ExRunTgt", 0)
		voters := make([]corecharacter.Character, 9)
		for i := range voters {
			voters[i] = f.newChar(t, fmt.Sprintf("ExRV%02d", i), exile.MinJobLevel)
		}

		entry, err := f.cmbt.normal.Enroll(ctx, target.PlayerID, id.New(), runhost.Admission{
			ActorID: target.ID, Name: "ExileRun", StageID: adventure.StarterAdventure, Mode: adventure.CrawlModeNormal, Speed: 18,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.db.ExecContext(ctx, `UPDATE characters SET hp = 5, max_hp = 30, mp = 1, max_mp = 6, tired = 40 WHERE id = ?`, target.ID); err != nil {
			t.Fatal(err)
		}

		if _, err := f.soc.exile.Petition(ctx, app.ID, target.Name, "disrupting", now); err != nil {
			t.Fatal(err)
		}
		for i := range 8 {
			if _, err := f.soc.exile.Vote(ctx, voters[i].ID, target.Name, true, now); err != nil {
				t.Fatal(err)
			}
		}
		res, err := f.soc.exile.Vote(ctx, voters[8].ID, target.Name, true, now)
		if err != nil || res.Verdict != exile.VerdictGuilty {
			t.Fatalf("guilty verdict = %+v %v", res, err)
		}

		// Run remains enrolled, but sleep preempts observation and blocks run_operation/run_exit.
		if run, err := f.cmbt.normal.ObserveRun(ctx, target.PlayerID, target.ID); err != nil || run == nil {
			t.Fatalf("run cancelled unexpectedly: %+v %v", run, err)
		}
		pc := newPlayerContext(f.core, f.soc, f.econ, f.cmbt, f.misc)
		observed, err := pc.Query(ctx, target.ID, target.PlayerID)
		if err != nil {
			t.Fatal(err)
		}
		if observed.Snapshot.LocationID != "sleep" || !observed.Snapshot.Sleeping || observed.Snapshot.CanWake ||
			slices.Contains(observed.AvailableActions, "run_operation") || slices.Contains(observed.AvailableActions, "run_exit") {
			t.Fatalf("sleeping in-run context = %+v actions=%v", observed.Snapshot, observed.AvailableActions)
		}

		// Once sleep duration ends while the run is still active, home_wake is offered and succeeds in-run.
		if err := f.soc.timer.ReleaseLock(ctx, timer.CategorySleep, target.ID); err != nil {
			t.Fatal(err)
		}
		observed, err = pc.Query(ctx, target.ID, target.PlayerID)
		if err != nil {
			t.Fatal(err)
		}
		if observed.Snapshot.LocationID != "sleep" || !observed.Snapshot.CanWake ||
			!slices.Contains(observed.AvailableActions, "home_wake") ||
			slices.Contains(observed.AvailableActions, "run_operation") || slices.Contains(observed.AvailableActions, "run_exit") {
			t.Fatalf("wakeable in-run context = %+v actions=%v", observed.Snapshot, observed.AvailableActions)
		}

		woke, err := f.soc.home.Wake(ctx, target.ID)
		if err != nil || !woke.Recovered {
			t.Fatalf("in-run wake = %+v %v", woke, err)
		}
		if c := f.load(t, target.ID); c.PendingWake || c.Stats.HP != 30 || c.Stats.MP != 6 || c.Tired != 0 {
			t.Fatalf("after in-run wake: %+v", c)
		}

		observed, err = pc.Query(ctx, target.ID, target.PlayerID)
		if err != nil {
			t.Fatal(err)
		}
		if observed.Snapshot.LocationID != "adventure" || observed.Snapshot.Sleeping ||
			!slices.Contains(observed.AvailableActions, "run_operation") || !slices.Contains(observed.AvailableActions, "run_exit") {
			t.Fatalf("resumed run context = %+v actions=%v", observed.Snapshot, observed.AvailableActions)
		}
		if _, err := f.cmbt.normal.Command(ctx, runhost.Command{
			PlayerID: target.PlayerID, ActorID: target.ID, RunID: entry.Command.RunID, ID: id.New(), Version: entry.Version, Action: "exit",
		}); err != nil {
			t.Fatalf("exit resumed run: %v", err)
		}
	})
}
