package depot

import (
	"context"
	"errors"
	"reflect"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
)

type recordedNotice struct {
	characterID, noticeType, message string
	flag                             bool
}

type recordingNotifier struct {
	notices []recordedNotice
	err     error
}

func (n *recordingNotifier) AddDeliveryNotice(_ context.Context, characterID, noticeType, message string) error {
	n.notices = append(n.notices, recordedNotice{characterID, noticeType, message, false})
	return n.err
}

func (n *recordingNotifier) AddDeliveryFlag(_ context.Context, characterID, noticeType, message string) error {
	n.notices = append(n.notices, recordedNotice{characterID, noticeType, message, true})
	return n.err
}

// send_item names the sender and item; send_money only raises a flag (system.cgi:818–855).
func TestSendNotifiesOnlyTheRecipient(t *testing.T) {
	ctx := context.Background()
	depots, chars, invs := newMemoryDepotRepo(), newMemoryCharRepo(), newMemoryInvRepo()
	sender, _ := corecharacter.NewWithOptions("Sender", "job-01", "m", nil)
	sender.Money = 1000
	recipient, _ := corecharacter.NewWithOptions("Recip", "job-01", "m", nil)
	chars.characters[sender.ID], chars.characters[recipient.ID] = sender, recipient
	inv, _ := coreinventory.New(sender.ID)
	sword := item.Instance{ID: "sword", DefinitionID: "wea-01", Quantity: 1}
	_ = inv.Add(sword)
	invs.inventories[sender.ID] = inv
	notifier := &recordingNotifier{}
	svc, _ := NewService(depots, chars, invs, WithTransactionProvider(&memoryTxProvider{}),
		WithRemittanceRepository(depots), WithItemDefinitionProvider(newMemoryItemCatalog()))
	svc.SetDeliveryNotifier(notifier)

	if _, err := svc.SendMoney(ctx, sender.ID, recipient.ID, 300); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SendItem(ctx, sender.ID, recipient.ID, sword.ID); err != nil {
		t.Fatal(err)
	}
	want := []recordedNotice{
		{recipient.ID, NoticeMoneyTransfer, "預かり所で送金分を受け取れます。", true},
		{recipient.ID, NoticeItemTransfer, "Senderからの品物「Iron Sword」を預かり所で受け取れます。", false},
	}
	if !reflect.DeepEqual(notifier.notices, want) {
		t.Fatalf("notices = %+v", notifier.notices)
	}

	// Rejected sends notify nobody.
	notifier.notices = nil
	if _, err := svc.SendMoney(ctx, sender.ID, recipient.ID, 5000); !errors.Is(err, ErrInsufficientFunds) {
		t.Fatalf("overdraft: %v", err)
	}
	if _, err := svc.SendItem(ctx, sender.ID, recipient.ID, sword.ID); !errors.Is(err, ErrItemNotFound) {
		t.Fatalf("missing item: %v", err)
	}
	if len(notifier.notices) != 0 {
		t.Fatalf("rejected sends notified: %+v", notifier.notices)
	}

	// A notice failure fails the send so its transaction rolls back.
	notifier.err = errTestBoom
	if _, err := svc.SendMoney(ctx, sender.ID, recipient.ID, 1); !errors.Is(err, errTestBoom) {
		t.Fatalf("notice failure: %v", err)
	}
}

func TestDeliverItemsSavesBothSidesBeforeNotices(t *testing.T) {
	repo := newMemoryDepotRepo()
	fail := errors.New("notice failed")
	err := DeliverItems(context.Background(), repo, func() error {
		for _, id := range []string{"buyer", "seller"} {
			if len(repo.depots[id].Items) != 1 {
				t.Fatalf("missing delivery for %s before notice", id)
			}
		}
		return fail
	}, ItemDelivery{Depot{CharacterID: "buyer"}, item.Instance{ID: "a", DefinitionID: "one", Quantity: 1}},
		ItemDelivery{Depot{CharacterID: "seller"}, item.Instance{ID: "b", DefinitionID: "two", Quantity: 1}})
	if !errors.Is(err, fail) {
		t.Fatalf("notice error = %v", err)
	}
}

func TestDeliveryRejectsMissingDependenciesBeforeSave(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryDepotRepo()
	repo.depots["recipient"] = Depot{CharacterID: "recipient"}
	items, err := item.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	notifier := &recordingNotifier{}
	for name, d := range map[string]Delivery{
		"depots":   {Items: items, Notifier: notifier},
		"items":    {Depots: repo, Notifier: notifier},
		"notifier": {Depots: repo, Items: items},
	} {
		t.Run(name, func(t *testing.T) {
			if err := d.DeliverReferral(ctx, "recipient", corecharacter.Character{}); err == nil {
				t.Fatal("accepted incomplete referral dependencies")
			}
		})
	}
	delivery := ItemDelivery{Recipient: repo.depots["recipient"], Item: item.Instance{DefinitionID: "item-023", Quantity: 1}}
	if err := DeliverItems(ctx, nil, func() error { t.Fatal("unexpected notice"); return nil }, delivery); err == nil {
		t.Fatal("accepted nil repository")
	}
	if err := DeliverItems(ctx, repo, nil, delivery); err == nil {
		t.Fatal("accepted nil notice callback")
	}
	if len(repo.depots["recipient"].Items) != 0 || len(notifier.notices) != 0 {
		t.Fatal("incomplete delivery wrote items or notices")
	}
}

func TestDeliverContestMedalsRejectsMissingDependenciesBeforeSave(t *testing.T) {
	ctx := context.Background()
	items, err := item.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	recipient := corecharacter.Character{ID: "recipient"}

	for name, tc := range map[string]struct {
		items    ItemDefinitionProvider
		notifier DeliveryNotifier
	}{
		"nil_items":    {items: nil, notifier: &recordingNotifier{}},
		"nil_notifier": {items: items, notifier: nil},
	} {
		t.Run(name, func(t *testing.T) {
			repo := newMemoryDepotRepo()
			d := Delivery{Depots: repo, Items: tc.items, Notifier: tc.notifier}
			if err := d.DeliverContestMedals(ctx, recipient, "item-023", 1, 1); err == nil {
				t.Fatal("expected error for missing notification dependency")
			}
			if _, saved := repo.depots[recipient.ID]; saved {
				t.Fatal("expected Depots.Save not to be called")
			}
		})
	}

	for name, notified := range map[string]int{
		"zero_notified":     0,
		"negative_notified": -1,
	} {
		t.Run(name+"_allows_nil_notice_deps", func(t *testing.T) {
			repo := newMemoryDepotRepo()
			d := Delivery{Depots: repo}
			if err := d.DeliverContestMedals(ctx, recipient, "item-023", 2, notified); err != nil {
				t.Fatalf("unexpected error when notified == %d: %v", notified, err)
			}
			dep, saved := repo.depots[recipient.ID]
			if !saved || dep.Quantity("item-023") != 2 {
				t.Fatalf("expected 2 medals saved to depot, got saved=%v items=%+v", saved, dep.Items)
			}
		})
	}
}
