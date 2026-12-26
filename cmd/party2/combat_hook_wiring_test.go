package main

import (
	"context"
	"fmt"
	"testing"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/boss"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/eventplaza"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/monster"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func TestMonsterTamerProductionHook(t *testing.T) {
	f := newHookWiringFixture(t, testutil.OpenValkey(t))
	// Leave Monster injection to wireHooks.
	var err error
	f.cmbt.battle, err = battle.NewService(
		battle.WithCharacterRepository(f.core.charRepo),
		battle.WithInventoryRepository(f.core.invRepo),
		battle.WithEquipmentRepository(f.econ.equipRepo),
		battle.WithTransactionProvider(f.core.txProvider))
	if err != nil {
		t.Fatal(err)
	}
	wireHooks(f.core, f.cmbt, f.econ, f.misc, f.soc)
	ctx := context.Background()
	if _, err := f.cmbt.battle.ApplyPostBattleResult(ctx, battle.ApplyPostBattleRequest{
		CharacterIDs:         []string{f.char.ID},
		RecipientCharacterID: f.char.ID,
		RecipientRewards:     map[string]corebattle.Reward{f.char.ID: {}},
		BattleResult:         corebattle.PartyBattleResult{Outcome: corebattle.OutcomeWin, RemainingHP: map[string]int{f.char.ID: f.char.Stats.HP}},
		ExplicitDefeats: []battle.ExplicitDefeat{{
			Monster: battle.DefeatedMonsterRecord{MonsterID: "monster-002", MonsterName: "Slime"},
			Capture: true,
		}},
	}); err != nil {
		t.Fatal(err)
	}
	stored, err := f.misc.monsterRepo.ListByCharacterIDAndLocation(ctx, f.char.ID, monster.LocationBox)
	if err != nil || len(stored) != 1 || stored[0].MonsterID != "monster-002" {
		t.Fatalf("production tamer connection = %+v, %v", stored, err)
	}
}

func TestBossVictoryBanquetProductionHook(t *testing.T) {
	client := testutil.OpenValkey(t)
	f := newHookWiringFixture(t, client)
	tracker := &victoryCrowdTracker{}
	plaza, err := eventplaza.NewService(
		tracker, noVisitors, &struct{ eventplaza.CharacterRepository }{}, &struct{ economy.InventoryRepository }{}, eventplaza.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	f.misc.eventplaza = plaza
	wireHooks(f.core, f.cmbt, f.econ, f.misc, f.soc)
	ctx := context.Background()
	f.char.Stats.HP, f.char.Stats.MaxHP = 500, 500
	if err := f.core.charRepo.Update(ctx, f.char); err != nil {
		t.Fatal(err)
	}
	// A private slot keeps this room apart from the shared stage rooms; its enemies are already defeated.
	runID, err := f.cmbt.boss.Open(ctx, "test:"+id.New(), runhost.Admission{StageID: "king1", Name: "test", Speed: 12}, func(r *boss.Run) { r.Round = 1 })
	if err != nil {
		t.Fatal(err)
	}
	joined, err := f.cmbt.boss.Join(ctx, f.char.PlayerID, f.char.ID, runID, id.New())
	if err != nil {
		t.Fatal(err)
	}
	if obs, err := f.cmbt.normal.ObserveRun(ctx, f.char.PlayerID, f.char.ID); err != nil || obs != nil {
		t.Fatalf("normal ObserveRun observed sealing run: obs=%+v err=%v", obs, err)
	}
	if obs, err := f.cmbt.boss.ObserveRun(ctx, f.char.PlayerID, f.char.ID); err != nil || obs == nil || obs.RunID != runID {
		t.Fatalf("boss ObserveRun: obs=%+v err=%v", obs, err)
	}
	if active, err := f.cmbt.normal.GetActorRun(ctx, f.char.PlayerID, f.char.ID); err != nil || active == nil || active.RunID != runID {
		t.Fatalf("normal GetActorRun lost shared enrollment: active=%+v err=%v", active, err)
	}
	cmd := runhost.Command{PlayerID: f.char.PlayerID, ActorID: f.char.ID, RunID: runID, ID: id.New(), Version: joined.Version, Action: "seal"}
	if _, err := f.cmbt.boss.Command(ctx, cmd); err != nil {
		t.Fatalf("seal: %v", err)
	}
	// A replay returns the receipt without celebrating again.
	if _, err := f.cmbt.boss.Command(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	if tracker.calls != 1 {
		t.Fatalf("production banquet calls = %d", tracker.calls)
	}
}

func TestGvGExitTavernProductionHook(t *testing.T) {
	f := newHookWiringFixture(t, testutil.OpenValkey(t))
	ctx := context.Background()

	// Create 3 guild leaders for affordable, unaffordable, and no-delivery exit paths.
	g1, c1, err := database.CreateTestGuildWithLeader(ctx, f.db, fmt.Sprintf("GvGHook1_%s", id.New()[:8]), 500)
	if err != nil {
		t.Fatal(err)
	}
	g2, c2, err := database.CreateTestGuildWithLeader(ctx, f.db, fmt.Sprintf("GvGHook2_%s", id.New()[:8]), 500)
	if err != nil {
		t.Fatal(err)
	}
	g3, c3, err := database.CreateTestGuildWithLeader(ctx, f.db, fmt.Sprintf("GvGHook3_%s", id.New()[:8]), 500)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		for _, gid := range []string{g1.ID, g2.ID, g3.ID} {
			if _, err := f.db.ExecContext(cleanupCtx, "DELETE FROM guilds WHERE id = ?", gid); err != nil {
				t.Error(err)
			}
		}
		for _, ch := range []struct{ id, playerID string }{
			{c1.ID, c1.PlayerID},
			{c2.ID, c2.PlayerID},
			{c3.ID, c3.PlayerID},
		} {
			if err := f.core.charRepo.Delete(cleanupCtx, ch.id); err != nil {
				t.Error(err)
			}
			if _, err := f.db.ExecContext(cleanupCtx, "DELETE FROM players WHERE id = ?", ch.playerID); err != nil {
				t.Error(err)
			}
		}
	})
	for _, gid := range []string{g1.ID, g2.ID, g3.ID} {
		if _, err := f.db.ExecContext(ctx, "UPDATE guilds SET color = '#FF3333' WHERE id = ?", gid); err != nil {
			t.Fatal(err)
		}
	}

	// c1: affordable delivery (tavern_water: 20G).
	if _, err := f.misc.tavern.OrderMeal(ctx, c1.ID, "tavern_water"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.misc.tavern.ReserveDelivery(ctx, c1.ID, "tavern_water"); err != nil {
		t.Fatal(err)
	}
	c1Before, err := f.core.charRepo.FindByID(ctx, c1.ID)
	if err != nil {
		t.Fatal(err)
	}

	// c2: unaffordable delivery (tavern_curry: 400G, wallet 10G).
	if _, err := f.misc.tavern.OrderMeal(ctx, c2.ID, "tavern_water"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.misc.tavern.ReserveDelivery(ctx, c2.ID, "tavern_curry"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecContext(ctx, "UPDATE characters SET money = 10 WHERE id = ?", c2.ID); err != nil {
		t.Fatal(err)
	}

	// c3: fullness without delivery reservation.
	if _, err := f.misc.tavern.OrderMeal(ctx, c3.ID, "tavern_water"); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name         string
		charID       string
		wantMoney    int
		wantEaten    int
		wantDelivery bool
	}{
		{"affordable", c1.ID, c1Before.Money - 20, 2, true},
		{"unaffordable", c2.ID, 10, 1, true},
		{"no order", c3.ID, 500 - 20, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			room, err := f.cmbt.gvg.CreateRoom(ctx, tc.charID, gvg.CreateRoomRequest{Name: "Hook-" + tc.charID, MaxMembers: 2, TargetWins: 1})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.cmbt.gvg.LeaveRoom(ctx, tc.charID, room.Room.ID); err != nil {
				t.Fatalf("LeaveRoom(%s): %v", tc.name, err)
			}
			gotChar, err := f.core.charRepo.FindByID(ctx, tc.charID)
			if err != nil {
				t.Fatal(err)
			}
			if gotChar.Money != tc.wantMoney {
				t.Fatalf("Money = %d, want %d", gotChar.Money, tc.wantMoney)
			}
			tStatus, err := f.misc.tavern.GetStatus(ctx, tc.charID)
			if err != nil {
				t.Fatal(err)
			}
			if tStatus.IsFull || (tStatus.DeliveryReservation != nil) != tc.wantDelivery {
				t.Fatalf("tavern status = %+v, want IsFull=false hasDelivery=%v", tStatus, tc.wantDelivery)
			}
			var mealsEaten int
			if err := f.db.QueryRowContext(ctx, `SELECT total_meals_eaten FROM tavern_character_status WHERE character_id = ?`, tc.charID).Scan(&mealsEaten); err != nil {
				t.Fatal(err)
			}
			if mealsEaten != tc.wantEaten {
				t.Fatalf("total_meals_eaten = %d, want %d", mealsEaten, tc.wantEaten)
			}
			var deliveryDone bool
			if err := f.db.QueryRowContext(ctx, `SELECT delivery_done FROM gvg_exit_claims WHERE room_id = ? AND character_id = ? AND join_id = ?`, room.Room.ID, tc.charID, room.Members[0].JoinID).Scan(&deliveryDone); err != nil {
				t.Fatal(err)
			}
			if !deliveryDone {
				t.Fatal("expected delivery_done = true")
			}
		})
	}
}

func TestPvPExitTavernProductionHook(t *testing.T) {
	f := newHookWiringFixture(t, testutil.OpenValkey(t))
	ctx := context.Background()

	f.char.Money = 500
	f.char.Stats.HP, f.char.Stats.MaxHP = 20, 100
	if err := f.core.charRepo.Update(ctx, f.char); err != nil {
		t.Fatal(err)
	}
	shoes, err := coreitem.NewInstance("item-105", 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.core.invRepo.Save(ctx, coreinventory.Inventory{CharacterID: f.char.ID, Items: []coreitem.Instance{shoes}}); err != nil {
		t.Fatal(err)
	}
	if err := f.econ.equipRepo.Save(ctx, coreequipment.Equipment{CharacterID: f.char.ID, Slots: map[coreitem.Slot]string{coreitem.SlotAccessory: shoes.ID}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.misc.tavern.OrderMeal(ctx, f.char.ID, "tavern_water"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.misc.tavern.ReserveDelivery(ctx, f.char.ID, "tavern_water"); err != nil {
		t.Fatal(err)
	}

	room, err := f.cmbt.pvp.CreateRoom(ctx, f.char.ID, pvp.CreateRoomRequest{Name: questName("PvPHook"), Bet: 50, MaxMembers: 2, TargetWins: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		if _, err := f.db.ExecContext(cleanupCtx, "DELETE FROM pvp_character_claims WHERE room_id = ?", room.Room.ID); err != nil {
			t.Errorf("cleanup DELETE pvp_character_claims %s: %v", room.Room.ID, err)
		}
		if _, err := f.db.ExecContext(cleanupCtx, "DELETE FROM pvp_room_transitions WHERE room_id = ?", room.Room.ID); err != nil {
			t.Errorf("cleanup DELETE pvp_room_transitions %s: %v", room.Room.ID, err)
		}
	})
	if _, err := f.cmbt.pvp.LeaveRoom(ctx, f.char.ID, room.Room.ID); err != nil {
		t.Fatalf("LeaveRoom: %v", err)
	}
	gotChar, err := f.core.charRepo.FindByID(ctx, f.char.ID)
	if err != nil {
		t.Fatal(err)
	}
	// OrderMeal spent 20G and healed +40 HP (480G, 60 HP); LeaveRoom refunds bet (50G),
	// claims delivery (-20G -> 460G, +40 HP -> 100 HP), and adds pre-start fatigue +1.
	if gotChar.Money != 460 || gotChar.Stats.HP != 100 || gotChar.Tired != 1 {
		t.Fatalf("unexpected char after PvP exit: Money=%d HP=%d Tired=%d", gotChar.Money, gotChar.Stats.HP, gotChar.Tired)
	}
	tStatus, err := f.misc.tavern.GetStatus(ctx, f.char.ID)
	if err != nil || tStatus.IsFull || tStatus.DeliveryReservation == nil {
		t.Fatalf("unexpected tavern status: %+v err=%v", tStatus, err)
	}
}

func TestRunHostExitTavernProductionHook(t *testing.T) {
	f := newHookWiringFixture(t, testutil.OpenValkey(t))
	ctx := context.Background()

	newExitChar := func(t *testing.T, money, hp, maxHP, mp, maxMP int) corecharacter.Character {
		t.Helper()
		c, err := database.CreateTestCharacterWithFunds(ctx, f.db, "Exit_"+id.New()[:8], money)
		if err != nil {
			t.Fatal(err)
		}
		c.Stats.HP, c.Stats.MaxHP = hp, maxHP
		c.Stats.MP, c.Stats.MaxMP = mp, maxMP
		if err := f.core.charRepo.Update(ctx, c); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			cleanupCtx := context.Background()
			if err := f.core.charRepo.Delete(cleanupCtx, c.ID); err != nil {
				t.Error(err)
			}
			if _, err := f.db.ExecContext(cleanupCtx, "DELETE FROM players WHERE id = ?", c.PlayerID); err != nil {
				t.Error(err)
			}
		})
		return c
	}

	assertDeliveryState := func(t *testing.T, charID string, wantMoney, wantHP, wantMP, wantEaten int, wantReservation bool) {
		t.Helper()
		gotChar, err := f.core.charRepo.FindByID(ctx, charID)
		if err != nil {
			t.Fatal(err)
		}
		if gotChar.Money != wantMoney || gotChar.Stats.HP != wantHP || gotChar.Stats.MP != wantMP {
			t.Fatalf("char=%+v, want Money=%d HP=%d MP=%d", gotChar, wantMoney, wantHP, wantMP)
		}
		st, err := f.misc.tavern.GetStatus(ctx, charID)
		if err != nil {
			t.Fatal(err)
		}
		if st.IsFull || (st.DeliveryReservation != nil) != wantReservation {
			t.Fatalf("tavern status=%+v, want IsFull=false reservation=%v", st, wantReservation)
		}
		var eaten int
		if err := f.db.QueryRowContext(ctx, `SELECT total_meals_eaten FROM tavern_character_status WHERE character_id = ?`, charID).Scan(&eaten); err != nil {
			t.Fatal(err)
		}
		if eaten != wantEaten {
			t.Fatalf("total_meals_eaten=%d, want %d", eaten, wantEaten)
		}
	}

	t.Run("normal", func(t *testing.T) {
		// Affordable: OrderMeal(tavern_water: 20G, +40 HP -> 500-20=480G, 55+40=95 HP) +
		// ReserveDelivery(tavern_tomato_juice: 100G, +10 HP, +80 MP -> 380G, clamped 100 HP, 90 MP).
		paid := newExitChar(t, 500, 55, 100, 10, 100)
		if _, err := f.misc.tavern.OrderMeal(ctx, paid.ID, "tavern_water"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.misc.tavern.ReserveDelivery(ctx, paid.ID, "tavern_tomato_juice"); err != nil {
			t.Fatal(err)
		}
		entry, err := f.cmbt.normal.Enroll(ctx, paid.PlayerID, id.New(), runhost.Admission{ActorID: paid.ID, Name: questName("NormalPaid"), StageID: adventure.StarterAdventure, Mode: adventure.CrawlModeNormal, Speed: 18})
		if err != nil {
			t.Fatal(err)
		}
		receipt, err := f.cmbt.normal.Command(ctx, runhost.Command{PlayerID: paid.PlayerID, ActorID: paid.ID, RunID: entry.Command.RunID, ID: id.New(), Version: entry.Version, Action: "exit"})
		if err != nil {
			t.Fatalf("normal paid exit: %v", err)
		}
		if receipt.Delivery == nil || receipt.Delivery.ItemName != "完熟トマトジュース" || !receipt.Delivery.Paid {
			t.Fatalf("normal paid delivery=%+v", receipt.Delivery)
		}
		assertDeliveryState(t, paid.ID, 380, 100, 90, 2, true)

		// Unaffordable: fullness resets and standing order remains active without charge.
		unpaid := newExitChar(t, 50, 40, 100, 20, 100)
		if _, err := f.misc.tavern.OrderMeal(ctx, unpaid.ID, "tavern_water"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.misc.tavern.ReserveDelivery(ctx, unpaid.ID, "tavern_tomato_juice"); err != nil {
			t.Fatal(err)
		}
		entry, err = f.cmbt.normal.Enroll(ctx, unpaid.PlayerID, id.New(), runhost.Admission{ActorID: unpaid.ID, Name: questName("NormalUnpaid"), StageID: adventure.StarterAdventure, Mode: adventure.CrawlModeNormal, Speed: 18})
		if err != nil {
			t.Fatal(err)
		}
		receipt, err = f.cmbt.normal.Command(ctx, runhost.Command{PlayerID: unpaid.PlayerID, ActorID: unpaid.ID, RunID: entry.Command.RunID, ID: id.New(), Version: entry.Version, Action: "exit"})
		if err != nil {
			t.Fatalf("normal unpaid exit: %v", err)
		}
		if receipt.Delivery == nil || receipt.Delivery.ItemName != "完熟トマトジュース" || receipt.Delivery.Paid {
			t.Fatalf("normal unpaid delivery=%+v", receipt.Delivery)
		}
		assertDeliveryState(t, unpaid.ID, 30, 80, 20, 1, true)

		// No order: fullness resets and delivery outcome is nil.
		noOrder := newExitChar(t, 100, 40, 100, 20, 100)
		if _, err := f.misc.tavern.OrderMeal(ctx, noOrder.ID, "tavern_water"); err != nil {
			t.Fatal(err)
		}
		entry, err = f.cmbt.normal.Enroll(ctx, noOrder.PlayerID, id.New(), runhost.Admission{ActorID: noOrder.ID, Name: questName("NormalNone"), StageID: adventure.StarterAdventure, Mode: adventure.CrawlModeNormal, Speed: 18})
		if err != nil {
			t.Fatal(err)
		}
		receipt, err = f.cmbt.normal.Command(ctx, runhost.Command{PlayerID: noOrder.PlayerID, ActorID: noOrder.ID, RunID: entry.Command.RunID, ID: id.New(), Version: entry.Version, Action: "exit"})
		if err != nil {
			t.Fatalf("normal no-order exit: %v", err)
		}
		if receipt.Delivery != nil {
			t.Fatalf("normal no-order delivery=%+v, want nil", receipt.Delivery)
		}
		assertDeliveryState(t, noOrder.ID, 80, 80, 20, 1, false)
	})

	t.Run("boss", func(t *testing.T) {
		c := newExitChar(t, 500, 500, 500, 10, 100)
		if _, err := f.misc.tavern.OrderMeal(ctx, c.ID, "tavern_water"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.misc.tavern.ReserveDelivery(ctx, c.ID, "tavern_tomato_juice"); err != nil {
			t.Fatal(err)
		}
		runID, err := f.cmbt.boss.Open(ctx, "test:"+id.New(), runhost.Admission{StageID: "king1", Name: "BossExit", Speed: 12}, func(r *boss.Run) { r.Round = 1 })
		if err != nil {
			t.Fatal(err)
		}
		joined, err := f.cmbt.boss.Join(ctx, c.PlayerID, c.ID, runID, id.New())
		if err != nil {
			t.Fatal(err)
		}
		receipt, err := f.cmbt.boss.Command(ctx, runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: id.New(), Version: joined.Version, Action: "exit"})
		if err != nil {
			t.Fatalf("boss exit: %v", err)
		}
		if receipt.Delivery == nil || receipt.Delivery.ItemName != "完熟トマトジュース" || !receipt.Delivery.Paid {
			t.Fatalf("boss delivery=%+v", receipt.Delivery)
		}
		assertDeliveryState(t, c.ID, 380, 500, 90, 2, true)
	})

	t.Run("challenge", func(t *testing.T) {
		c := newExitChar(t, 500, 20, 100, 10, 100)
		if _, err := f.misc.tavern.OrderMeal(ctx, c.ID, "tavern_water"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.misc.tavern.ReserveDelivery(ctx, c.ID, "tavern_tomato_juice"); err != nil {
			t.Fatal(err)
		}
		entry, err := f.cmbt.challenge.Enroll(ctx, c.PlayerID, id.New(), runhost.Admission{ActorID: c.ID, Name: questName("ChallengeExit"), StageID: "0", Speed: 18})
		if err != nil {
			t.Fatal(err)
		}
		receipt, err := f.cmbt.challenge.Command(ctx, runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: entry.Command.RunID, ID: id.New(), Version: entry.Version, Action: "exit"})
		if err != nil {
			t.Fatalf("challenge exit: %v", err)
		}
		if receipt.Delivery == nil || receipt.Delivery.ItemName != "完熟トマトジュース" || !receipt.Delivery.Paid {
			t.Fatalf("challenge delivery=%+v", receipt.Delivery)
		}
		assertDeliveryState(t, c.ID, 380, 70, 90, 2, true)
	})

	t.Run("dungeon", func(t *testing.T) {
		c := newExitChar(t, 500, 20, 100, 10, 100)
		if _, err := f.misc.tavern.OrderMeal(ctx, c.ID, "tavern_water"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.misc.tavern.ReserveDelivery(ctx, c.ID, "tavern_tomato_juice"); err != nil {
			t.Fatal(err)
		}
		entry, err := f.cmbt.dungeon.Enroll(ctx, c.PlayerID, id.New(), runhost.Admission{ActorID: c.ID, Name: questName("DungeonExit"), StageID: dungeon.NativeMap0ID, Speed: 18})
		if err != nil {
			t.Fatal(err)
		}
		receipt, err := f.cmbt.dungeon.Command(ctx, runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: entry.Command.RunID, ID: id.New(), Version: entry.Version, Action: "exit"})
		if err != nil {
			t.Fatalf("dungeon exit: %v", err)
		}
		if receipt.Delivery == nil || receipt.Delivery.ItemName != "完熟トマトジュース" || !receipt.Delivery.Paid {
			t.Fatalf("dungeon delivery=%+v", receipt.Delivery)
		}
		assertDeliveryState(t, c.ID, 380, 70, 90, 2, true)
	})

	t.Run("pvp_run", func(t *testing.T) {
		c1 := newExitChar(t, 500, 100, 100, 100, 100)
		c2 := newExitChar(t, 500, 20, 100, 10, 100)
		room, err := f.cmbt.pvp.CreateRoom(ctx, c1.ID, pvp.CreateRoomRequest{Name: questName("PvPRunExit"), Bet: 50, MaxMembers: 2, TargetWins: 1})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			cleanupCtx := context.Background()
			if _, err := f.db.ExecContext(cleanupCtx, "DELETE FROM pvp_character_claims WHERE room_id = ?", room.Room.ID); err != nil {
				t.Errorf("cleanup DELETE pvp_character_claims %s: %v", room.Room.ID, err)
			}
			if _, err := f.db.ExecContext(cleanupCtx, "DELETE FROM pvp_room_transitions WHERE room_id = ?", room.Room.ID); err != nil {
				t.Errorf("cleanup DELETE pvp_room_transitions %s: %v", room.Room.ID, err)
			}
		})
		if _, err := f.cmbt.pvp.JoinRoom(ctx, c2.ID, room.Room.ID, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := f.cmbt.pvp.SelectTeam(ctx, c1.ID, room.Room.ID, pvp.ColorRed); err != nil {
			t.Fatal(err)
		}
		if _, err := f.cmbt.pvp.SelectTeam(ctx, c2.ID, room.Room.ID, pvp.ColorBlue); err != nil {
			t.Fatal(err)
		}
		if _, err := f.misc.tavern.OrderMeal(ctx, c2.ID, "tavern_water"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.misc.tavern.ReserveDelivery(ctx, c2.ID, "tavern_tomato_juice"); err != nil {
			t.Fatal(err)
		}
		entry, err := f.cmbt.pvpRuns.EnterParty(ctx, c1.PlayerID, c1.ID, room.Room.ID)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			cleanupCtx := context.Background()
			for _, q := range []string{
				`DELETE FROM run_receipts WHERE run_id = ?`,
				`DELETE FROM run_enrollments WHERE run_id = ?`,
				`DELETE FROM run_recipients WHERE run_id = ?`,
				`DELETE FROM runs WHERE run_id = ?`,
			} {
				if _, err := f.db.ExecContext(cleanupCtx, q, entry.Command.RunID); err != nil {
					t.Errorf("cleanup %q %s: %v", q, entry.Command.RunID, err)
				}
			}
		})
		obs, err := f.cmbt.pvpRuns.ObserveRun(ctx, c2.PlayerID, c2.ID)
		if err != nil || obs == nil {
			t.Fatalf("ObserveRun c2: obs=%+v err=%v", obs, err)
		}
		receipt, err := f.cmbt.pvpRuns.Command(ctx, runhost.Command{PlayerID: c2.PlayerID, ActorID: c2.ID, RunID: obs.RunID, ID: id.New(), Version: obs.Version, Action: "exit"})
		if err != nil {
			t.Fatalf("pvp run exit: %v", err)
		}
		if receipt.Delivery == nil || receipt.Delivery.ItemName != "完熟トマトジュース" || !receipt.Delivery.Paid {
			t.Fatalf("pvp run delivery=%+v", receipt.Delivery)
		}
		// 500 - 50 (bet) - 20 (order) - 100 (delivery) = 330G; the round start at かいし restores HP to 100, delivery heals MP 10 + 80 = 90.
		assertDeliveryState(t, c2.ID, 330, 100, 90, 2, true)
	})
}
