package dungeon_test

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil"
)

// collectionLog records add_collection calls and fails while armed.
type collectionLog struct {
	mu    sync.Mutex
	items map[string][]string
	fail  bool
}

var errCollection = errors.New("collection unavailable")

func (c *collectionLog) RecordItemDiscovered(_ context.Context, characterID, itemID, _, _ string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fail {
		return errCollection
	}
	if c.items == nil {
		c.items = map[string][]string{}
	}
	c.items[characterID] = append(c.items[characterID], itemID)
	return nil
}

func (c *collectionLog) of(id string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.items[id]
}

// enterMap0Treasure starts a party run on map0 (under the lobby's stage ID),
// moves onto its chest and stages the contents: a tool, a weapon, a tool.
func enterMap0Treasure(t *testing.T, count int) (*runFixture, string, *collectionLog) {
	t.Helper()
	f := newRunFixture(t, count)
	d := mapDef(t, dungeon.NativeMap0ID)
	d.ID = testDungeonID
	f.cfg.Dungeons = []dungeon.Dungeon{d}
	log := &collectionLog{}
	f.cfg.Settler.(*battle.Service).SetCollectionRecorder(log)
	f.restart(t)
	runID := f.enterParty(t)
	f.send(t, runID, 0, "advance", "")
	f.stage(t, runID, func(r *dungeon.Run) { r.MapVariant, r.PosX, r.PosY = 1, 3, 0 })
	f.send(t, runID, 0, "east", "")
	r := f.run(t, runID)
	if len(r.Boxes) != count {
		t.Fatal("chests", r.Boxes)
	}
	f.stage(t, runID, func(r *dungeon.Run) {
		r.Boxes = append(r.Boxes, r.Boxes[0])
		for i, item := range []string{"item-001", "weapon-01", "item-002"}[:len(r.Boxes)] {
			r.Boxes[i].ID, r.Boxes[i].ItemID = "box-"+string(rune('1'+i)), item
		}
	})
	return f, runID, log
}

func (f *runFixture) depotItems(t *testing.T, i int) int {
	t.Helper()
	d, err := f.depots.FindByCharacterID(context.Background(), f.actors[i].ID)
	if err != nil {
		t.Fatal(err)
	}
	return len(d.Items)
}

func (f *runFixture) handItems(t *testing.T, i int) []string {
	t.Helper()
	invs, err := database.NewInventoryRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := invs.FindByCharacterID(context.Background(), f.actors[i].ID)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, it := range inv.Items {
		ids = append(ids, it.DefinitionID)
	}
	return ids
}

// Each member opens one map0 chest and receives it at once: a tool fills the
// empty hand with Collection registration, a weapon goes to the Depot, a
// second opening needs item 215, and movement resumes after the last chest.
func TestRunMap0TreasureDeliversOnce(t *testing.T) {
	f, runID, log := enterMap0Treasure(t, 2)
	ctx := context.Background()

	// A failed registration rolls back the item, the receipt and the opening.
	log.fail = true
	f.clock.add(3 * time.Second)
	failed, err := f.command(t, runID, 0, "chest", "box-1")
	log.fail = false
	if !errors.Is(err, errCollection) || f.run(t, runID).Boxes[0].OpenedBy != "" || len(f.handItems(t, 0)) != 0 {
		t.Fatal("failed registration committed", err)
	}
	// The same command id retried after the failure applies once.
	first, err := f.svc.Command(ctx, failed)
	if err != nil || first.Box == nil || first.Box.DeliveredTo != "inventory" {
		t.Fatal(first, err)
	}
	if got := f.handItems(t, 0); !reflect.DeepEqual(got, []string{"item-001"}) || !reflect.DeepEqual(log.of(f.actors[0].ID), []string{"item-001"}) {
		t.Fatal("hand or collection", got, log.of(f.actors[0].ID))
	}
	f.restart(t)
	if again, err := f.svc.Command(ctx, failed); err != nil || !reflect.DeepEqual(again, first) || len(f.handItems(t, 0)) != 1 {
		t.Fatal("replay", again, err)
	}

	// One chest per actor per run without item 215.
	before := *f.run(t, runID)
	f.clock.add(3 * time.Second)
	if _, err := f.command(t, runID, 0, "chest", "box-3"); !errors.Is(err, runhost.ErrTreasureLimitReached) {
		t.Fatal(err)
	}
	if after := f.run(t, runID); !reflect.DeepEqual(before, *after) {
		t.Fatal("rejected opening changed the run")
	}
	f.rejects(t, runID, 0, "west", dungeon.ErrCombatActive)

	depot := f.depotItems(t, 1)
	f.send(t, runID, 1, "chest", "box-2")
	if f.depotItems(t, 1) != depot+1 || len(log.of(f.actors[1].ID)) != 0 {
		t.Fatal("weapon delivery", f.depotItems(t, 1), log.of(f.actors[1].ID))
	}
	f.clock.add(3 * time.Second)
	if _, err := f.command(t, runID, 1, "chest", "box-1"); !errors.Is(err, runhost.ErrNoUnopenedTreasure) {
		t.Fatal("opened chest", err)
	}
	// A destroyed last chest frees movement (#3180).
	f.stage(t, runID, func(r *dungeon.Run) { r.Boxes[2].Defeated = true })
	f.send(t, runID, 0, "west", "")

	// Delivered items stay through every departure.
	f.send(t, runID, 1, "exit", "")
	f.send(t, runID, 0, "exit", "")
	if len(f.handItems(t, 0)) != 1 || f.depotItems(t, 1) != depot+1 {
		t.Fatal("delivery lost on exit")
	}
}

// Competing claims on one chest and one actor racing two chests grant at
// most one delivery each.
func TestRunMap0TreasureClaimsConserveDeliveries(t *testing.T) {
	for _, tc := range []struct {
		name string
		pick func(worker, op int) (actor int, box string)
	}{
		{"members race one chest", func(worker, op int) (int, string) { return (worker + op) % 2, "box-1" }},
		{"one member races two chests", func(worker, op int) (int, string) {
			return 0, []string{"box-1", "box-3"}[(worker+op)%2]
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, runID, _ := enterMap0Treasure(t, 2)
			f.clock.add(3 * time.Second)
			version := f.run(t, runID).Version
			stats := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(worker, op int) error {
				i, box := tc.pick(worker, op)
				c := f.actors[i]
				_, err := f.svc.Command(context.Background(), runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: box + "-" + c.ID, Version: version, Action: "chest", TargetID: box})
				if errors.Is(err, runhost.ErrConflict) || errors.Is(err, runhost.ErrCooldown) || errors.Is(err, runhost.ErrNoUnopenedTreasure) {
					return nil
				}
				return err
			})
			if stats.Failures != 0 {
				t.Fatal(stats)
			}
			r := f.run(t, runID)
			var opened []runhost.TreasureBox
			for _, b := range r.Boxes {
				if b.OpenedBy != "" {
					opened = append(opened, b)
				}
			}
			if r.Version != version+1 || len(opened) != 1 {
				t.Fatal("claims", r.Version-version, opened)
			}
			// The opener holds exactly the opened chest's tool; nobody else gained one.
			for i, c := range f.actors {
				var want []string
				key := ""
				if c.ID == opened[0].OpenedBy {
					want, key = []string{opened[0].ItemID}, "2"
				}
				if got := f.handItems(t, i); !reflect.DeepEqual(got, want) || r.Recipients[c.ID].TreasureKey != key {
					t.Fatal("assets", c.ID, got, want, r.Recipients[c.ID].TreasureKey)
				}
			}
		})
	}
}
