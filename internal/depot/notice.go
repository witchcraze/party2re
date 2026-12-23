package depot

import (
	"context"
	"errors"
	"fmt"
)

const (
	NoticeItemTransfer         = "item_transfer"
	NoticeMoneyTransfer        = "money_transfer"
	NoticeReferralRegistration = "referral_registration"
)

// DeliveryNotifier records recipient Home notices inside the caller's transaction.
type DeliveryNotifier interface {
	AddDeliveryNotice(ctx context.Context, characterID, noticeType, message string) error
	// AddDeliveryFlag skips the notice while one of the same type is uncleared.
	AddDeliveryFlag(ctx context.Context, characterID, noticeType, message string) error
}

// SetDeliveryNotifier enables recipient notices for sends. Configure before
// serving requests; without one, sends record no notice.
func (s *Service) SetDeliveryNotifier(notifier DeliveryNotifier) {
	s.notifier = notifier
}

func notifyMoneySent(ctx context.Context, notifier DeliveryNotifier, recipientID string) error {
	if notifier == nil {
		return nil
	}
	return notifier.AddDeliveryFlag(ctx, recipientID, NoticeMoneyTransfer, "預かり所で送金分を受け取れます。")
}

func ItemNotice(sender, name string) string {
	return fmt.Sprintf("%sからの品物「%s」を預かり所で受け取れます。", sender, name)
}

func (d Delivery) NotifyItem(ctx context.Context, recipientID, senderName, itemID string) error {
	return d.notifyItems(ctx, recipientID, senderName, itemID, 1)
}

func (d Delivery) notifyItems(ctx context.Context, recipientID, senderName, itemID string, count int) error {
	if count == 0 {
		return nil
	}
	if d.Items == nil || d.Notifier == nil {
		return errors.New("depot item notices require item definitions and a notifier")
	}
	def, err := d.Items.FindByID(itemID)
	if err != nil {
		return fmt.Errorf("notice item %s: %w", itemID, err)
	}
	msg := ItemNotice(senderName, def.Name)
	for range count {
		if err := d.Notifier.AddDeliveryNotice(ctx, recipientID, NoticeItemTransfer, msg); err != nil {
			return err
		}
	}
	return nil
}
