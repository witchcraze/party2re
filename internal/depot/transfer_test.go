package depot

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
)

type lockRecordingDepotRepo struct {
	*memoryDepotRepo
	readIDs      []string
	forUpdateIDs []string
}

func (r *lockRecordingDepotRepo) FindByCharacterID(ctx context.Context, characterID string) (Depot, error) {
	r.readIDs = append(r.readIDs, characterID)
	return r.memoryDepotRepo.FindByCharacterID(ctx, characterID)
}

func (r *lockRecordingDepotRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (Depot, error) {
	r.forUpdateIDs = append(r.forUpdateIDs, characterID)
	return r.memoryDepotRepo.FindByCharacterID(ctx, characterID)
}

func TestSendMoneyAndItemToSelf(t *testing.T) {
	ctx := context.Background()
	depots, chars, invs := newMemoryDepotRepo(), newMemoryCharRepo(), newMemoryInvRepo()
	actor, _ := corecharacter.NewWithOptions("Hero", "job-01", "m", nil)
	actor.Money = 1000
	actor.WeaponCustomName = "Excalibur"
	actor.WeaponSeal = 2
	chars.characters[actor.ID] = actor

	inv, _ := coreinventory.New(actor.ID)
	sword := item.Instance{ID: "sword-1", DefinitionID: "wea-01", Quantity: 1}
	_ = inv.Add(sword)
	invs.inventories[actor.ID] = inv

	eq, _ := coreequipment.New(actor.ID)
	eq.Slots[item.SlotMainHand] = sword.ID
	equipRepo := &memoryEquipRepo{value: eq}
	notifier := &recordingNotifier{}

	svc, err := newDepotTestService(
		depots, chars, invs, &memoryTxProvider{},
		WithRemittanceRepository(depots),
		WithItemDefinitionProvider(newMemoryItemCatalog()),
		WithEquipmentRepository(equipRepo),
	)
	if err != nil {
		t.Fatal(err)
	}
	svc.SetDeliveryNotifier(notifier)

	// Send gold to self.
	moneyReceipt, err := svc.SendMoney(ctx, actor.ID, actor.Name, 300)
	if err != nil {
		t.Fatalf("SendMoney to self error: %v", err)
	}
	if moneyReceipt.RecipientName != "Hero" || moneyReceipt.Depot.CharacterID != actor.ID {
		t.Fatalf("unexpected money receipt: %+v", moneyReceipt)
	}
	afterMoney, _ := chars.FindByID(ctx, actor.ID)
	held, _ := svc.PendingRemittances(ctx, actor.ID)
	if afterMoney.Money != 700 || len(held) != 1 || held[0].Amount != 300 || held[0].SenderName != "Hero" {
		t.Fatalf("wallet=%d held=%+v", afterMoney.Money, held)
	}

	// Send equipped customized weapon to self.
	itemReceipt, err := svc.SendItem(ctx, actor.ID, actor.Name, sword.ID)
	if err != nil {
		t.Fatalf("SendItem to self error: %v", err)
	}
	if itemReceipt.RecipientName != "Hero" || itemReceipt.ItemName != "Iron Sword" {
		t.Fatalf("unexpected item receipt: %+v", itemReceipt)
	}
	if len(itemReceipt.Depot.Items) != 1 || itemReceipt.Depot.Items[0].ID != sword.ID {
		t.Fatalf("receipt depot items = %+v, want sword", itemReceipt.Depot.Items)
	}
	afterItem, _ := chars.FindByID(ctx, actor.ID)
	if afterItem.WeaponCustomName != "" || afterItem.WeaponSeal != 0 {
		t.Fatalf("weapon customization not cleared: name=%q seal=%d", afterItem.WeaponCustomName, afterItem.WeaponSeal)
	}
	if equipRepo.value.Slots[item.SlotMainHand] != "" {
		t.Fatalf("weapon still equipped: %q", equipRepo.value.Slots[item.SlotMainHand])
	}
	upInv, _ := invs.FindByCharacterID(ctx, actor.ID)
	if len(upInv.Items) != 0 {
		t.Fatalf("inventory not empty: %+v", upInv.Items)
	}
	upDep, _ := depots.FindByCharacterID(ctx, actor.ID)
	if len(upDep.Items) != 1 || upDep.Items[0].ID != sword.ID {
		t.Fatalf("depot items = %+v, want sword", upDep.Items)
	}

	wantNotices := []recordedNotice{
		{actor.ID, NoticeMoneyTransfer, "預かり所で送金分を受け取れます。", true},
		{actor.ID, NoticeItemTransfer, "Heroからの品物「Iron Sword」を預かり所で受け取れます。", false},
	}
	if !reflect.DeepEqual(notifier.notices, wantNotices) {
		t.Fatalf("notices = %+v, want %+v", notifier.notices, wantNotices)
	}
}

func TestSendToOwnFullDepotIsRejected(t *testing.T) {
	ctx := context.Background()
	depots, chars, invs := newMemoryDepotRepo(), newMemoryCharRepo(), newMemoryInvRepo()
	actor, _ := corecharacter.NewWithOptions("Hero", "job-01", "m", nil)
	actor.Money = 1000
	chars.characters[actor.ID] = actor

	inv, _ := coreinventory.New(actor.ID)
	herb := item.Instance{ID: "herb", DefinitionID: "item-001", Quantity: 1}
	_ = inv.Add(herb)
	invs.inventories[actor.ID] = inv

	full, _ := NewDepotWithCapacity(actor.ID, 0, 0, 0)
	for i := 0; i < full.Capacity; i++ {
		full.Items = append(full.Items, item.Instance{ID: "row-" + strconv.Itoa(i), DefinitionID: "item-00" + strconv.Itoa(i+1), Quantity: 1})
	}
	_ = depots.Save(ctx, full)

	notifier := &recordingNotifier{}
	svc, _ := newDepotTestService(depots, chars, invs, &memoryTxProvider{}, WithRemittanceRepository(depots))
	svc.SetDeliveryNotifier(notifier)

	if _, err := svc.SendMoney(ctx, actor.ID, actor.Name, 100); !errors.Is(err, ErrRecipientDepotFull) {
		t.Fatalf("gold to own full depot: %v", err)
	}
	if _, err := svc.SendItem(ctx, actor.ID, actor.Name, herb.ID); !errors.Is(err, ErrRecipientDepotFull) {
		t.Fatalf("item to own full depot: %v", err)
	}
	upActor, _ := chars.FindByID(ctx, actor.ID)
	upDep, _ := depots.FindByCharacterID(ctx, actor.ID)
	upInv, _ := invs.FindByCharacterID(ctx, actor.ID)
	held, _ := svc.PendingRemittances(ctx, actor.ID)
	if upActor.Money != 1000 || upDep.Quantity("item-001") != 1 || len(upInv.Items) != 1 || len(held) != 0 || len(notifier.notices) != 0 {
		t.Fatal("rejected self-sends must not move assets or emit notices")
	}
}

func TestSendTransfer_SenderDepotReadOnlyWithoutForUpdate(t *testing.T) {
	ctx := context.Background()
	baseDepots := newMemoryDepotRepo()
	depots := &lockRecordingDepotRepo{memoryDepotRepo: baseDepots}
	chars, invs := newMemoryCharRepo(), newMemoryInvRepo()

	sender, _ := corecharacter.NewWithOptions("Sender", "job-01", "m", nil)
	sender.Money = 1000
	sender.JobLevel = 4
	sender.OverDepot = 1
	recipient, _ := corecharacter.NewWithOptions("Recip", "job-01", "m", nil)
	chars.characters[sender.ID], chars.characters[recipient.ID] = sender, recipient

	inv, _ := coreinventory.New(sender.ID)
	sword := item.Instance{ID: "sword-1", DefinitionID: "wea-01", Quantity: 1}
	_ = inv.Add(sword)
	invs.inventories[sender.ID] = inv

	svc, err := newDepotTestService(depots, chars, invs, &memoryTxProvider{}, WithRemittanceRepository(baseDepots), WithItemDefinitionProvider(newMemoryItemCatalog()))
	if err != nil {
		t.Fatal(err)
	}

	wantCap := CalculateCapacity(sender.JobLevel, 0, sender.OverDepot)
	receipt, err := svc.SendMoney(ctx, sender.ID, recipient.Name, 100)
	if err != nil {
		t.Fatalf("SendMoney error: %v", err)
	}
	if receipt.Depot.CharacterID != sender.ID || receipt.Depot.Capacity != wantCap || len(receipt.Depot.Items) != 0 {
		t.Fatalf("unexpected sender depot snapshot on SendMoney: %+v (want cap %d)", receipt.Depot, wantCap)
	}
	if !reflect.DeepEqual(depots.forUpdateIDs, []string{recipient.ID}) {
		t.Fatalf("SendMoney FOR UPDATE depot IDs = %v, want [%s]", depots.forUpdateIDs, recipient.ID)
	}
	if !reflect.DeepEqual(depots.readIDs, []string{sender.ID}) {
		t.Fatalf("SendMoney read-only depot IDs = %v, want [%s]", depots.readIDs, sender.ID)
	}

	depots.readIDs, depots.forUpdateIDs = nil, nil
	receipt, err = svc.SendItem(ctx, sender.ID, recipient.Name, sword.ID)
	if err != nil {
		t.Fatalf("SendItem error: %v", err)
	}
	if receipt.Depot.CharacterID != sender.ID || receipt.Depot.Capacity != wantCap {
		t.Fatalf("unexpected sender depot snapshot on SendItem: %+v (want cap %d)", receipt.Depot, wantCap)
	}
	if !reflect.DeepEqual(depots.forUpdateIDs, []string{recipient.ID}) {
		t.Fatalf("SendItem FOR UPDATE depot IDs = %v, want [%s]", depots.forUpdateIDs, recipient.ID)
	}
	if !reflect.DeepEqual(depots.readIDs, []string{sender.ID}) {
		t.Fatalf("SendItem read-only depot IDs = %v, want [%s]", depots.readIDs, sender.ID)
	}
}
