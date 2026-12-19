package adventure_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type normalBlessings struct {
	values map[string]battle.Blessing
	err    error
	actor  string
	cancel context.CancelFunc
}

func (b *normalBlessings) GetActiveBlessing(_ context.Context, actor string) (battle.Blessing, error) {
	b.actor = actor
	if b.cancel != nil {
		b.cancel()
	}
	return b.values[actor], b.err
}

func TestNormalRunOrdinaryBossRequiresExplicitTreasureAdvance(t *testing.T) {
	f := newNormalFixture(t, 1)
	entry := f.enter(t, "normal")
	runID := entry.Command.RunID
	for floor := 1; floor <= 10; floor++ {
		f.send(t, runID, 0, "advance", "")
		r, err := f.store.FindRun(context.Background(), runID)
		if err != nil || r.Round != floor || r.EncounterFloor != floor || len(r.Enemies) == 0 || len(r.Boxes) != 0 {
			t.Fatal(r, err)
		}
		f.kill(t, runID, 0)
		r, err = f.store.FindRun(context.Background(), runID)
		if err != nil || r.ClearPending != (floor == 10) || r.Round != floor || len(r.Boxes) != 0 {
			t.Fatal(r, err)
		}
	}
	if counts, err := f.history.GetStageClearCounts(context.Background(), f.actors[0].ID); err != nil || len(counts) != 0 {
		t.Fatal("clear credited before floor-11 entry", counts, err)
	}
	f.send(t, runID, 0, "advance", "")
	r, err := f.store.FindRun(context.Background(), runID)
	if err != nil || r.Round != 11 || r.ClearPending || len(r.Boxes) == 0 {
		t.Fatal(r, err)
	}
	counts, err := f.history.GetStageClearCounts(context.Background(), f.actors[0].ID)
	if err != nil || len(counts) != 1 || counts[0].StageID != adventure.StarterAdventure || counts[0].ClearCount != 1 {
		t.Fatal("clear not credited on floor-11 entry", counts, err)
	}
	for _, box := range r.Boxes {
		if box.OpenedBy != "" {
			t.Fatal("treasure opened automatically")
		}
	}
	f.send(t, runID, 0, "exit", "")
	counts, err = f.history.GetStageClearCounts(context.Background(), f.actors[0].ID)
	if err != nil || len(counts) != 1 || counts[0].StageID != adventure.StarterAdventure || counts[0].ClearCount != 1 {
		t.Fatal(counts, err)
	}
}

func TestNormalRunCancelledBlessingReadDoesNotDraw(t *testing.T) {
	f := newNormalFixture(t, 1)
	entry := f.enter(t, "normal")
	runID := entry.Command.RunID
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := &normalBlessings{cancel: cancel}
	f.cfg.Blessings = b
	f.restart(t)
	r, err := f.store.FindRun(context.Background(), runID)
	if err != nil {
		t.Fatal(err)
	}
	beforeRNG := f.rng.calls.Load()
	c := f.actors[0]
	cmd := runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: "cancelled", Version: r.Version, Action: "advance"}
	if _, err := f.svc.Command(ctx, cmd); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	after, err := f.store.FindRun(context.Background(), runID)
	if err != nil || !reflect.DeepEqual(r, after) || f.rng.calls.Load() != beforeRNG {
		t.Fatal("cancelled read changed state or RNG", err)
	}
}

func TestNormalRunAdvanceUsesExecutingActorAndRequiredReads(t *testing.T) {
	for _, memberWish := range []bool{false, true} {
		t.Run(fmt.Sprint(memberWish), func(t *testing.T) {
			f := newNormalFixture(t, 2)
			_, lobby := f.waitingParty(t, "normal")
			leader, member := f.actors[0], f.actors[1]
			entry, err := f.svc.EnterParty(context.Background(), leader.PlayerID, leader.ID, lobby)
			if err != nil {
				t.Fatal(err)
			}
			runID := entry.Command.RunID
			f.send(t, runID, 0, "advance", "")
			f.kill(t, runID, 0)
			f.stage(t, runID, withActor(member.ID, func(a *corebattle.LifetimeActor) { a.Jobs.JobID = "job-07" }))
			f.stage(t, runID, travel10)
			b := &normalBlessings{values: map[string]battle.Blessing{}, err: errors.New("blessing storage unavailable")}
			if memberWish {
				b.values[member.ID] = battle.BlessingTreasure
			} else {
				b.values[leader.ID] = battle.BlessingTreasure
			}
			f.cfg.Blessings = b
			f.restart(t)
			r, err := f.store.FindRun(context.Background(), runID)
			if err != nil {
				t.Fatal(err)
			}
			f.clock.add(3 * time.Second)
			cmd := runhost.Command{PlayerID: member.PlayerID, ActorID: member.ID, RunID: runID, ID: "treasure", Version: r.Version, Action: "advance"}
			beforeRNG := f.rng.calls.Load()
			if _, err := f.svc.Command(context.Background(), cmd); !errors.Is(err, b.err) {
				t.Fatal(err)
			}
			after, err := f.store.FindRun(context.Background(), runID)
			if err != nil || !reflect.DeepEqual(r, after) || f.rng.calls.Load() != beforeRNG {
				t.Fatal("failed blessing read changed run or RNG", err)
			}
			if receipt, err := f.svc.GetRunReceipt(context.Background(), cmd); err != nil || receipt != nil {
				t.Fatal(receipt, err)
			}
			b.err = nil
			result, err := f.svc.Command(context.Background(), cmd)
			if err != nil {
				t.Fatal(err)
			}
			after, err = f.store.FindRun(context.Background(), runID)
			want := 3
			if memberWish {
				want++
			}
			if err != nil || len(after.Boxes) != want || b.actor != member.ID {
				t.Fatal("borrowed another participant's bonus", after, err)
			}
			beforeRNG = f.rng.calls.Load()
			if retry, err := f.svc.Command(context.Background(), cmd); err != nil || !reflect.DeepEqual(result, retry) || f.rng.calls.Load() != beforeRNG {
				t.Fatal("committed advance rerolled", retry, err)
			}
		})
	}
}

func TestNormalRunActivityClassificationAndBoundaries(t *testing.T) {
	f := newNormalFixture(t, 1)
	entry := f.enter(t, "normal")
	runID := entry.Command.RunID
	c := f.actors[0]
	for _, tc := range []struct {
		name            string
		activity, actor bool
	}{
		{"operation", true, true}, {"reject", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := f.idleCommand(t, runID, 0)
			if tc.name == "reject" {
				// The actor just acted, so the interval has not elapsed.
				f.stage(t, runID, func(r *adventure.NormalRun) { r.LastActions[c.ID] = f.clock.Now() })
				cmd.Version++
			}
			before, err := f.store.FindRun(context.Background(), runID)
			if err != nil {
				t.Fatal(err)
			}
			_, err = f.svc.Command(context.Background(), cmd)
			if (err != nil) != (tc.name == "reject") {
				t.Fatal(err)
			}
			after, readErr := f.store.FindRun(context.Background(), runID)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if tc.activity != !before.LastActivity.Equal(after.LastActivity) || tc.actor != !before.LastActions[c.ID].Equal(after.LastActions[c.ID]) {
				t.Fatal("activity mismatch", before.LastActivity, after.LastActivity)
			}
			if tc.name == "reject" && !reflect.DeepEqual(before, after) {
				t.Fatal("rejection mutated state")
			}
			if tc.name != "reject" {
				f.clock.add(time.Second)
				if _, err := f.svc.Command(context.Background(), cmd); err != nil {
					t.Fatal(err)
				}
				retry, err := f.store.FindRun(context.Background(), runID)
				if err != nil || !reflect.DeepEqual(after, retry) {
					t.Fatal("retry renewed activity", err)
				}
			}
			f.clock.add(4 * time.Second)
		})
	}
	f.stage(t, runID, func(r *adventure.NormalRun) { r.DiscardEncounter() })
	first := f.send(t, runID, 0, "advance", "")
	cmd := first.Command
	cmd.ID, cmd.Version, cmd.Action = "exit-boundary", first.Version, "exit"
	f.clock.add(3*time.Second - time.Nanosecond)
	if _, err := f.svc.Command(context.Background(), cmd); !errors.Is(err, runhost.ErrCooldown) {
		t.Fatal("before interval boundary accepted", err)
	}
	f.clock.add(time.Nanosecond)
	if _, err := f.svc.Command(context.Background(), cmd); err != nil {
		t.Fatal("exact interval boundary rejected", err)
	}
}

func TestNormalRunPairedCommandExitAndCleanupStress(t *testing.T) {
	for _, action := range []string{"exit", "cleanup"} {
		t.Run(action, func(t *testing.T) {
			f := newNormalFixture(t, 2)
			_, lobby := f.waitingParty(t, "normal")
			c := f.actors[0]
			entry, err := f.svc.EnterParty(context.Background(), c.PlayerID, c.ID, lobby)
			if err != nil {
				t.Fatal(err)
			}
			runID := entry.Command.RunID
			f.earn(t, runID, 0)
			compete := f.idleCommand(t, runID, 1)
			compete.ID = "race-command"
			if action == "cleanup" {
				f.clock.add(1801 * time.Second)
			} else {
				f.clock.add(3 * time.Second)
			}
			r, err := f.store.FindRun(context.Background(), runID)
			if err != nil {
				t.Fatal(err)
			}
			cmd := runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: "race-exit", Version: r.Version, Action: action}
			stats := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(worker, op int) error {
				request := cmd
				if (worker+op)%2 == 0 {
					request = compete
				}
				_, err := f.svc.Command(context.Background(), request)
				if errors.Is(err, runhost.ErrConflict) || errors.Is(err, runhost.ErrNotFound) || errors.Is(err, runhost.ErrForbidden) || errors.Is(err, runhost.ErrRecovery) {
					return nil
				}
				return err
			})
			if stats.Failures != 0 {
				t.Fatal(stats)
			}
			committed := 0
			for _, commandID := range []string{cmd.ID, compete.ID} {
				receipt, err := f.store.FindRunReceipt(t.Context(), runID, commandID)
				if err != nil {
					t.Fatalf("read receipt %s: %v", commandID, err)
				}
				if receipt != nil {
					committed++
				}
			}
			if committed != 1 {
				t.Fatalf("committed commands = %d, want 1", committed)
			}
			state, err := f.store.FindRun(context.Background(), runID)
			if err != nil {
				t.Fatal(err)
			}
			for _, before := range f.actors {
				after, err := f.chars.FindByID(context.Background(), before.ID)
				if err != nil {
					t.Fatal(err)
				}
				var recipient runhost.Recipient
				if state != nil {
					recipient = state.Recipients[before.ID]
				} else {
					facts, err := f.svc.GetActorPenalty(context.Background(), before.PlayerID, before.ID)
					if err != nil || facts == nil {
						t.Fatal(facts, err)
					}
					recipient = facts.Recipient
				}
				if after.Money-before.Money+recipient.Pending.Gold+recipient.Conditional.Gold != 5 {
					t.Fatal("asset conservation failed", after, err)
				}
				var count int
				if err := f.db.QueryRowContext(context.Background(), `
					SELECT COUNT(*) FROM adventures WHERE character_id = ? AND resolved = TRUE
				`, before.ID).Scan(&count); err != nil {
					t.Fatal(err)
				}
				if count != 0 {
					t.Fatal("non-clear exit or cleanup wrote adventures row", count)
				}
			}
		})
	}
}

func TestNormalRunFloor10ExitCreditsNoClear(t *testing.T) {
	f := newNormalFixture(t, 1)
	runID := f.enter(t, "normal").Command.RunID
	for floor := 1; floor <= 10; floor++ {
		f.send(t, runID, 0, "advance", "")
		f.kill(t, runID, 0)
	}
	r, err := f.store.FindRun(context.Background(), runID)
	if err != nil || r.Round != 10 || !r.ClearPending {
		t.Fatal(r, err)
	}
	f.send(t, runID, 0, "exit", "")
	counts, err := f.history.GetStageClearCounts(context.Background(), f.actors[0].ID)
	if err != nil || len(counts) != 0 {
		t.Fatalf("floor-10 exit without floor-11 entry credited clear: %+v err=%v", counts, err)
	}
	var rows int
	if err := f.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM adventures WHERE character_id = ?`, f.actors[0].ID).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("adventures rows = %d err=%v, want 0", rows, err)
	}
}

func TestNormalRunCombatTravelCreditsDestinationOnFloor11(t *testing.T) {
	advanceAndClear := func(t *testing.T, f *normalFixture, runID string, fromFloor int) {
		t.Helper()
		for floor := fromFloor; floor <= 10; floor++ {
			f.send(t, runID, 0, "advance", "")
			f.kill(t, runID, 0)
		}
		f.send(t, runID, 0, "advance", "")
	}

	t.Run("stage-00 to stage-15 credits stage-15 only", func(t *testing.T) {
		f := newNormalFixture(t, 1)
		installTravel(t, f)
		addTravelTool(t, f, 0, "item-066")
		runID := f.enter(t, "normal").Command.RunID
		if _, err := f.svc.Command(context.Background(), travelCommand(t, f, runID, 0, `{}`)); err != nil {
			t.Fatal(err)
		}
		advanceAndClear(t, f, runID, 2)
		r, err := f.store.FindRun(context.Background(), runID)
		if err != nil || r.Round != 11 || r.ClearPending || r.Stage.ID != "stage-15" {
			t.Fatal(r, err)
		}
		want := []adventure.StageClearCount{{StageID: "stage-15", SeasonalSubID: 0, Season: "", ClearCount: 1}}
		counts, err := f.history.GetStageClearCounts(context.Background(), f.actors[0].ID)
		if err != nil || !reflect.DeepEqual(counts, want) {
			t.Fatalf("counts = %+v, want %+v (err=%v)", counts, want, err)
		}
		f.send(t, runID, 0, "exit", "")
		counts, err = f.history.GetStageClearCounts(context.Background(), f.actors[0].ID)
		if err != nil || !reflect.DeepEqual(counts, want) {
			t.Fatalf("post-exit counts = %+v, want %+v (err=%v)", counts, want, err)
		}
	})

	t.Run("stage-26 to stage-15 does not attach stage-26 season", func(t *testing.T) {
		f := newNormalFixture(t, 1)
		f.cfg.OnceQuota = timer.NewOnceQuota(timertest.NewMemoryService())
		installTravel(t, f)
		addTravelTool(t, f, 0, "item-066")
		c := f.actors[0]
		entry, err := f.svc.Enroll(context.Background(), c.PlayerID, "daily-travel", runhost.Admission{ActorID: c.ID, Name: "season-travel", StageID: "stage-26", Mode: "normal", Speed: 3})
		if err != nil {
			t.Fatal(err)
		}
		runID := entry.Command.RunID
		if _, err := f.svc.Command(context.Background(), travelCommand(t, f, runID, 0, `{}`)); err != nil {
			t.Fatal(err)
		}
		advanceAndClear(t, f, runID, 2)
		want := []adventure.StageClearCount{{StageID: "stage-15", SeasonalSubID: 0, Season: "", ClearCount: 1}}
		counts, err := f.history.GetStageClearCounts(context.Background(), c.ID)
		if err != nil || !reflect.DeepEqual(counts, want) {
			t.Fatalf("counts = %+v, want %+v (err=%v)", counts, want, err)
		}
	})

	t.Run("stage-26 without travel credits stage-26 season", func(t *testing.T) {
		f := newNormalFixture(t, 1)
		f.cfg.OnceQuota = timer.NewOnceQuota(timertest.NewMemoryService())
		f.restart(t)
		c := f.actors[0]
		entry, err := f.svc.Enroll(context.Background(), c.PlayerID, "daily-clear", runhost.Admission{ActorID: c.ID, Name: "season-clear", StageID: "stage-26", Mode: "normal", Speed: 3})
		if err != nil {
			t.Fatal(err)
		}
		runID := entry.Command.RunID
		advanceAndClear(t, f, runID, 1)
		want := []adventure.StageClearCount{{StageID: "stage-26", SeasonalSubID: 1, Season: "spring", ClearCount: 1}}
		counts, err := f.history.GetStageClearCounts(context.Background(), c.ID)
		if err != nil || !reflect.DeepEqual(counts, want) {
			t.Fatalf("counts = %+v, want %+v (err=%v)", counts, want, err)
		}
	})

	t.Run("multiple floor-11 clears in one run credit each stage", func(t *testing.T) {
		f := newNormalFixture(t, 1)
		installTravel(t, f)
		addTravelTool(t, f, 0, "item-066")
		runID := f.enter(t, "normal").Command.RunID
		advanceAndClear(t, f, runID, 1)
		r, err := f.store.FindRun(context.Background(), runID)
		if err != nil || len(r.Boxes) == 0 {
			t.Fatal(r, err)
		}
		f.send(t, runID, 0, "chest", r.Boxes[0].ID)
		if _, err := f.svc.Command(context.Background(), travelCommand(t, f, runID, 0, `{}`)); err != nil {
			t.Fatal(err)
		}
		advanceAndClear(t, f, runID, 2)
		want := []adventure.StageClearCount{
			{StageID: "stage-00", SeasonalSubID: 0, Season: "", ClearCount: 1},
			{StageID: "stage-15", SeasonalSubID: 0, Season: "", ClearCount: 1},
		}
		counts, err := f.history.GetStageClearCounts(context.Background(), f.actors[0].ID)
		if err != nil || !reflect.DeepEqual(counts, want) {
			t.Fatalf("counts = %+v, want %+v (err=%v)", counts, want, err)
		}
	})
}

func TestNormalRunPartyFloor11ClearCreditAndRollback(t *testing.T) {
	f := newNormalFixture(t, 3)
	_, lobby := f.waitingParty(t, "normal")
	leader, fallen, departed := f.actors[0], f.actors[1], f.actors[2]
	entry, err := f.svc.EnterParty(context.Background(), leader.PlayerID, leader.ID, lobby)
	if err != nil {
		t.Fatal(err)
	}
	runID := entry.Command.RunID
	for floor := 1; floor <= 10; floor++ {
		f.send(t, runID, 0, "advance", "")
		f.kill(t, runID, 0)
	}
	// Departed member exits on floor 10 before floor-11 entry; fallen member
	// stays in r.Roster; an NPC helper sits in Battle.Actors only.
	f.send(t, runID, 2, "exit", "")
	f.stage(t, runID, func(r *adventure.NormalRun) {
		runActorByID(r, fallen.ID).HP = 0
		helper := runActorByID(r, leader.ID).Clone()
		helper.ID, helper.NPC = "npc-helper", true
		r.Battle.Actors = append(r.Battle.Actors, helper)
	})
	before, err := f.store.FindRun(context.Background(), runID)
	if err != nil {
		t.Fatal(err)
	}
	f.clock.add(3 * time.Second)
	cmd := runhost.Command{PlayerID: leader.PlayerID, ActorID: leader.ID, RunID: runID, ID: id.New(), Version: before.Version, Action: "advance"}

	// SQL/history rollback leaves ClearPending intact and leaks zero rows.
	f.history.fail.Store(true)
	if _, err := f.svc.Command(context.Background(), cmd); err == nil {
		t.Fatal("history failure accepted")
	}
	f.history.fail.Store(false)
	afterFail, err := f.store.FindRun(context.Background(), runID)
	if err != nil || afterFail.Round != 10 || !afterFail.ClearPending || !reflect.DeepEqual(before, afterFail) {
		t.Fatal("rollback changed run", err)
	}
	if receipt, err := f.svc.GetRunReceipt(context.Background(), cmd); err != nil || receipt != nil {
		t.Fatal("rollback persisted receipt", receipt, err)
	}
	for _, c := range f.actors {
		if counts, err := f.history.GetStageClearCounts(context.Background(), c.ID); err != nil || len(counts) != 0 {
			t.Fatalf("rollback leaked clear for %s: %+v err=%v", c.ID, counts, err)
		}
	}

	// Lost commit ack + restart replay credits each remaining real member once.
	f.store.loseCommit.Store(true)
	first, err := f.svc.Command(context.Background(), cmd)
	if err != nil {
		t.Fatal(err)
	}
	f.restart(t)
	retry, err := f.svc.Command(context.Background(), cmd)
	if err != nil || !reflect.DeepEqual(first, retry) {
		t.Fatalf("replay mismatch: %v vs %v (err=%v)", first, retry, err)
	}
	after, err := f.store.FindRun(context.Background(), runID)
	if err != nil || after.Round != 11 || after.ClearPending {
		t.Fatal(after, err)
	}
	for _, c := range []corecharacter.Character{leader, fallen} {
		want := []adventure.StageClearCount{{StageID: adventure.StarterAdventure, ClearCount: 1}}
		counts, err := f.history.GetStageClearCounts(context.Background(), c.ID)
		if err != nil || !reflect.DeepEqual(counts, want) {
			t.Fatalf("member %s counts = %+v, want %+v (err=%v)", c.ID, counts, want, err)
		}
	}
	if counts, err := f.history.GetStageClearCounts(context.Background(), departed.ID); err != nil || len(counts) != 0 {
		t.Fatalf("departed member credited clear: %+v err=%v", counts, err)
	}
	var npcRows int
	if err := f.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM adventures WHERE character_id = 'npc-helper'`).Scan(&npcRows); err != nil || npcRows != 0 {
		t.Fatalf("npc rows = %d err=%v", npcRows, err)
	}
}
