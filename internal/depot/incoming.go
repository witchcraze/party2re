package depot

import (
	"context"
	"errors"
	"fmt"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/id"
)

// Delivery runs under the caller's transaction and recipient character lock.
type Delivery struct {
	Depots      DepotDeliveryRepository
	Remittances RemittanceRepository
	Notifier    DeliveryNotifier
	Items       ItemDefinitionProvider
}

func (d Delivery) HoldGold(ctx context.Context, recipient, sender string, amount int, source RemittanceSource) error {
	if d.Remittances == nil || d.Notifier == nil {
		return errors.New("depot delivery requires remittances and a notifier")
	}
	if err := d.Remittances.AddRemittance(ctx, Remittance{ID: id.New(), CharacterID: recipient, SenderName: sender, Amount: amount, Source: source}); err != nil {
		return err
	}
	return notifyMoneySent(ctx, d.Notifier, recipient)
}

func (d Delivery) HoldContestGold(ctx context.Context, recipient string, amount, round, rank int) error {
	return d.HoldGold(ctx, recipient, fmt.Sprintf("フォトコン（第%d回・%d位）", round, rank), amount, RemittanceContestPrize)
}

type ItemDelivery struct {
	Recipient Depot
	Item      item.Instance
}

// DeliverItems saves all already-locked recipients before any Home notice.
func DeliverItems(ctx context.Context, repo DepotDeliveryRepository, notify func() error, deliveries ...ItemDelivery) error {
	if repo == nil || notify == nil {
		return errors.New("item delivery requires a depot repository and a notice callback")
	}
	for _, delivery := range deliveries {
		delivery.Recipient.Deliver(delivery.Item)
		if err := repo.Save(ctx, delivery.Recipient); err != nil {
			return err
		}
	}
	return notify()
}

func (d Delivery) DeliverContestMedals(ctx context.Context, recipient corecharacter.Character, itemID string, quantity, notified int) error {
	if notified > 0 && (d.Items == nil || d.Notifier == nil) {
		return errors.New("depot item notices require item definitions and a notifier")
	}
	inst, err := item.NewInstance(itemID, quantity)
	if err != nil {
		return err
	}
	dep, err := FindOrCreate(ctx, d.Depots, recipient)
	if err != nil {
		return err
	}
	return DeliverItems(ctx, d.Depots, func() error {
		return d.notifyItems(ctx, recipient.ID, "フォトコンテスト", itemID, notified)
	}, ItemDelivery{dep, inst})
}

const referralRewardItemID = "item-023"

func (d Delivery) DeliverReferral(ctx context.Context, referrerID string, joining corecharacter.Character) error {
	if d.Depots == nil || d.Items == nil || d.Notifier == nil {
		return errors.New("referral delivery requires a depot repository, item definitions and a notifier")
	}
	dep, err := d.Depots.FindByCharacterIDForUpdate(ctx, referrerID)
	if errors.Is(err, ErrNotFound) {
		return nil // Registration requires an existing depot.
	}
	if err != nil {
		return err
	}
	def, err := d.Items.FindByID(referralRewardItemID)
	if err != nil {
		return err
	}
	reward, err := def.NewInstance(1)
	if err != nil {
		return err
	}
	dep.AppendDelivery(reward)
	if err := d.Depots.Save(ctx, dep); err != nil {
		return err
	}
	message := ItemNotice(joining.Name+"(紹介加入)", def.Name) + " (character_id: " + joining.ID + ")"
	return d.Notifier.AddDeliveryNotice(ctx, referrerID, NoticeReferralRegistration, message)
}
