package adventure_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/monster"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
)

// assertNPCRow checks the newest row is an NPC row holding exactly these facts.
func assertNPCRow(t *testing.T, r *adventure.NormalRun, want ...corebattle.NarrationKind) []runhost.LoggedNarration {
	t.Helper()
	row := r.Log[len(r.Log)-1]
	var kinds []corebattle.NarrationKind
	for _, n := range row.Narration {
		kinds = append(kinds, n.Kind)
	}
	if row.SpeakerKind != placelog.SpeakerNPC || !slices.Equal(kinds, want) {
		t.Fatalf("newest row: %s %v, want an NPC row with %v", row.SpeakerKind, kinds, want)
	}
	return row.Narration
}

var levelFacts = []corebattle.NarrationKind{corebattle.NarrateLevelUp, corebattle.NarrateStatGrowth, corebattle.NarrateStatGrowth, corebattle.NarrateStatGrowth, corebattle.NarrateStatGrowth, corebattle.NarrateStatGrowth}

// A tame and the level-up its EXP causes share one NPC row (_battle.cgi:250,
// 340–353); the learned skill is the battle job's at the SP just reached.
func TestNormalRunTameAndLevelUpShareTheNPCRow(t *testing.T) {
	f := newNormalFixture(t, 1)
	repo, err := database.NewMonsterRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	tamer, err := monster.NewService(f.chars, repo, socialtest.Monster(), monster.WithTransactionProvider(database.NewTransactionProvider(f.db)))
	if err != nil {
		t.Fatal(err)
	}
	f.cfg.Settler.(*battle.Service).SetMonsterTamer(explicitRunMonsterTamer{tamer})
	f.restart(t)
	c := f.actors[0]
	c.Level, c.Experience, c.SP, c.JobID = 1, 8, 4, "job-01"
	if err := f.chars.Update(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	runID := f.enter(t, adventure.CrawlModeNormal).Command.RunID
	if _, err := f.svc.Command(t.Context(), slimeCommand(t, f, runID)); err != nil {
		t.Fatal(err)
	}
	want := slices.Concat([]corebattle.NarrationKind{corebattle.NarrateMonsterRose, corebattle.NarrateMonsterJoined}, levelFacts, []corebattle.NarrationKind{corebattle.NarrateSkillLearned})
	facts := assertNPCRow(t, readStockRoom(t, f, runID), want...)
	if facts[0].Name != "Test Slime" || facts[2].Amount != 2 || facts[2].Actor.Name != c.Name || facts[8].Name != "かぶとわり" {
		t.Fatalf("facts = %+v", facts)
	}
}

func TestNormalRunAdvanceNotices(t *testing.T) {
	f := newNormalFixture(t, 1)
	runID := f.enter(t, adventure.CrawlModeNormal).Command.RunID
	f.send(t, runID, 0, "advance", "")
	r := readStockRoom(t, f, runID)
	if n := assertNPCRow(t, r, corebattle.NarrateStageAdvanced)[0]; n.Actor.Name != "solo-quest" || n.Name != r.Stage.Name {
		t.Fatalf("advance notice = %+v", n)
	}
	if _, err := f.svc.Command(t.Context(), exCommand(t, f, runID, "blocked", "advance")); !errors.Is(err, adventure.ErrInvalidFloorAction) {
		t.Fatal(err)
	}
	if after := readStockRoom(t, f, runID); len(after.Log) != len(r.Log) {
		t.Fatal("a rejected advance wrote a row")
	}
	f.stage(t, runID, func(r *adventure.NormalRun) {
		ex11(t, f.actors[0].ID, "stage-23")(r)
		r.Round = adventure.BossFloor
		r.DiscardEncounter()
		r.Boxes = nil
	})
	f.clock.add(3 * time.Second)
	f.send(t, runID, 0, "advance", "")
	assertNPCRow(t, readStockRoom(t, f, runID), corebattle.NarrateStageAdvanced, corebattle.NarratePathAhead)
}
