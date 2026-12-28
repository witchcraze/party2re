package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/shop"
	"github.com/witchcraze/party2re/internal/store"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/wishingwell"
)

func TestNormalRunAssetMutationProduction(t *testing.T) {
	if os.Getenv("PARTY2_DB_DSN") == "" || os.Getenv("PARTY2_VALKEY_ADDR") == "" {
		t.Skip("requires MariaDB and Valkey")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := database.OpenTestDB(t)
	client := testutil.OpenValkey(t)
	core, err := newCoreServices(db, client)
	if err != nil {
		t.Fatal(err)
	}
	econ, err := newEconServices(db, core)
	if err != nil {
		t.Fatal(err)
	}
	soc, err := newSocServices(db, core, econ, client, logging.Nop())
	if err != nil {
		t.Fatal(err)
	}
	misc, err := newTestMiscServices(db, core, soc, econ, client)
	if err != nil {
		t.Fatal(err)
	}
	combat, err := newCmbtServices(db, core, soc, econ, misc, client)
	if err != nil {
		t.Fatal(err)
	}
	// Exercise the later production Store reconfiguration too.
	if err := econ.initStore(core, soc.guild, client, storeDelivery{soc.delivery}); err != nil {
		t.Fatal(err)
	}
	wireTradeHooks(econ, misc)
	chars := make([]corecharacter.Character, 2)
	for i := range chars {
		c, err := database.CreateTestCharacterWithFunds(ctx, db, "Assets_"+id.New()[:8], 10000)
		if err != nil {
			t.Fatal(err)
		}
		database.RegisterCharacterCleanup(t, db, c)
		c.Level, c.JobLevel, c.SP = 15, 7, 10
		c.Stats.HP, c.Stats.MaxHP = 200, 200
		if err := core.charRepo.Update(ctx, c); err != nil {
			t.Fatal(err)
		}
		if _, err := database.CreateTestInventoryWithItems(ctx, db, c.ID, []coreitem.Instance{{ID: id.New(), DefinitionID: "item-001", Quantity: 1}}); err != nil {
			t.Fatal(err)
		}
		if _, err := database.CreateTestDepot(ctx, db, c.ID, 0, []coreitem.Instance{{ID: id.New(), DefinitionID: "item-002", Quantity: 1}}); err != nil {
			t.Fatal(err)
		}
		chars[i] = c
	}
	defer func() {
		for _, c := range chars {
			if err := core.charRepo.Delete(ctx, c.ID); err != nil {
				t.Error(err)
			}
			if err := core.playerRepo.Delete(ctx, c.PlayerID); err != nil {
				t.Error(err)
			}
		}
	}()
	sort.Slice(chars, func(i, j int) bool { return chars[i].ID < chars[j].ID })
	for i := range chars {
		t.Run(fmt.Sprintf("actor-lock-position-%d", i), func(t *testing.T) {
			actor, peer := chars[i], chars[1-i]
			held, err := core.invRepo.FindByCharacterID(ctx, actor.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(held.Items) == 0 {
				if _, err := database.CreateTestInventoryWithItems(ctx, db, actor.ID, []coreitem.Instance{{ID: id.New(), DefinitionID: "item-001", Quantity: 1}}); err != nil {
					t.Fatal(err)
				}
			}
			dep, err := econ.depotRepo.FindByCharacterID(ctx, peer.ID)
			if err != nil || len(dep.Items) == 0 {
				t.Fatal(dep, err)
			}
			listing, err := econ.fleamarket.CreateListing(ctx, peer.ID, dep.Items[0].ID, 10, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			// Persist a pre-existing offer without depending on unrelated town admission.
			st := store.Store{ID: id.New(), CharacterID: peer.ID, TownID: "town-01", StoreName: "Store_" + id.New()[:8], HouseStyle: "wood", ExpiresAt: time.Now().Add(time.Hour), CreatedAt: time.Now(), UpdatedAt: time.Now()}
			if err := econ.storeRepo.SaveStore(ctx, st); err != nil {
				t.Fatal(err)
			}
			sale := store.Sale{ID: id.New(), StoreID: st.ID, CharacterID: peer.ID, SlotNumber: 1, ItemDefinitionID: "item-001", ItemName: "薬草", Quantity: 1, SaleType: store.SaleTypeGold, Price: 10, CreatedAt: time.Now()}
			if err := econ.storeRepo.SaveSale(ctx, sale); err != nil {
				t.Fatal(err)
			}
			barter := sale
			barter.ID, barter.SlotNumber, barter.SaleType = id.New(), 2, store.SaleTypeBarter
			if err := econ.storeRepo.SaveSale(ctx, barter); err != nil {
				t.Fatal(err)
			}
			actorDepot, err := econ.depotRepo.FindByCharacterID(ctx, actor.ID)
			if err != nil || len(actorDepot.Items) == 0 {
				t.Fatal(actorDepot, err)
			}
			ownListing, err := econ.fleamarket.CreateListing(ctx, actor.ID, actorDepot.Items[0].ID, 10, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			entry, err := combat.normal.Enroll(ctx, actor.PlayerID, id.New(), runhost.Admission{ActorID: actor.ID, Name: questName("solo-asset-run"), StageID: adventure.StarterAdventure, Mode: "normal", Speed: 3})
			if err != nil {
				t.Fatal(err)
			}
			inv, err := core.invRepo.FindByCharacterID(ctx, actor.ID)
			if err != nil {
				t.Fatal(err)
			}
			before, err := core.charRepo.FindByID(ctx, actor.ID)
			if err != nil {
				t.Fatal(err)
			}
			checks := []struct {
				name string
				run  func() error
			}{
				{"execute-transaction", func() error {
					_, err := core.economy.ExecuteTransaction(ctx, economy.TransactionRequest{
						CharacterID: actor.ID,
						Cost:        economy.ResourceCost{Gold: 1},
						Grant:       economy.ResourceGrant{ItemDefinitionID: "item-001", ItemQuantity: 1},
					}, nil)
					return err
				}},
				{"shop", func() error {
					_, err := econ.shop.PurchaseInShop(ctx, actor.ID, shop.ShopTypeItem, "item-001")
					return err
				}},
				{"secretshop", func() error {
					_, err := misc.secretshop.PurchaseItem(ctx, actor.ID, "secret_item_herbal_root")
					return err
				}},
				{"blackmarket-offer", func() error { _, err := misc.blackmarket.SacrificeItem(ctx, actor.ID, inv.Items[0].ID); return err }},
				{"blackmarket-prize", func() error { _, err := misc.blackmarket.TradePrize(ctx, actor.ID, "bm_prize_087"); return err }},
				{"bank-deposit", func() error { _, err := econ.bank.Deposit(ctx, actor.ID, 1); return err }},
				{"bank-withdraw", func() error { _, err := econ.bank.Withdraw(ctx, actor.ID, 1); return err }},
				{"depot", func() error { _, err := econ.depot.DepositItem(ctx, actor.ID, inv.Items[0].ID); return err }},
				{"depot-send", func() error { _, err := econ.depot.SendMoney(ctx, actor.ID, peer.Name, 1); return err }},
				{"fleamarket-buy", func() error {
					_, err := econ.fleamarket.PurchaseListing(ctx, actor.ID, listing.ID)
					return err
				}},
				{"fleamarket-list", func() error {
					_, err := econ.fleamarket.CreateListing(ctx, actor.ID, "missing", 10, time.Now())
					return err
				}},
				{"store-buy", func() error { return errOnly(econ.store.BuyItem(ctx, actor.ID, sale.StoreID, sale.ID)) }},
				{"store-trade", func() error {
					return errOnly(econ.store.TradeItem(ctx, actor.ID, barter.StoreID, barter.ID))
				}},
				{"store-list", func() error { _, err := econ.store.ListGoldItem(ctx, actor.ID, "missing", 10); return err }},
				{"store-buy-costume", func() error { _, err := econ.store.BuyCostumeItem(ctx, actor.ID, 44); return err }},
				{"store-buy-home-wallpaper", func() error { _, err := econ.store.BuyHomeWallpaper(ctx, actor.ID, "goods"); return err }},
				{"store-change-wallpaper", func() error { return econ.store.ChangeWallpaper(ctx, actor.ID, "goods") }},
				{"tavern-order", func() error { _, err := misc.tavern.OrderMeal(ctx, actor.ID, "tavern_water"); return err }},
				{"tavern-reserve-delivery", func() error { _, err := misc.tavern.ReserveDelivery(ctx, actor.ID, "tavern_water"); return err }},
				{"tavern-cancel-delivery", func() error { return misc.tavern.CancelDelivery(ctx, actor.ID) }},
				{"tavern-claim-delivery", func() error { _, err := misc.tavern.ClaimDelivery(ctx, actor.ID); return err }},
				{"gem-buy", func() error { _, err := econ.gemStore.BuyGem(ctx, actor.ID, "gem_atk_1"); return err }},
				{"gem-send", func() error { _, err := econ.gemStore.SendGem(ctx, actor.ID, peer.Name, "gem_atk_1"); return err }},
				{"monster-release", func() error { _, err := misc.monster.ReleaseMonster(ctx, actor.ID, "missing"); return err }},
				{"monster-rename", func() error { _, _, err := misc.monster.Rename(ctx, actor.ID, "missing", "Pet"); return err }},
				{"monster-send", func() error { _, _, err := misc.monster.SendMonster(ctx, actor.ID, peer.Name, "missing"); return err }},
				{"blacksmith", func() error { _, err := econ.blacksmith.ApplySeal(ctx, actor.ID, 1); return err }},
				{"alchemy", func() error { _, err := econ.alchemy.Synthesize(ctx, actor.ID, "recipe-001"); return err }},
				{"lottery", func() error { _, _, _, err := misc.lottery.PlayRaffle(ctx, actor.ID); return err }},
				{"casino-slot", func() error { _, _, err := misc.casino.SpinSlot(ctx, actor.ID, 1); return err }},
				{"casino-prize", func() error { _, err := misc.casino.ExchangePrize(ctx, actor.ID, 100, 1); return err }},
				{"takarakuji", func() error {
					// Even round creation must roll back when buyer admission fails.
					return core.txProvider.RunInTx(ctx, func(ctx context.Context) error {
						_, err := misc.lottery.BuyTakarakujiTicket(ctx, actor.ID)
						return err
					})
				}},
				{"guild-create", func() error { _, _, _, err := soc.guild.Create(ctx, actor.ID, "Guild_"+id.New()[:8]); return err }},
				{"guild-mark", func() error { _, err := soc.guild.ChangeMark(ctx, "missing", actor.ID, "1"); return err }},
				{"guild-wallpaper", func() error { _, err := soc.guild.ChangeWallpaper(ctx, "missing", actor.ID, "farm"); return err }},
				{"customskill", func() error {
					_, err := combat.customSkill.SetCustomSkill(ctx, actor.ID, "Test", "", [3]string{"gem_atk_1"})
					return err
				}},
				{"medal-exchange", func() error { _, err := misc.medal.Claim(ctx, actor.ID, "armor-32"); return err }},
				{"plantation", func() error { _, err := econ.plantation.Sow(ctx, actor.ID, "red"); return err }},
				{"depot-send-item", func() error { _, err := econ.depot.SendItem(ctx, actor.ID, peer.Name, inv.Items[0].ID); return err }},
				{"wishingwell", func() error {
					_, err := misc.wishingwell.Exchange(ctx, wishingwell.ExchangeRequest{CharacterID: actor.ID, Stat: corecharacter.SPExchangeMaxHP, SP: 1})
					return err
				}},
			}
			for _, check := range checks {
				t.Run(check.name, func(t *testing.T) {
					if err := check.run(); !errors.Is(err, runhost.ErrBusy) {
						t.Fatalf("expected ownership rejection, got %v", err)
					}
				})
			}
			after, err := core.charRepo.FindByID(ctx, actor.ID)
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatal("rejected operations changed character", after, err)
			}
			afterInv, err := core.invRepo.FindByCharacterID(ctx, actor.ID)
			if err != nil || !reflect.DeepEqual(inv, afterInv) {
				t.Fatal("rejected operations changed inventory", afterInv, err)
			}
			// Public reward delivery and incoming transfers retain ordinary repositories.
			if err := core.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
				c, err := core.charRepo.FindByIDForUpdate(txCtx, actor.ID)
				if err != nil {
					return err
				}
				if err := c.AddMoney(3); err != nil {
					return err
				}
				return core.charRepo.Update(txCtx, c)
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := econ.depot.SendMoney(ctx, peer.ID, actor.Name, 5); err != nil {
				t.Fatal(err)
			}
			if _, err := econ.fleamarket.PurchaseListing(ctx, peer.ID, ownListing.ID); err != nil {
				t.Fatal("passive seller proceeds rejected", err)
			}
			peerInv, err := core.invRepo.FindByCharacterID(ctx, peer.ID)
			if err != nil || len(peerInv.Items) != 1 {
				t.Fatal(peerInv, err)
			}
			incoming := peerInv.Items[0]
			if _, err := econ.depot.SendItem(ctx, peer.ID, actor.Name, incoming.ID); err != nil {
				t.Fatal("incoming item rejected", err)
			}
			if err := (monsterTamerAdapter{svc: misc.monster}).TameMonster(ctx, actor.ID, "monster-001", "Gift"); err != nil {
				t.Fatal("passive capture reward rejected", err)
			}
			// Native exit still works through the same guarded Economy port.
			if _, err := combat.normal.Command(ctx, runhost.Command{PlayerID: actor.PlayerID, ActorID: actor.ID, RunID: entry.Command.RunID, ID: "exit", Version: 1, Action: "exit"}); err != nil {
				t.Fatal(err)
			}
			after, err = core.charRepo.FindByID(ctx, actor.ID)
			// Depot sends and Flea Market sales are held for collection rather than credited to wallet.
			if err != nil || after.Money != before.Money+3 || heldGold(t, econ.depot, actor.ID) != 15 {
				t.Fatal("exit lost incoming credits", after, err)
			}
			creditedDepot, err := econ.depotRepo.FindByCharacterID(ctx, actor.ID)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, item := range creditedDepot.Items {
				if item.ID == incoming.ID && item.Quantity == incoming.Quantity {
					found = true
				}
			}
			if !found {
				t.Fatal("exit lost incoming item", creditedDepot)
			}
			captures, err := misc.monsterRepo.ListByCharacterID(ctx, actor.ID)
			if err != nil || len(captures) != 1 || captures[0].CustomName != "Gift" {
				t.Fatal("exit lost passive capture reward", captures, err)
			}
			if _, err := econ.bank.Deposit(ctx, actor.ID, 1); err != nil {
				t.Fatal("ownership was not released", err)
			}
			if _, err := misc.secretshop.PurchaseItem(ctx, actor.ID, "secret_item_herbal_root"); err != nil {
				t.Fatal("purchase remained blocked after exit", err)
			}
			// Restore the peer's listed item for the next lock-order case.
			if _, err := econ.fleamarket.CancelListing(ctx, peer.ID, listing.ID); err != nil {
				t.Fatal(err)
			}
		})
	}
	// A live recipient can receive concurrent credits but cannot send assets.
	actor, peer := chars[0], chars[1]
	inv, err := core.invRepo.FindByCharacterID(ctx, actor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Items) > 0 {
		if _, err := econ.depot.DepositItem(ctx, actor.ID, inv.Items[0].ID); err != nil {
			t.Fatal(err)
		}
	}
	entry, err := combat.normal.Enroll(ctx, actor.PlayerID, id.New(), runhost.Admission{ActorID: actor.ID, Name: questName("solo-asset-run"), StageID: adventure.StarterAdventure, Mode: "normal", Speed: 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := misc.secretshop.PurchaseItem(ctx, actor.ID, "secret_item_herbal_root"); !errors.Is(err, runhost.ErrBusy) {
		t.Fatal("empty hand purchase bypassed enrollment", err)
	}
	var granted depot.DeliveryResult
	if err := database.RunInTx(ctx, db, func(txCtx context.Context) error {
		locked, err := core.charRepo.FindByIDForUpdate(txCtx, actor.ID)
		if err != nil {
			return err
		}
		inst, instErr := coreitem.NewInstance("item-002", 1)
		if instErr != nil {
			return instErr
		}
		results, err := depot.DeliverRewardItems(txCtx, core.invRepo, econ.depotRepo, locked, []coreitem.Instance{inst}, depot.PolicyTreatOverflowAsLost)
		if err != nil {
			return err
		}
		granted = results[0]
		return nil
	}); err != nil || granted.DeliveredTo != depot.DeliveredToInventory {
		t.Fatal("passive item reward did not reach the hand", granted, err)
	}
	beforeActor, err := core.charRepo.FindByID(ctx, actor.ID)
	if err != nil {
		t.Fatal(err)
	}
	beforePeer, err := core.charRepo.FindByID(ctx, peer.ID)
	if err != nil {
		t.Fatal(err)
	}
	heldBefore := heldGold(t, econ.depot, actor.ID)
	result := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(worker, op int) error {
		if (worker+op)%2 == 0 {
			_, err := econ.depot.SendMoney(ctx, actor.ID, peer.Name, 1)
			if !errors.Is(err, runhost.ErrBusy) {
				return fmt.Errorf("outgoing transfer: %v", err)
			}
			return nil
		}
		_, err := econ.depot.SendMoney(ctx, peer.ID, actor.Name, 1)
		return err
	})
	if result.Failures != 0 {
		t.Fatal(result)
	}
	afterActor, err := core.charRepo.FindByID(ctx, actor.ID)
	if err != nil {
		t.Fatal(err)
	}
	afterPeer, err := core.charRepo.FindByID(ctx, peer.ID)
	if err != nil {
		t.Fatal(err)
	}
	held := heldGold(t, econ.depot, actor.ID) - heldBefore
	if afterActor.Money != beforeActor.Money || afterPeer.Money+held != beforePeer.Money || held != int(result.TotalOps/2) {
		t.Fatal("credits/debits not conserved", beforeActor.Money, beforePeer.Money, afterActor.Money, afterPeer.Money)
	}
	if _, err := combat.normal.Command(ctx, runhost.Command{PlayerID: actor.PlayerID, ActorID: actor.ID, RunID: entry.Command.RunID, ID: "exit", Version: 1, Action: "exit"}); err != nil {
		t.Fatal(err)
	}
	finalInv, err := core.invRepo.FindByCharacterID(ctx, actor.ID)
	if err != nil || len(finalInv.Items) != 1 || finalInv.Items[0].ID != granted.Item.ID {
		t.Fatal("exit lost passive item reward", finalInv, err)
	}

}
