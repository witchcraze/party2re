package dungeon_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil"
)

// On the real run host, open z takes the party to __1 with sealed installed;
// Z then spawns the hydras under sealed and the special boss field. Both
// fields survive a committed combat command and reloads, and a stale command
// is rejected without touching the committed state. The solo start claims the
// leader's Valkey once quota with the run identity (quest.cgi:653).
func TestRunMap16SealedFloorsKeepFieldsOnTheRunHost(t *testing.T) {
	ctx := context.Background()
	f := newRunFixture(t, 1)
	quota := timer.NewService(testutil.OpenValkey(t))
	f.cfg.Quota = quota
	hero := f.actors[0].ID
	runID := f.enterMap(t, dungeon.NativeMap16())
	t.Cleanup(func() {
		//lint:ignore error-swallow test cleanup of this run's quota token
		_, _ = quota.ReleaseLockWithToken(context.Background(), timer.CategoryDungeonOnce, hero, runID)
	})
	if locked, err := quota.IsLocked(ctx, timer.CategoryDungeonOnce, hero); err != nil || !locked {
		t.Fatalf("quota after start: %v %v", locked, err)
	}

	f.stage(t, runID, func(r *dungeon.Run) {
		r.MapVariant, r.PosX, r.PosY, r.MapState = 3, 2, 8, []byte(`{"gate":true}`)
	})
	f.send(t, runID, 0, "west", "") // z
	f.restart(t)
	if r := f.run(t, runID); r.MapVariant != 4 || r.PosX != 1 || r.PosY != 8 || r.Battle.Fields.Default != "sealed" || len(r.Enemies) != 0 {
		t.Fatalf("after z: floor %d (%d,%d) fields %+v", r.MapVariant, r.PosX, r.PosY, r.Battle.Fields)
	}

	f.stage(t, runID, func(r *dungeon.Run) { r.PosX, r.PosY = 3, 6 })
	f.send(t, runID, 0, "north", "") // Z
	sealed := func(when string) *dungeon.Run {
		t.Helper()
		r := f.run(t, runID)
		if r.Battle.Fields.Default != "sealed" || !r.Battle.SpecialBossField || len(r.Enemies) != 3 {
			t.Fatalf("%s: fields %+v special %v enemies %v", when, r.Battle.Fields, r.Battle.SpecialBossField, r.Enemies)
		}
		return r
	}
	sealed("spawn")
	// Job 504 has no NPC table yet (#3366): hold the hydras so no response is due.
	f.stage(t, runID, func(r *dungeon.Run) {
		toughen(r.Actor(hero))
		for _, e := range r.Enemies {
			f.hold(r, e)
		}
	})
	f.restart(t)
	stale := f.run(t, runID).Version
	f.send(t, runID, 0, "defend", "")
	f.restart(t)
	committed := sealed("combat command")
	if committed.Version != stale+1 {
		t.Fatalf("defend: version %d, want %d", committed.Version, stale+1)
	}

	c := f.actors[0]
	f.clock.add(3 * time.Second)
	if _, err := f.svc.Command(ctx, runhost.Command{PlayerID: c.PlayerID, ActorID: hero, RunID: runID, ID: id.New(), Version: stale, Action: "defend"}); !errors.Is(err, runhost.ErrConflict) {
		t.Fatalf("stale command: %v", err)
	}
	if after := f.run(t, runID); !reflect.DeepEqual(*committed, *after) {
		t.Fatal("stale command changed the run")
	}
}
