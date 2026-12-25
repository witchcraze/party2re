package depot

import (
	"context"
	"errors"
	"strings"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/id"
)

func (s *Service) lockTransferCharacters(txCtx context.Context, fromCharacterID, toCharacterID string) (corecharacter.Character, corecharacter.Character, error) {
	if fromCharacterID == toCharacterID {
		c, err := s.charRepo.FindByIDForUpdate(txCtx, fromCharacterID)
		if err != nil {
			if errors.Is(err, corecharacter.ErrNotFound) {
				return corecharacter.Character{}, corecharacter.Character{}, ErrRecipientNotFound
			}
			return corecharacter.Character{}, corecharacter.Character{}, err
		}
		return c, c, nil
	}

	firstID, secondID := id.Sort2(fromCharacterID, toCharacterID)
	c1, err := s.charRepo.FindByIDForUpdate(txCtx, firstID)
	if err != nil {
		if errors.Is(err, corecharacter.ErrNotFound) {
			return corecharacter.Character{}, corecharacter.Character{}, ErrRecipientNotFound
		}
		return corecharacter.Character{}, corecharacter.Character{}, err
	}
	c2, err := s.charRepo.FindByIDForUpdate(txCtx, secondID)
	if err != nil {
		if errors.Is(err, corecharacter.ErrNotFound) {
			return corecharacter.Character{}, corecharacter.Character{}, ErrRecipientNotFound
		}
		return corecharacter.Character{}, corecharacter.Character{}, err
	}
	if c1.ID == fromCharacterID {
		return c1, c2, nil
	}
	return c2, c1, nil
}

// SendMoney moves gold from the sender's wallet into a remittance held for the
// recipient (including oneself), under ascending character row locks, then Depot(5) and notice rows(8).
func (s *Service) SendMoney(ctx context.Context, fromCharacterID, toCharacterID string, amount int) (Receipt, error) {
	fromCharacterID = strings.TrimSpace(fromCharacterID)
	toCharacterID = strings.TrimSpace(toCharacterID)
	if fromCharacterID == "" || toCharacterID == "" {
		return Receipt{}, ErrInvalidCharacterID
	}
	if amount <= 0 {
		return Receipt{}, ErrInvalidAmount
	}
	if s.remittances == nil {
		return Receipt{}, errRemittancesUnconfigured
	}

	var senderDepot Depot
	var recipientName string

	err := s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		sender, recipient, err := s.lockTransferCharacters(txCtx, fromCharacterID, toCharacterID)
		if err != nil {
			return err
		}
		if err := s.checkMutation(txCtx, fromCharacterID); err != nil {
			return err
		}
		recipientName = recipient.Name

		// okuru rejects a full recipient Depot before gold too (depot.cgi:349-353).
		recDepot, err := s.findOrCreateDepot(txCtx, toCharacterID, recipient)
		if err != nil {
			return err
		}
		if recDepot.IsFull() {
			return ErrRecipientDepotFull
		}
		if sender.Money < amount {
			return ErrInsufficientFunds
		}
		if err := sender.DeductMoney(amount); err != nil {
			return ErrInsufficientFunds
		}
		if err := s.charRepo.Update(txCtx, sender); err != nil {
			return err
		}
		// send_money holds the gold until the recipient collects it (system.cgi:842–855).
		if err := s.remittances.AddRemittance(txCtx, Remittance{ID: id.New(), CharacterID: toCharacterID,
			Amount: amount, Source: RemittanceDepotTransfer, SenderName: sender.Name}); err != nil {
			return err
		}

		if fromCharacterID == toCharacterID {
			senderDepot = recDepot
		} else {
			sDep, err := s.depotSnapshot(txCtx, sender)
			if err != nil {
				return err
			}
			senderDepot = sDep
		}
		// Notice rows (Rank 8) follow every Depot lock (Rank 5).
		return notifyMoneySent(txCtx, s.notifier, toCharacterID)
	})
	if err != nil {
		return Receipt{}, err
	}
	return Receipt{Depot: senderDepot, RecipientName: recipientName}, nil
}

// SendItem transfers an item from sender's inventory to recipient's depot (including oneself) using strict lock hierarchy:
// Transaction: RunInTx.
// Lock Order: characters(2, ascending IDs) -> sender inventory/equipment(3) -> recipient Depot(5) -> notice insert.
func (s *Service) SendItem(ctx context.Context, fromCharacterID, toCharacterID, itemInstanceID string) (Receipt, error) {
	fromCharacterID = strings.TrimSpace(fromCharacterID)
	toCharacterID = strings.TrimSpace(toCharacterID)
	itemInstanceID = strings.TrimSpace(itemInstanceID)

	if fromCharacterID == "" || toCharacterID == "" {
		return Receipt{}, ErrInvalidCharacterID
	}
	if itemInstanceID == "" {
		return Receipt{}, ErrInvalidItemInstanceID
	}

	var senderDepot Depot
	var itemName, recipientName string

	err := s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		// Rank 2: Characters in ascending order (locked once on self-transfer)
		sender, recipient, err := s.lockTransferCharacters(txCtx, fromCharacterID, toCharacterID)
		if err != nil {
			return err
		}
		if err := s.checkMutation(txCtx, fromCharacterID); err != nil {
			return err
		}
		recipientName = recipient.Name

		// Rank 3: Sender inventory
		senderInv, err := s.invRepo.FindByCharacterIDForUpdate(txCtx, fromCharacterID)
		if err != nil {
			return err
		}
		itemInst, found := senderInv.Find(itemInstanceID)
		if !found {
			return ErrItemNotFound
		}
		itemName = s.itemName(itemInst.DefinitionID)
		detached, err := s.detachEquipment(txCtx, &sender, itemInstanceID)
		if err != nil {
			return err
		}

		// Rank 5: Recipient depot
		recDepot, err := s.findOrCreateDepot(txCtx, toCharacterID, recipient)
		if err != nil {
			return err
		}
		// An existing stack does not bypass the full check (depot.cgi:349-353).
		if recDepot.IsFull() {
			return ErrRecipientDepotFull
		}
		recDepot.Deliver(itemInst)

		if err := senderInv.Consume(itemInstanceID, itemInst.Quantity); err != nil {
			return err
		}
		if detached {
			if err := s.charRepo.Update(txCtx, sender); err != nil {
				return err
			}
		}
		if err := s.invRepo.Save(txCtx, senderInv); err != nil {
			return err
		}
		if err := s.saveDepot(txCtx, recDepot); err != nil {
			return err
		}

		if fromCharacterID == toCharacterID {
			senderDepot = recDepot
		} else {
			sDep, err := s.depotSnapshot(txCtx, sender)
			if err != nil {
				return err
			}
			senderDepot = sDep
		}
		// Notice rows (Rank 8) follow every Depot lock (Rank 5).
		if s.notifier == nil {
			return nil
		}
		return (Delivery{Items: s.itemDefs, Notifier: s.notifier}).NotifyItem(txCtx, toCharacterID, sender.Name, itemInst.DefinitionID)
	})
	if err != nil {
		return Receipt{}, err
	}
	return Receipt{Depot: senderDepot, ItemName: itemName, RecipientName: recipientName}, nil
}
