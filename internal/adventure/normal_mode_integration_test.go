package adventure_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/runhost"
)

func (f *normalFixture) startIn(t *testing.T, key, stageID, mode string) (runhost.Receipt, error) {
	t.Helper()
	c := f.actors[0]
	return f.svc.Enroll(t.Context(), c.PlayerID, key, runhost.Admission{ActorID: c.ID, Name: "mode-run", StageID: stageID, Mode: mode, Speed: 3})
}

func TestNormalRunSoloModeNeedsUnlock(t *testing.T) {
	f := newNormalFixture(t, 1)
	c := f.actors[0]
	if modes, err := f.svc.CrawlModes(t.Context(), c.ID); err != nil || len(modes) != 1 || modes[0] != adventure.CrawlModeNormal {
		t.Fatalf("modes without unlocks = %v, %v", modes, err)
	}
	// stage-26 consumes the daily quota at creation.
	for mode, want := range map[string]error{"try": adventure.ErrCrawlModeLocked, "calm": adventure.ErrCrawlModeLocked, "hard": adventure.ErrCrawlModeLocked, "easy": adventure.ErrInvalidCrawlMode} {
		if _, err := f.startIn(t, "rejected-"+mode, "stage-26", mode); !errors.Is(err, want) {
			t.Fatalf("%s: %v, want %v", mode, err, want)
		}
	}
	if run, err := f.svc.GetActorRun(t.Context(), c.PlayerID, c.ID); err != nil || run != nil {
		t.Fatalf("rejected mode created a room: %+v, %v", run, err)
	}
	if _, err := f.startIn(t, "omitted", "stage-26", ""); errors.Is(err, timer.ErrOnceQuotaUsed) || err != nil {
		t.Fatalf("daily quota was consumed by a rejection: %v", err)
	}
	if obs, err := f.svc.ObserveRun(t.Context(), c.PlayerID, c.ID); err != nil || obs == nil || obs.Mode != adventure.CrawlModeNormal {
		t.Fatalf("omitted mode: %+v, %v", obs, err)
	}
}

// Each mode runs from its creation through a floor, a reward and the exit.
func TestNormalRunModesFromCreationToExit(t *testing.T) {
	if os.Getenv("PARTY2_DB_DSN") == "" {
		t.Skip("PARTY2_DB_DSN is not configured")
	}
	enemyHP := map[string]int{}
	for _, tc := range []struct {
		mode              string
		wantGold, fatigue int
	}{
		{adventure.CrawlModeNormal, 5, 4},
		{adventure.CrawlModeTry, 0, 4}, // left before the treasure floor
		{adventure.CrawlModeCalm, 2, 2},
		{adventure.CrawlModeHard, 5, 4}, // the reward enemy is not spawned by the stage
	} {
		t.Run(tc.mode, func(t *testing.T) {
			f := newNormalFixture(t, 1)
			runID := f.enter(t, tc.mode).Command.RunID
			f.send(t, runID, 0, "advance", "")
			r := readStockRoom(t, f, runID)
			if len(r.Enemies) == 0 {
				t.Fatal("floor 1 has no enemy")
			}
			enemyHP[tc.mode] = runActorByID(r, r.Enemies[0]).MaxHP
			f.kill(t, runID, 0)
			f.send(t, runID, 0, "exit", "")
			got, err := f.chars.FindByID(t.Context(), f.actors[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			if gold, tired := got.Money-f.actors[0].Money, got.Tired-f.actors[0].Tired; gold != tc.wantGold || tired != tc.fatigue {
				t.Fatalf("gold %d, fatigue %d; want %d, %d", gold, tired, tc.wantGold, tc.fatigue)
			}
		})
	}
	if enemyHP["hard"] <= enemyHP["normal"] || enemyHP["calm"] != enemyHP["normal"] || enemyHP["try"] != enemyHP["normal"] {
		t.Fatalf("enemy HP by mode: %v", enemyHP)
	}
}

// _battle.cgi:1949 returns the room to normal once Try's stock is paid, and
// the header and quest list print the room's current mode.
func TestNormalRunShowsNormalAfterTryConversion(t *testing.T) {
	f := newNormalFixture(t, 1)
	f.unlockModes(t)
	c := f.actors[0]
	start := runhost.Admission{ActorID: c.ID, Name: "mode-run", StageID: adventure.StarterAdventure, Mode: adventure.CrawlModeTry, Speed: 3, AllowSpectators: true}
	entry, err := f.svc.Enroll(t.Context(), c.PlayerID, "start", start)
	if err != nil {
		t.Fatal(err)
	}
	runID := entry.Command.RunID
	shown := func(want string) {
		t.Helper()
		ctx := context.Background()
		obs, err := f.svc.ObserveRun(ctx, c.PlayerID, c.ID)
		if err != nil || obs.Mode != want {
			t.Fatalf("member view: %+v, %v, want %s", obs, err, want)
		}
		view, err := f.svc.SpectateRoom(ctx, "viewer", runID)
		if err != nil || view == nil || view.Mode != want {
			t.Fatalf("spectator view: %+v, %v, want %s", view, err, want)
		}
		if row := readStockRoom(t, f, runID).QuestRoom(); row.Mode != want {
			t.Fatalf("quest list: %q, want %s", row.Mode, want)
		}
	}
	shown(adventure.CrawlModeTry)
	f.stage(t, runID, travel10)
	f.send(t, runID, 0, "advance", "")
	shown(adventure.CrawlModeNormal)
	if replay, err := f.svc.Enroll(t.Context(), c.PlayerID, "start", start); err != nil || replay.Command != entry.Command {
		t.Fatalf("enrollment replay after conversion: %+v, %v", replay, err)
	}
}
