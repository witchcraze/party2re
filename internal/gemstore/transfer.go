package gemstore

import (
	"context"
	"errors"
	"slices"
	"strings"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/placelog"
)

// DeliveryNotifier records the recipient's Home notice inside the send transaction.
type DeliveryNotifier interface {
	AddDeliveryNotice(ctx context.Context, characterID, noticeType, message string) error
}

// SetDeliveryNotifier enables recipient notices for gem sends; configure before serving requests.
func (s *Service) SetDeliveryNotifier(notifier DeliveryNotifier) {
	s.notifier = notifier
}

// SendGem moves a gem from the sender's Gem Box to the named recipient's, who may be the sender.
func (s *Service) SendGem(ctx context.Context, senderID, recipientName, itemInstanceOrDefID string) (SendResult, error) {
	senderID = strings.TrimSpace(senderID)
	itemInstanceOrDefID = strings.TrimSpace(itemInstanceOrDefID)

	if senderID == "" {
		return SendResult{}, ErrInvalidCharacterID
	}
	addressed, err := placelog.ResolveRecipient(ctx, s.names, recipientName)
	if err != nil {
		return SendResult{}, err
	}
	recipientID := addressed.ID
	if itemInstanceOrDefID == "" {
		return SendResult{}, ErrInvalidGemID
	}

	// Ascending lock order; a send to oneself locks and saves its one row once.
	ids := []string{senderID, recipientID}
	slices.Sort(ids)
	ids = slices.Compact(ids)

	var res SendResult
	run := func(txCtx context.Context) error {
		// 1. Lock characters (Rank 2)
		chars := make(map[string]corecharacter.Character, len(ids))
		for _, id := range ids {
			char, err := s.characters.FindByIDForUpdate(txCtx, id)
			if id == recipientID && errors.Is(err, corecharacter.ErrNotFound) {
				return placelog.RecipientNotFoundError{Name: addressed.Name} // deleted after the lookup
			}
			if err != nil {
				return err
			}
			chars[id] = char
		}
		senderChar, recipientChar := chars[senderID], chars[recipientID]

		if err := s.checkMutation(txCtx, senderID); err != nil {
			return err
		}

		// 2. Lock gem boxes (Rank 8)
		boxes := make(map[string]*GemBox, len(ids))
		for _, id := range ids {
			box, err := s.getOrCreateGemBoxForUpdate(txCtx, chars[id])
			if err != nil {
				return err
			}
			boxes[id] = &box
		}
		senderBox, recipientBox := boxes[senderID], boxes[recipientID]

		// get_you_gem_box_c counts the recipient's box against the sender's
		// job-level maximum (system.cgi:1482-1493, gem_store.cgi:231-235).
		if recipientBox.Count() >= CalculateGemBoxCapacity(senderChar.JobLevel) {
			return ErrRecipientGemBoxFull
		}

		targetInst, ok := senderBox.FindItem(itemInstanceOrDefID)
		if !ok {
			return ErrItemNotOwned
		}

		gem, ok := s.catalog.FindGemByID(targetInst.DefinitionID)
		if !ok {
			return ErrGemNotFound
		}

		if _, err := senderBox.RemoveItem(targetInst.ID); err != nil {
			return err
		}

		transferInstance, err := coreitem.NewInstance(gem.ID, 1)
		if err != nil {
			return err
		}

		recipientBox.Deliver(transferInstance)

		for _, id := range ids {
			if err := s.gemBoxes.Save(txCtx, *boxes[id]); err != nil {
				return err
			}
		}
		if s.notifier != nil {
			// send_gem reuses send_item's Depot wording for the Gem Box (system.cgi:1463–1479).
			if err := s.notifier.AddDeliveryNotice(txCtx, recipientID, depot.NoticeItemTransfer,
				depot.ItemNotice(senderChar.Name, gem.Name)); err != nil {
				return err
			}
		}

		res = SendResult{
			SenderCharacter:    senderChar,
			RecipientCharacter: recipientChar,
			SenderGemBox:       *senderBox,
			RecipientGemBox:    *recipientBox,
			Gem:                gem,
		}
		return nil
	}

	if err := s.txProvider.RunInTx(ctx, run); err != nil {
		return SendResult{}, err
	}

	return res, nil
}
