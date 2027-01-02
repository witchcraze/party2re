package adventure_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil"
)

func TestNormalRunChestUpdatesSummonHand(t *testing.T) {
	f := newNormalFixture(t, 1)
	ctx := t.Context()
	c := f.actors[0]
	runID := f.enter(t, "normal").Command.RunID
	stage, err := f.cfg.Stages.FindByID("stage-24")
	if err != nil {
		t.Fatal(err)
	}
	f.stage(t, runID, func(r *adventure.NormalRun) {
		r.Stage, r.Round = stage, 11
		r.Boxes = []runhost.TreasureBox{
			{ID: "guide", Name: "宝箱A", ItemID: "item-165"},
			{ID: "other", Name: "宝箱B"},
		}
		a := r.Actor(c.ID)
		a.Jobs = corebattle.BattleJobs{JobID: "job-59", SP: 10}
		a.MP = 100
	})
	summonCost := func() int {
		t.Helper()
		obs, err := f.svc.ObserveRun(ctx, c.PlayerID, c.ID)
		if err != nil || obs == nil {
			t.Fatal(obs, err)
		}
		for _, choice := range obs.Choices {
			if choice.Action == "job-59-summon" {
				return choice.MPCost
			}
		}
		t.Fatal("summon choice missing", obs.Choices)
		return -1
	}
	if cost := summonCost(); cost <= 0 {
		t.Fatal("summon starts without a discount", cost)
	}
	if receipt := f.send(t, runID, 0, "chest", "guide"); receipt.Box == nil || receipt.Box.DeliveredTo != "inventory" {
		t.Fatal(receipt)
	}
	f.restart(t)
	a := readStockRoom(t, f, runID).Actor(c.ID)
	if a.HeldToolID == nil || *a.HeldToolID != "item-165" || a.Gear.AccessoryID != "item-165" || !slices.Contains(a.ItemDefinitionIDs, "item-165") {
		t.Fatalf("guide missing from combat hand: %+v", a)
	}
	if got := heldItems(t, f, 0); len(got) != 1 || got[0].DefinitionID != "item-165" || got[0].Quantity != 1 {
		t.Fatal("guide missing from inventory", got)
	}
	if cost := summonCost(); cost != 0 {
		t.Fatal("summon did not use the guide", cost)
	}
}

func TestNormalRunChestRejectsAmbiguousPocket(t *testing.T) {
	f := newNormalFixture(t, 1)
	ctx := t.Context()
	c := f.actors[0]
	pocket, err := item.NewInstance(runhost.ItemTreasurePocket, 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.invs.Save(ctx, coreinventory.Inventory{CharacterID: c.ID, Items: []item.Instance{pocket}}); err != nil {
		t.Fatal(err)
	}
	runID := f.enter(t, "normal").Command.RunID
	f.stage(t, runID, func(r *adventure.NormalRun) {
		r.Round = 11
		r.Boxes = []runhost.TreasureBox{
			{ID: "first", Name: "宝箱A", ItemID: "item-001"},
			{ID: "extra", Name: "宝箱B"},
		}
	})
	if receipt := f.send(t, runID, 0, "chest", "first"); receipt.Box == nil || receipt.Box.DeliveredTo != "depot" {
		t.Fatal(receipt)
	}
	before := readStockRoom(t, f, runID)
	if before.Actor(c.ID).HeldToolID != nil {
		t.Fatal("first chest inferred a held tool")
	}
	f.clock.add(3 * time.Second)
	cmd := actorCommand(f, before, 0, "extra", "chest", "extra")
	if _, err := f.svc.Command(ctx, cmd); !errors.Is(err, runhost.ErrTreasureLimitReached) {
		t.Fatal("extra chest admitted with an ambiguous hand", err)
	}
	if got := readStockRoom(t, f, runID); !reflect.DeepEqual(got, before) {
		t.Fatal("rejection changed saved run")
	}
	if got := heldItems(t, f, 0); !slices.Equal(got, []item.Instance{pocket}) {
		t.Fatal("rejection changed inventory", got)
	}
	if receipt, err := f.store.FindRunReceipt(ctx, runID, cmd.ID); err != nil || receipt != nil {
		t.Fatal("rejection saved a receipt", receipt, err)
	}
}

func TestNormalRunPairedChestClaim(t *testing.T) {
	f := newNormalFixture(t, 2)
	_, lobby := f.waitingParty(t, "normal")
	a := f.actors[0]
	entry, err := f.svc.EnterParty(context.Background(), a.PlayerID, a.ID, lobby)
	if err != nil {
		t.Fatal(err)
	}
	runID := entry.Command.RunID
	f.stage(t, runID, travel10)
	f.send(t, runID, 0, "advance", "")
	r, err := f.store.FindRun(context.Background(), runID)
	if err != nil || len(r.Boxes) == 0 {
		t.Fatal(r, err)
	}
	f.clock.add(3 * time.Second)
	stats := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(worker, op int) error {
		c := f.actors[(worker+op)%2]
		_, err := f.svc.Command(context.Background(), runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: "claim-" + c.ID, Version: r.Version, Action: "chest", TargetID: r.Boxes[0].ID})
		if errors.Is(err, runhost.ErrNoUnopenedTreasure) {
			return nil
		}
		return err
	})
	if stats.Failures != 0 {
		t.Fatal(stats)
	}
	total, inspections := 0, 0
	r, err = f.store.FindRun(context.Background(), runID)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range f.actors {
		inv, err := f.invs.FindByCharacterID(context.Background(), c.ID)
		if err != nil {
			t.Fatal(err)
		}
		dep, err := f.depots.FindByCharacterID(context.Background(), c.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range append(inv.Items, dep.Items...) {
			total += item.Quantity
		}
		inspections += r.Recipients[c.ID].Inspected
	}
	if total != 1 || inspections != 1 || r.Boxes[0].OpenedBy == "" {
		t.Fatal("competing claims duplicated a chest", total, inspections)
	}
	// Only the committed claim logged: its actor row, then the box's content.
	if n := len(r.Log); n < 2 || r.Log[n-2].SpeakerCharacterID != r.Boxes[0].OpenedBy || r.Log[n-1].Treasure == nil ||
		slices.ContainsFunc(r.Log[:n-2], func(row runhost.LogRow) bool {
			return row.Treasure != nil || row.Operation != nil && row.Operation.First.Name == "しらべる"
		}) {
		t.Fatalf("claim rows: %+v", r.Log)
	}
}

func TestNormalRunTreasureCombatInspectionClaimAndReload(t *testing.T) {
	for _, lethal := range []bool{false, true} {
		name := "damaged-then-claim"
		if lethal {
			name = "defeated-no-grant"
		}
		t.Run(name, func(t *testing.T) {
			f := newNormalFixture(t, 2)
			_, lobby := f.waitingParty(t, "normal")
			a := f.actors[0]
			entry, err := f.svc.EnterParty(context.Background(), a.PlayerID, a.ID, lobby)
			if err != nil {
				t.Fatal(err)
			}
			runID := entry.Command.RunID
			f.stage(t, runID, travel10)
			f.send(t, runID, 0, "advance", "")

			var unopenedID, unopenedName, openedID string
			f.stage(t, runID, func(r *adventure.NormalRun) {
				if len(r.Boxes) < 2 {
					t.Fatal(r.Boxes)
				}
				r.Boxes[0].ItemID = "item-001"
				r.Boxes[1].OpenedBy = f.actors[1].ID
				r.Boxes[1].ItemID = "item-002"
				runActorByID(r, a.ID).Jobs = corebattle.BattleJobs{JobID: "job-78", SP: 50}
				unopenedID, unopenedName, openedID = r.Boxes[0].ID, r.Boxes[0].Name, r.Boxes[1].ID
			})

			// Valuation by box ID runs as an explicit operation and opens nothing.
			value := exCommand(t, f, runID, id.New(), "job-78-entry-1")
			value.TargetID = unopenedID
			if _, err := f.svc.Command(context.Background(), value); err != nil {
				t.Fatal("valuation", err)
			}
			if r := readStockRoom(t, f, runID); !r.Boxes[0].IsUnopened() || r.Boxes[0].Combat != nil || r.Version != value.Version+1 {
				t.Fatalf("valuation changed the box: %+v", r.Boxes[0])
			}

			if !lethal {
				// A box an earlier strike damaged stays claimable after reload.
				f.stage(t, runID, func(r *adventure.NormalRun) {
					damaged := runActorByID(r, a.ID).Clone()
					damaged.ID, damaged.Name, damaged.TeamID, damaged.NPC, damaged.HP, damaged.MaxHP = unopenedID, unopenedName, "enemies", true, 700, 1000
					r.Boxes[0].Combat = &damaged
				})
				f.restart(t)
				reloaded := readStockRoom(t, f, runID)
				state, frame, _, err := reloaded.ProjectCombat(a.ID)
				if err != nil || !slices.Equal(frame.EnemyIDs, []string{unopenedID}) || len(state.Actors) != 3 ||
					reloaded.Boxes[0].Combat == nil || reloaded.Boxes[0].Combat.HP >= 1000 {
					t.Fatalf("reloaded projected chest wrong: frame=%+v box=%+v err=%v", frame, reloaded.Boxes[0], err)
				}
				f.clock.add(3 * time.Second)
				opened := runhost.Command{PlayerID: a.PlayerID, ActorID: a.ID, RunID: runID, ID: id.New(), Version: reloaded.Version, Action: "chest", TargetID: openedID}
				if _, err := f.svc.Command(context.Background(), opened); !errors.Is(err, adventure.ErrNoUnopenedTreasure) {
					t.Fatalf("opened chest admitted: %v", err)
				}
				claimCmd := runhost.Command{PlayerID: a.PlayerID, ActorID: a.ID, RunID: runID, ID: id.New(), Version: reloaded.Version, Action: "chest", TargetID: unopenedID}
				receipt, err := f.svc.Command(context.Background(), claimCmd)
				if err != nil || receipt.Box == nil || receipt.Box.OpenedBy != a.ID {
					t.Fatalf("claim failed: %+v err=%v", receipt, err)
				}
				// Replay preserves single delivery.
				again, err := f.svc.Command(context.Background(), claimCmd)
				if err != nil || again.Box.ID != receipt.Box.ID {
					t.Fatalf("replay failed: %+v err=%v", again, err)
				}
				if got := countItem(t, f, a.ID, "item-001"); got != 1 {
					t.Fatalf("expected single delivery of item-001, got %d", got)
				}
				afterClaim, err := f.store.FindRun(context.Background(), runID)
				if err != nil {
					t.Fatal(err)
				}
				if _, nextFrame, _, err := afterClaim.ProjectCombat(a.ID); err != nil || len(nextFrame.EnemyIDs) != 0 {
					t.Fatalf("claimed box stayed in opposing pool: %+v err=%v", nextFrame, err)
				}
				// shiraberu's actor row names the box; the NPC row reports its content (_npc_action.cgi:63–82).
				box := afterClaim.Boxes[0]
				claimRow := runhost.LoggedOperation{First: runhost.LoggedStep{Name: "しらべる", Target: &runhost.LoggedName{Name: unopenedName, NPC: true}}}
				treasure := runhost.TreasureResult{Opener: a.Name, Item: box.ItemName, DeliveredTo: box.DeliveredTo}
				if n := len(afterClaim.Log); n < 2 || !reflect.DeepEqual(afterClaim.Log[n-2].Operation, &claimRow) || afterClaim.Log[n-1].Name != "" ||
					afterClaim.Log[n-1].Treasure == nil || !reflect.DeepEqual(*afterClaim.Log[n-1].Treasure, treasure) || box.ItemName == "" {
					t.Fatalf("claim rows: %+v (box %+v)", afterClaim.Log, box)
				}
			} else {
				// A box an earlier strike defeated grants nothing and cannot be claimed.
				f.stage(t, runID, func(r *adventure.NormalRun) { r.Boxes[0].Defeated = true })
				f.restart(t)
				reloaded := readStockRoom(t, f, runID)
				_, frame, _, err := reloaded.ProjectCombat(a.ID)
				if err != nil || len(frame.EnemyIDs) != 0 {
					t.Fatalf("defeated box still in opposing pool: %+v err=%v", frame, err)
				}
				f.clock.add(3 * time.Second)
				if _, err := f.svc.Command(context.Background(), runhost.Command{PlayerID: a.PlayerID, ActorID: a.ID, RunID: runID, ID: id.New(), Version: reloaded.Version, Action: "chest", TargetID: unopenedID}); !errors.Is(err, adventure.ErrNoUnopenedTreasure) {
					t.Fatalf("defeated box claimable: %v", err)
				}
				if got := countItem(t, f, a.ID, "item-001"); got != 0 {
					t.Fatalf("defeated box leaked treasure item: %d", got)
				}
			}
		})
	}
}

func TestNormalRunStage25EXChestOrbAppliesBeforeTailLevel(t *testing.T) {
	setup := func(t *testing.T, exp, pendingEXP, inspected int, heldTool string) (*normalFixture, string, corecharacter.Character) {
		t.Helper()
		f := newNormalFixture(t, 1)
		f.rng.floatVal = 0.99
		c := f.actors[0]
		c.Level, c.Experience, c.JobID = 10, exp, "job-01"
		c.Stats = corecharacter.Stats{MaxHP: 100, HP: 100, MaxMP: 20, MP: 20, Attack: 20, Defense: 20, Agility: 20}
		if err := f.chars.Update(t.Context(), c); err != nil {
			t.Fatal(err)
		}
		if heldTool != "" {
			inst, err := item.NewInstance(heldTool, 1)
			if err != nil {
				t.Fatal(err)
			}
			if err := f.invs.Save(t.Context(), coreinventory.Inventory{CharacterID: c.ID, Items: []item.Instance{inst}}); err != nil {
				t.Fatal(err)
			}
		}
		runID := f.enter(t, adventure.CrawlModeNormal).Command.RunID
		stage, err := f.cfg.Stages.FindByID("stage-25")
		if err != nil {
			t.Fatal(err)
		}
		f.stage(t, runID, func(r *adventure.NormalRun) {
			r.Stage, r.Round, r.EXUnlocked = stage, adventure.EXTreasureFloor, true
			r.Battle.SpecialBossField = false
			r.Boxes = []runhost.TreasureBox{{ID: "ex-orb", Name: "普通の宝箱A", ItemID: "item-152"}}
			p := r.Recipients[c.ID]
			p.Inspected = inspected
			p.Pending.EXP = pendingEXP
			r.Recipients[c.ID] = p
			a := r.Actor(c.ID)
			a.Jobs.JobID = "job-01"
			a.MaxHP, a.HP = 100, 100
			if heldTool != "" {
				a.SetHeldTool(heldTool)
			}
		})
		return f, runID, c
	}

	t.Run("hand delivery rolls back on late failure and applies +8 max HP once", func(t *testing.T) {
		f, runID, c := setup(t, 1000, 0, 0, "")
		beforeRun := readStockRoom(t, f, runID)
		cmd := actorCommand(f, beforeRun, 0, "orb-claim", "chest", "ex-orb")
		f.clock.add(3 * time.Second)

		f.store.failWrite.Store(true)
		if _, err := f.svc.Command(t.Context(), cmd); err == nil {
			t.Fatal("late receipt failure committed chest growth")
		}
		f.store.failWrite.Store(false)

		if got, err := f.chars.FindByID(t.Context(), c.ID); err != nil || got.Level != 10 || got.Experience != 1000 || got.Stats.MaxHP != 100 {
			t.Fatalf("failed claim mutated SQL character: %+v err=%v", got, err)
		}
		if got := heldItems(t, f, 0); len(got) != 0 {
			t.Fatalf("failed claim leaked inventory: %+v", got)
		}
		if dep, err := f.depots.FindByCharacterID(t.Context(), c.ID); err != nil || len(dep.Items) != 0 {
			t.Fatalf("failed claim leaked depot: %+v err=%v", dep, err)
		}
		if after := readStockRoom(t, f, runID); !reflect.DeepEqual(after, beforeRun) {
			t.Fatalf("failed claim mutated run: %+v", after)
		}

		receipt, err := f.svc.Command(t.Context(), cmd)
		if err != nil || receipt.Box == nil || receipt.Box.DeliveredTo != "inventory" {
			t.Fatalf("chest claim failed: %+v err=%v", receipt, err)
		}
		got, err := f.chars.FindByID(t.Context(), c.ID)
		if err != nil || got.Level != 11 || got.Experience != 1000 || got.Stats.MaxHP != 108 {
			t.Fatalf("SQL character = level:%d exp:%d maxHP:%d err=%v, want level:11 exp:1000 maxHP:108", got.Level, got.Experience, got.Stats.MaxHP, err)
		}
		actor := readStockRoom(t, f, runID).Actor(c.ID)
		if actor.HeldToolID == nil || *actor.HeldToolID != "item-152" || actor.Gear.AccessoryID != "item-152" || actor.MaxHP != 108 {
			t.Fatalf("saved actor = %+v, want held item-152 and maxHP 108", actor)
		}

		f.restart(t)
		draws := f.rng.calls.Load()
		replay, err := f.svc.Command(t.Context(), cmd)
		if err != nil || !reflect.DeepEqual(replay, receipt) || f.rng.calls.Load() != draws {
			t.Fatalf("replay = %+v (calls=%d->%d) err=%v", replay, draws, f.rng.calls.Load(), err)
		}
		if again, err := f.chars.FindByID(t.Context(), c.ID); err != nil || again.Level != 11 || again.Stats.MaxHP != 108 {
			t.Fatalf("replay changed SQL character: %+v err=%v", again, err)
		}
		if inv := heldItems(t, f, 0); len(inv) != 1 || inv[0].DefinitionID != "item-152" || inv[0].Quantity != 1 {
			t.Fatalf("replay duplicated inventory: %+v", inv)
		}
	})

	t.Run("depot delivery gives no orb bonus and counts pending EXP once for one level", func(t *testing.T) {
		f, runID, c := setup(t, 990, 1000, 0, "item-001")
		receipt := f.send(t, runID, 0, "chest", "ex-orb")
		if receipt.Box == nil || receipt.Box.DeliveredTo != "depot" {
			t.Fatalf("box delivery = %+v, want depot", receipt.Box)
		}
		got, err := f.chars.FindByID(t.Context(), c.ID)
		if err != nil || got.Level != 11 || got.Experience != 1990 || got.Stats.MaxHP != 107 {
			t.Fatalf("SQL character = level:%d exp:%d maxHP:%d err=%v, want level:11 exp:1990 maxHP:107", got.Level, got.Experience, got.Stats.MaxHP, err)
		}
		actor := readStockRoom(t, f, runID).Actor(c.ID)
		if actor.HeldToolID == nil || *actor.HeldToolID != "item-001" || actor.MaxHP != 107 {
			t.Fatalf("saved actor = %+v, want held item-001 and maxHP 107", actor)
		}
		if dep, err := f.depots.FindByCharacterID(t.Context(), c.ID); err != nil || len(dep.Items) != 1 || dep.Items[0].DefinitionID != "item-152" {
			t.Fatalf("depot = %+v err=%v", dep, err)
		}
	})

	t.Run("pocket replacement delivers orb to hand and applies +8 max HP once", func(t *testing.T) {
		f, runID, c := setup(t, 990, 1000, 1, runhost.ItemTreasurePocket)
		receipt := f.send(t, runID, 0, "chest", "ex-orb")
		if receipt.Box == nil || receipt.Box.DeliveredTo != "inventory" {
			t.Fatalf("box delivery = %+v, want inventory", receipt.Box)
		}
		got, err := f.chars.FindByID(t.Context(), c.ID)
		if err != nil || got.Level != 11 || got.Experience != 1990 || got.Stats.MaxHP != 108 {
			t.Fatalf("SQL character = level:%d exp:%d maxHP:%d err=%v, want level:11 exp:1990 maxHP:108", got.Level, got.Experience, got.Stats.MaxHP, err)
		}
		actor := readStockRoom(t, f, runID).Actor(c.ID)
		if actor.HeldToolID == nil || *actor.HeldToolID != "item-152" || actor.MaxHP != 108 {
			t.Fatalf("saved actor = %+v, want held item-152 and maxHP 108", actor)
		}
		if inv := heldItems(t, f, 0); len(inv) != 1 || inv[0].DefinitionID != "item-152" || inv[0].Quantity != 1 {
			t.Fatalf("inventory = %+v, want only item-152", inv)
		}
	})
}

func TestNormalRunChestAwardVisibleToEarlyBattleEffects(t *testing.T) {
	setup := func(t *testing.T, boxItem, heldTool string, inspected int, stageActor func(*corebattle.LifetimeActor)) (*normalFixture, string, corecharacter.Character) {
		t.Helper()
		f := newNormalFixture(t, 1)
		f.rng.floatVal = 0.5
		c := f.actors[0]
		if heldTool != "" {
			inst, err := item.NewInstance(heldTool, 1)
			if err != nil {
				t.Fatal(err)
			}
			if err := f.invs.Save(t.Context(), coreinventory.Inventory{CharacterID: c.ID, Items: []item.Instance{inst}}); err != nil {
				t.Fatal(err)
			}
		}
		runID := f.enter(t, adventure.CrawlModeNormal).Command.RunID
		f.stage(t, runID, func(r *adventure.NormalRun) {
			r.Round = 11
			r.Boxes = []runhost.TreasureBox{{ID: "award-box", Name: "宝箱A", ItemID: boxItem}}
			p := r.Recipients[c.ID]
			p.Inspected = inspected
			r.Recipients[c.ID] = p
			a := r.Actor(c.ID)
			if heldTool != "" {
				a.SetHeldTool(heldTool)
			}
			if stageActor != nil {
				stageActor(a)
			}
		})
		return f, runID, c
	}

	t.Run("item164 hand award absorbs surviving temporary effect, rolls back on late failure, and replays cleanly", func(t *testing.T) {
		f, runID, c := setup(t, "item-164", "", 0, func(a *corebattle.LifetimeActor) {
			a.Temporary = corebattle.TemporaryCovering
			a.Tension = 1
		})
		beforeRun := readStockRoom(t, f, runID)
		cmd := actorCommand(f, beforeRun, 0, "item164-hand", "chest", "award-box")
		f.clock.add(3 * time.Second)

		f.store.failWrite.Store(true)
		if _, err := f.svc.Command(t.Context(), cmd); err == nil {
			t.Fatal("late receipt failure committed item164 chest claim")
		}
		f.store.failWrite.Store(false)

		if got := heldItems(t, f, 0); len(got) != 0 {
			t.Fatalf("failed claim leaked inventory: %+v", got)
		}
		if dep, err := f.depots.FindByCharacterID(t.Context(), c.ID); err != nil || len(dep.Items) != 0 {
			t.Fatalf("failed claim leaked depot: %+v err=%v", dep, err)
		}
		if after := readStockRoom(t, f, runID); !reflect.DeepEqual(after, beforeRun) {
			t.Fatalf("failed claim mutated run: %+v", after)
		}

		receipt, err := f.svc.Command(t.Context(), cmd)
		if err != nil || receipt.Box == nil || receipt.Box.DeliveredTo != "inventory" {
			t.Fatalf("chest claim failed: %+v err=%v", receipt, err)
		}
		actor := readStockRoom(t, f, runID).Actor(c.ID)
		if actor.HeldToolID == nil || *actor.HeldToolID != "item-164" || actor.Gear.AccessoryID != "item-164" {
			t.Fatalf("saved actor hand = %+v, want item-164", actor)
		}
		if actor.Temporary != "" {
			t.Fatalf("temporary effect = %q, want absorbed by newly awarded item-164", actor.Temporary)
		}
		if actor.Tension != 1 {
			t.Fatalf("tension = %v, want 1 (0.5 draw skips bonus)", actor.Tension)
		}
		if inv := heldItems(t, f, 0); len(inv) != 1 || inv[0].DefinitionID != "item-164" || inv[0].Quantity != 1 {
			t.Fatalf("inventory = %+v, want single item-164", inv)
		}

		f.restart(t)
		draws := f.rng.calls.Load()
		replay, err := f.svc.Command(t.Context(), cmd)
		if err != nil || !reflect.DeepEqual(replay, receipt) || f.rng.calls.Load() != draws {
			t.Fatalf("replay = %+v (calls=%d->%d) err=%v", replay, draws, f.rng.calls.Load(), err)
		}
		if inv := heldItems(t, f, 0); len(inv) != 1 || inv[0].DefinitionID != "item-164" || inv[0].Quantity != 1 {
			t.Fatalf("replay duplicated inventory: %+v", inv)
		}
		if after := readStockRoom(t, f, runID).Actor(c.ID); after.Temporary != "" || after.Tension != 1 {
			t.Fatalf("replay changed actor effects: %+v", after)
		}
	})

	t.Run("depot delivery with occupied hand preserves initial hand and temporary effect", func(t *testing.T) {
		f, runID, c := setup(t, "item-164", "item-001", 0, func(a *corebattle.LifetimeActor) {
			a.Temporary = corebattle.TemporaryCovering
			a.Tension = 1
		})
		receipt := f.send(t, runID, 0, "chest", "award-box")
		if receipt.Box == nil || receipt.Box.DeliveredTo != "depot" {
			t.Fatalf("box delivery = %+v, want depot", receipt.Box)
		}
		actor := readStockRoom(t, f, runID).Actor(c.ID)
		if actor.HeldToolID == nil || *actor.HeldToolID != "item-001" {
			t.Fatalf("saved actor hand = %+v, want item-001", actor)
		}
		if actor.Temporary != corebattle.TemporaryCovering {
			t.Fatalf("temporary effect = %q, want %q preserved on depot delivery", actor.Temporary, corebattle.TemporaryCovering)
		}
		if inv := heldItems(t, f, 0); len(inv) != 1 || inv[0].DefinitionID != "item-001" {
			t.Fatalf("inventory = %+v, want item-001", inv)
		}
		if dep, err := f.depots.FindByCharacterID(t.Context(), c.ID); err != nil || len(dep.Items) != 1 || dep.Items[0].DefinitionID != "item-164" {
			t.Fatalf("depot = %+v err=%v", dep, err)
		}
	})

	t.Run("lost delivery with full depot preserves initial hand and temporary effect", func(t *testing.T) {
		f, runID, c := setup(t, "item-164", "item-001", 0, func(a *corebattle.LifetimeActor) {
			a.Temporary = corebattle.TemporaryCovering
			a.Tension = 1
		})
		dep, err := depot.FindOrCreate(t.Context(), f.depots, c)
		if err != nil {
			t.Fatal(err)
		}
		for range dep.Capacity {
			filler, err := item.NewInstance("item-001", 1)
			if err != nil {
				t.Fatal(err)
			}
			dep.AppendDelivery(filler)
		}
		if err := f.depots.Save(t.Context(), dep); err != nil {
			t.Fatal(err)
		}
		receipt := f.send(t, runID, 0, "chest", "award-box")
		if receipt.Box == nil || receipt.Box.DeliveredTo != "lost" {
			t.Fatalf("box delivery = %+v, want lost", receipt.Box)
		}
		actor := readStockRoom(t, f, runID).Actor(c.ID)
		if actor.HeldToolID == nil || *actor.HeldToolID != "item-001" {
			t.Fatalf("saved actor hand = %+v, want item-001", actor)
		}
		if actor.Temporary != corebattle.TemporaryCovering {
			t.Fatalf("temporary effect = %q, want %q preserved on lost delivery", actor.Temporary, corebattle.TemporaryCovering)
		}
	})

	t.Run("pocket replacement delivers item164 to hand and absorbs temporary effect", func(t *testing.T) {
		f, runID, c := setup(t, "item-164", runhost.ItemTreasurePocket, 1, func(a *corebattle.LifetimeActor) {
			a.Temporary = corebattle.TemporaryCovering
			a.Tension = 1
		})
		receipt := f.send(t, runID, 0, "chest", "award-box")
		if receipt.Box == nil || receipt.Box.DeliveredTo != "inventory" {
			t.Fatalf("box delivery = %+v, want inventory", receipt.Box)
		}
		actor := readStockRoom(t, f, runID).Actor(c.ID)
		if actor.HeldToolID == nil || *actor.HeldToolID != "item-164" || actor.Temporary != "" {
			t.Fatalf("saved actor = %+v, want item-164 with absorbed temporary effect", actor)
		}
		if inv := heldItems(t, f, 0); len(inv) != 1 || inv[0].DefinitionID != "item-164" || inv[0].Quantity != 1 {
			t.Fatalf("inventory = %+v, want single item-164", inv)
		}
	})

	t.Run("newly awarded item193 revives and is consumed within the same chest command", func(t *testing.T) {
		f, runID, c := setup(t, "item-193", "", 0, func(a *corebattle.LifetimeActor) {
			a.MaxHP, a.HP = 100, 1
			a.Status = corebattle.StatusDeadlyPoison
		})
		beforeRun := readStockRoom(t, f, runID)
		cmd := actorCommand(f, beforeRun, 0, "item193-consume", "chest", "award-box")
		f.clock.add(3 * time.Second)

		receipt, err := f.svc.Command(t.Context(), cmd)
		if err != nil || receipt.Box == nil || receipt.Box.DeliveredTo != "inventory" {
			t.Fatalf("chest claim failed: %+v err=%v", receipt, err)
		}
		actor := readStockRoom(t, f, runID).Actor(c.ID)
		if actor.HP != 50 || actor.Status != corebattle.StatusDofuu {
			t.Fatalf("saved actor = HP:%d Status:%q, want HP:50 Status:%q", actor.HP, actor.Status, corebattle.StatusDofuu)
		}
		if actor.HeldToolID == nil || *actor.HeldToolID != "" {
			t.Fatalf("saved actor hand = %v, want empty after same-command consumption", actor.HeldToolID)
		}
		if inv := heldItems(t, f, 0); len(inv) != 0 {
			t.Fatalf("inventory = %+v, want empty after same-command consumption", inv)
		}

		f.restart(t)
		draws := f.rng.calls.Load()
		replay, err := f.svc.Command(t.Context(), cmd)
		if err != nil || !reflect.DeepEqual(replay, receipt) || f.rng.calls.Load() != draws {
			t.Fatalf("replay = %+v (calls=%d->%d) err=%v", replay, draws, f.rng.calls.Load(), err)
		}
		if inv := heldItems(t, f, 0); len(inv) != 0 {
			t.Fatalf("replay mutated inventory: %+v", inv)
		}
	})
}
