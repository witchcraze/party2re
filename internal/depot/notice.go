package depot

import (
	"context"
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

// SetDeliveryNotifier registers the recipient notices of sends. Configure before
// serving requests.
func (s *Service) SetDeliveryNotifier(notifier DeliveryNotifier) {
	s.notifier = notifier
}

func notifyMoneySent(ctx context.Context, notifier DeliveryNotifier, recipientID string) error {
	return notifier.AddDeliveryFlag(ctx, recipientID, NoticeMoneyTransfer, "預かり所で送金分を受け取れます。")
}

func ItemNotice(sender, name string) string {
	return fmt.Sprintf("%sからの品物「%s」を預かり所で受け取れます。", sender, name)
}

func (d Delivery) NotifyItem(ctx context.Context, recipientID, senderName, itemID string) error {
	return d.notifyItems(ctx, recipientID, senderName, itemID, 1)
}

func (d Delivery) notifyItems(ctx context.Context, recipientID, senderName, itemID string, count int) error {
	if count <= 0 {
		return nil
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
