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
// is rejected without touching the committed state; each hydra answers a
// command through NPC job 504. The solo start claims the
// leader's Valkey once quota with the run identity (quest.cgi:653).
func TestRunMap16SealedFloorsKeepFieldsOnTheRunHost(t *testing.T) {
	ctx := context.Background()
	f := newRunFixture(t, 1)
	timers := timer.NewService(testutil.OpenValkey(t))
	quota := timer.NewOnceQuota(timers)
	f.cfg.Quota = quota
	hero := f.actors[0].ID
	runID := f.enterMap(t, mapDef(t, dungeon.NativeMap16ID))
	t.Cleanup(func() {
		//lint:ignore error-swallow test cleanup of this run's quota token
		_ = timers.ReleaseLock(context.Background(), timer.CategoryDungeonOnce, hero)
	})
	if used, err := quota.Used(ctx, hero); err != nil || !used {
		t.Fatalf("quota after start: %v %v", used, err)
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
	f.stage(t, runID, func(r *dungeon.Run) { toughen(r.Actor(hero)) })
	f.reseed(t, drawRNG{f: .5})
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
	// One NPC answers each command, rotating the head.
	f.send(t, runID, 0, "defend", "")
	f.send(t, runID, 0, "defend", "")
	r := sealed("hydra responses")
	for _, id := range r.Enemies {
		if r.LastActions[id].IsZero() {
			t.Fatalf("job-504 %s never responded", r.Actor(id).Name)
		}
	}
}

// On the real run host, mining at __1's H generates ___data.cgi chests and
// clears the miner's allowance key at once: reload keeps the contents, the
// opener receives them once and holds H again. __1's 9 then holds item 266.
func TestRunMap16TreasureKeepsContentsAndClearsAllowance(t *testing.T) {
	f := newRunFixture(t, 1)
	d := mapDef(t, dungeon.NativeMap16ID)
	d.Once = false // the quota is the sealed-floors test's concern
	runID := f.enterMap(t, d)
	hero := f.actors[0].ID
	f.stage(t, runID, func(r *dungeon.Run) {
		r.MapVariant, r.PosX, r.PosY, r.MapState = 4, 3, 1, []byte(`{"site":"H"}`)
		p := r.Recipients[hero]
		p.TreasureKey = "H"
		r.Recipients[hero] = p
	})
	f.send(t, runID, 0, "mine", "")
	f.restart(t)
	r := f.run(t, runID)
	box := r.Boxes[0]
	// The zero draws pick ___data.cgi's first tool; the weapon kind is empty.
	if len(r.Boxes) != 1 || box.ItemID != "item-107" || box.AllowanceKey != "H" || r.Recipients[hero].TreasureKey != "" {
		t.Fatalf("mined: %+v key %q", r.Boxes, r.Recipients[hero].TreasureKey)
	}
	f.send(t, runID, 0, "chest", box.ID)
	if got := f.handItems(t, 0); !reflect.DeepEqual(got, []string{"item-107"}) {
		t.Fatal("delivered", got)
	}
	f.clock.add(3 * time.Second)
	if _, err := f.command(t, runID, 0, "chest", box.ID); !errors.Is(err, runhost.ErrInvalidAction) {
		t.Fatal("second opening", err)
	}
	if r := f.run(t, runID); r.Recipients[hero].TreasureKey != "H" {
		t.Fatal("allowance after opening", r.Recipients)
	}

	f.send(t, runID, 0, "north", "") // 9
	f.restart(t)
	if got := f.run(t, runID).Boxes; len(got) != 1 || got[0].ItemID != "item-266" || !got[0].Fixed || got[0].AllowanceKey != "9" {
		t.Fatal("9 chest", got)
	}
}
