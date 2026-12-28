package dungeon_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/collection"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/stagedata"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
)

// collectionLog records add_collection calls and fails while armed.
type collectionLog struct {
	mu    sync.Mutex
	items map[string][]string
	fail  bool
}

var errCollection = errors.New("collection unavailable")

func (c *collectionLog) RecordMonsterDefeat(context.Context, string, collection.DefeatedMonsterRecord) (bool, error) {
	return false, nil
}

func (c *collectionLog) GetMonsterBook(context.Context, string) ([]collection.MonsterBookEntry, error) {
	return nil, nil
}

func (c *collectionLog) GetMonsterBookCount(context.Context, string) (int, error) {
	return 0, nil
}

func (c *collectionLog) GetItemCollection(context.Context, string, string) ([]collection.ItemCollectionEntry, error) {
	return nil, nil
}

func (c *collectionLog) MarkCompleted(context.Context, string, collection.CompletionKind) (bool, error) {
	return false, nil
}

func (c *collectionLog) IsCompleted(context.Context, string, collection.CompletionKind) (bool, error) {
	return false, nil
}

func (c *collectionLog) RecordHeldItems(ctx context.Context, charID string, inv coreinventory.Inventory, fallbackNames ...map[string]string) ([]string, error) {
	svc, err := collection.NewService(c, 0, 0, socialtest.Collection())
	if err != nil {
		return nil, err
	}
	return svc.RecordHeldItems(ctx, charID, inv, fallbackNames...)
}

func (c *collectionLog) RecordItemDiscovered(_ context.Context, characterID, itemID, _ string, _ item.CollectionCategory) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fail {
		return false, errCollection
	}
	if c.items == nil {
		c.items = map[string][]string{}
	}
	c.items[characterID] = append(c.items[characterID], itemID)
	return true, nil
}

func (c *collectionLog) of(id string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.items[id]
}

// enterTreasure is reachTreasure with staged contents: a tool, a weapon, a tool.
func enterTreasure(t *testing.T, count int, mapID string, variant, x, y int, dir string) (*runFixture, string, *collectionLog) {
	t.Helper()
	f, runID, log := reachTreasure(t, count, mapDef(t, mapID), variant, x, y, dir)
	f.stage(t, runID, func(r *dungeon.Run) {
		r.Boxes = append(r.Boxes, r.Boxes[0])
		for i, item := range []string{"item-001", "weapon-01", "item-002"}[:len(r.Boxes)] {
			r.Boxes[i].ID, r.Boxes[i].ItemID = "box-"+string(rune('1'+i)), item
		}
	})
	return f, runID, log
}

// reachTreasure starts a party run on d (under the lobby's stage ID) and
// moves from (x, y) of variant onto a chest.
func reachTreasure(t *testing.T, count int, d dungeon.Dungeon, variant, x, y int, dir string) (*runFixture, string, *collectionLog) {
	t.Helper()
	f := newRunFixture(t, count)
	d.ID = testDungeonID
	f.cfg.Dungeons = []dungeon.Dungeon{d}
	log := &collectionLog{}
	f.cfg.Settler.(*battle.Service).SetCollectionRecorder(log)
	f.restart(t)
	leader := f.character(t, 0)
	leader.JobLevel = d.LeaderJobLevel
	if err := f.chars.Update(context.Background(), leader); err != nil {
		t.Fatal(err)
	}
	runID := f.enterParty(t)
	f.send(t, runID, 0, "advance", "")
	f.stage(t, runID, func(r *dungeon.Run) { r.MapVariant, r.PosX, r.PosY = variant, x, y })
	f.send(t, runID, 0, dir, "")
	r := f.run(t, runID)
	if len(r.Boxes) != count {
		t.Fatal("chests", r.Boxes)
	}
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
	f, runID, log := enterTreasure(t, 2, dungeon.NativeMap0ID, 1, 3, 0, "east")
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
	rows := f.run(t, runID).Log
	if got := rows[len(rows)-1].Treasure; got == nil || !reflect.DeepEqual(got.Registered, []string{first.Box.ItemName}) {
		t.Fatalf("treasure row = %+v, want the registered %s", got, first.Box.ItemName)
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
	// A destroyed last chest frees movement.
	f.stage(t, runID, func(r *dungeon.Run) { r.Boxes[2].Defeated = true })
	f.send(t, runID, 0, "west", "")

	// Delivered items stay through every departure.
	f.send(t, runID, 1, "exit", "")
	f.send(t, runID, 0, "exit", "")
	if len(f.handItems(t, 0)) != 1 || f.depotItems(t, 1) != depot+1 {
		t.Fatal("delivery lost on exit")
	}
}

func TestRunMap0ExtraChestReplacesCombatHand(t *testing.T) {
	f, runID, log := reachTreasure(t, 2, mapDef(t, dungeon.NativeMap0ID), 1, 3, 0, "east")
	c := f.actors[0]
	f.stage(t, runID, func(r *dungeon.Run) {
		r.Boxes[0].ItemID, r.Boxes[1].ItemID = runhost.ItemTreasurePocket, "item-001"
	})
	assertHand := func(want string) {
		t.Helper()
		a := f.run(t, runID).Actor(c.ID)
		if a.HeldToolID == nil || *a.HeldToolID != want || a.Gear.AccessoryID != want ||
			!slices.Contains(a.ItemDefinitionIDs, want) || !slices.Equal(f.handItems(t, 0), []string{want}) {
			t.Fatalf("combat hand or inventory differs from %q: %+v, inventory %v", want, a, f.handItems(t, 0))
		}
	}
	boxes := f.run(t, runID).Boxes
	if boxes[0].AllowanceKey == "" || boxes[0].AllowanceKey != boxes[1].AllowanceKey {
		t.Fatal("expected two chests at the same map symbol", boxes)
	}
	f.send(t, runID, 0, "chest", boxes[0].ID)
	assertHand(runhost.ItemTreasurePocket)
	if got := log.of(c.ID); !slices.Equal(got, []string{runhost.ItemTreasurePocket}) {
		t.Fatal("first chest collection", got)
	}
	before := f.run(t, runID)
	f.clock.add(3 * time.Second)
	log.fail = true
	cmd, err := f.command(t, runID, 0, "chest", boxes[1].ID)
	log.fail = false
	if !errors.Is(err, errCollection) || !reflect.DeepEqual(f.run(t, runID), before) {
		t.Fatal("second chest did not roll back", err)
	}
	assertHand(runhost.ItemTreasurePocket)
	receipt, err := f.svc.Command(t.Context(), cmd)
	if err != nil || receipt.Box == nil || receipt.Box.DeliveredTo != "inventory" {
		t.Fatal(receipt, err)
	}
	f.restart(t)
	if again, err := f.svc.Command(t.Context(), cmd); err != nil || !reflect.DeepEqual(again, receipt) {
		t.Fatal("receipt replay", again, err)
	}
	assertHand("item-001")
	if got := log.of(c.ID); !slices.Equal(got, []string{runhost.ItemTreasurePocket, "item-001"}) {
		t.Fatal("replacement collection", got)
	}
	if slices.Contains(f.run(t, runID).Actor(c.ID).ItemDefinitionIDs, runhost.ItemTreasurePocket) {
		t.Fatal("spent pocket remains in the combat items")
	}
	// The next tool command should see and consume the tool placed into the hand.
	f.send(t, runID, 0, "tool", c.ID)
	if a := f.run(t, runID).Actor(c.ID); a.HeldToolID == nil || *a.HeldToolID != "" || len(f.handItems(t, 0)) != 0 {
		t.Fatal("new tool was not consumed", a.HeldToolID, f.handItems(t, 0))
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
			f, runID, _ := enterTreasure(t, 2, dungeon.NativeMap0ID, 1, 3, 0, "east")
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

// Map3's two sites keep their own symbols: contents staged at generation are
// what reload delivers, a second chest at site 2 needs item 215, and site 3
// gives both openers a fresh allowance and frees movement once emptied.
func TestRunMap3TreasureSitesKeepSeparateAllowances(t *testing.T) {
	f, runID, _ := enterTreasure(t, 2, dungeon.NativeMap3ID, 1, 7, 6, "west") // site 2 at (6,6)
	if r := f.run(t, runID); r.Boxes[0].AllowanceKey != "2" || r.Boxes[1].AllowanceKey != "2" {
		t.Fatal("site 2 keys", r.Boxes)
	}
	f.restart(t)
	f.send(t, runID, 0, "chest", "box-1")
	if got := f.handItems(t, 0); !reflect.DeepEqual(got, []string{"item-001"}) {
		t.Fatal("reloaded contents", got)
	}
	f.clock.add(3 * time.Second)
	if _, err := f.command(t, runID, 0, "chest", "box-3"); !errors.Is(err, runhost.ErrTreasureLimitReached) {
		t.Fatal("second chest at site 2", err)
	}
	depot := f.depotItems(t, 1)
	f.send(t, runID, 1, "chest", "box-2")

	f.stage(t, runID, func(r *dungeon.Run) { r.Boxes[2].Defeated, r.PosX, r.PosY = true, 1, 2 })
	f.send(t, runID, 0, "east", "") // site 3 at (2,2)
	r := f.run(t, runID)
	if len(r.Boxes) != 2 || r.Boxes[0].AllowanceKey != "3" || r.Boxes[1].AllowanceKey != "3" {
		t.Fatal("site 3 chests", r.Boxes)
	}
	f.send(t, runID, 0, "chest", "box-1")
	f.send(t, runID, 1, "chest", "box-2")
	if r := f.run(t, runID); r.Recipients[f.actors[0].ID].TreasureKey != "3" || r.Recipients[f.actors[1].ID].TreasureKey != "3" {
		t.Fatal("site 3 allowance", r.Recipients)
	}
	if f.depotItems(t, 1) <= depot {
		t.Fatal("site 2 weapon not delivered")
	}
	f.send(t, runID, 0, "west", "")
}

// Map11 draws its chests from a stage its treasure event loads; the contents
// generated on entry are what reload keeps and the opener receives.
func TestRunMap11TreasureKeepsGeneratedContents(t *testing.T) {
	f, runID, _ := reachTreasure(t, 1, mapDef(t, dungeon.NativeMap11ID), 1, 1, 1, "north") // 3 at (1,0)
	box := f.run(t, runID).Boxes[0]
	tables, err := stagedata.Treasures()
	if err != nil {
		t.Fatal(err)
	}
	inStages := false
	for n := 13; n <= 21; n++ {
		tb := tables[fmt.Sprintf("stage-%02d", n)]
		inStages = inStages || slices.Contains(slices.Concat(tb.Weapons, tb.Armors, tb.Items), box.ItemID)
	}
	if box.AllowanceKey != "3" || !inStages && (box.ItemID < "item-060" || box.ItemID > "item-065") {
		t.Fatal("generated chest", box)
	}
	f.restart(t)
	if got := f.run(t, runID).Boxes[0]; got.ID != box.ID || got.ItemID != box.ItemID || got.Name != box.Name {
		t.Fatal("reloaded chest", got, box)
	}
	f.send(t, runID, 0, "chest", box.ID)
	if got := f.run(t, runID).Boxes[0]; got.OpenedBy != f.actors[0].ID || box.ItemID != "" && got.DeliveredTo == "" {
		t.Fatal("opened chest", got)
	}
}

// The fixed treasures of map15's __1 z and map17's __1 D hold item 265 from
// generation: reload keeps it, the opener receives it as a tool once, and the
// chest cannot be opened again.
func TestRunFixedTreasureDeliversItem265Once(t *testing.T) {
	for _, c := range []struct {
		d             dungeon.Dungeon
		variant, x, y int
		dir, key      string
	}{
		{mapDef(t, dungeon.NativeMap15ID), 4, 2, 2, "north", "z"}, // z at (2,1)
		{mapDef(t, dungeon.NativeMap17ID), 5, 9, 8, "west", "D"},  // D at (8,8)
	} {
		t.Run(c.d.ID, func(t *testing.T) {
			f, runID, _ := reachTreasure(t, 1, c.d, c.variant, c.x, c.y, c.dir)
			f.restart(t)
			box := f.run(t, runID).Boxes[0]
			if box.ItemID != "item-265" || !box.Fixed || box.AllowanceKey != c.key {
				t.Fatal("reloaded chest", box)
			}
			f.send(t, runID, 0, "chest", box.ID)
			if got := f.handItems(t, 0); !reflect.DeepEqual(got, []string{"item-265"}) {
				t.Fatal("delivered", got)
			}
			f.clock.add(3 * time.Second)
			if _, err := f.command(t, runID, 0, "chest", box.ID); !errors.Is(err, runhost.ErrInvalidAction) {
				t.Fatal("second opening", err)
			}
			if got := f.handItems(t, 0); len(got) != 1 {
				t.Fatal("delivered twice", got)
			}
		})
	}
}
