package store

import (
	"context"
	"slices"

	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/validation"
	"github.com/witchcraze/party2re/internal/wallpaper"
)

// ChangeStoreName updates the store's signboard name (requires 5,000 G balance, 0 G deducted).
// Transaction: RunInTx
// Lock Order: store_name_lock(0) -> characters(2)
func (s *Service) ChangeStoreName(ctx context.Context, characterID, cleanName string) error {
	cleanName = validation.StripLegacyText(cleanName)
	if err := ValidateStoreName(cleanName); err != nil {
		return err
	}

	now := s.nowFunc().UTC()

	return s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		if err := s.repo.LockStoreNamesForUpdate(txCtx); err != nil {
			return err
		}
		char, err := s.charRepo.FindByIDForUpdate(txCtx, characterID)
		if err != nil {
			return err
		}
		if err := s.checkMutation(txCtx, characterID); err != nil {
			return err
		}

		if char.Money < NameChangePrice {
			return ErrInsufficientFunds
		}

		st, err := s.repo.GetStoreByCharacterID(txCtx, characterID)
		if err != nil {
			return err
		}
		if !st.IsActive(now) {
			return ErrStoreExpired
		}

		// Legacy rejects any active store with the name, including the actor's own.
		taken, err := s.repo.ActiveStoreNameExists(txCtx, cleanName, now)
		if err != nil {
			return err
		}
		if taken {
			return ErrStoreNameTaken
		}

		st.StoreName = cleanName
		st.UpdatedAt = now
		return s.repo.SaveStore(txCtx, st)
	})
}

// ChangeWallpaper changes the store's interior wallpaper style.
// Transaction: ExecuteTransaction
// Lock Order: characters(2) -> character_stores(8)
func (s *Service) ChangeWallpaper(ctx context.Context, characterID, name string) error {
	if s.txRunner == nil {
		return economy.ErrNilDependency
	}
	cost, ok := wallpaper.Prices[name]
	if !ok {
		return ErrInvalidWallpaper
	}

	now := s.nowFunc().UTC()

	_, err := s.txRunner.ExecuteTransaction(ctx, economy.TransactionRequest{
		CharacterID: characterID,
	}, func(tc *economy.TxContext) error {
		if tc.Character.Money < cost {
			return ErrInsufficientFunds
		}

		st, err := s.repo.GetStoreByCharacterID(tc, characterID)
		if err != nil {
			return err
		}
		if !st.IsActive(now) {
			return ErrStoreExpired
		}

		if cost > 0 {
			if err := tc.Character.DeductMoney(cost); err != nil {
				return ErrInsufficientFunds
			}
		}

		st.Wallpaper = name
		st.UpdatedAt = now
		return s.repo.SaveStore(tc, st)
	})
	return mapEconomyError(err)
}

// AddInterior adds a piece of furniture to the store (requires 1,000 G balance, 0 G deducted, up to 5 items).
func (s *Service) AddInterior(ctx context.Context, characterID, furnitureID string) (*Interior, error) {
	if !ValidFurnitures[furnitureID] {
		return nil, ErrInvalidInterior
	}

	now := s.nowFunc().UTC()
	var createdInterior *Interior

	err := s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		char, err := s.charRepo.FindByIDForUpdate(txCtx, characterID)
		if err != nil {
			return err
		}
		if err := s.checkMutation(txCtx, characterID); err != nil {
			return err
		}

		if char.Money < InteriorPrice {
			return ErrInsufficientFunds
		}

		st, err := s.repo.GetStoreByCharacterID(txCtx, characterID)
		if err != nil {
			return err
		}
		if !st.IsActive(now) {
			return ErrStoreExpired
		}

		interiors, err := s.repo.GetInteriorsByStoreID(txCtx, st.ID)
		if err != nil {
			return err
		}
		if len(interiors) >= MaxInteriorCount {
			return ErrMaxInteriorsReached
		}

		interiorObj := Interior{
			ID:          id.New(),
			StoreID:     st.ID,
			CharacterID: characterID,
			FurnitureID: furnitureID,
			Name:        furnitureID,
			SlotIndex:   len(interiors),
			CreatedAt:   now,
		}
		if err := s.repo.SaveInterior(txCtx, interiorObj); err != nil {
			return err
		}

		createdInterior = &interiorObj
		return nil
	})
	if err != nil {
		return nil, err
	}
	return createdInterior, nil
}

// RenameInterior renames the selected interior and every other interior that
// shares its current name: legacy nazukeru never sets its stop flag $f_end
// (store.cgi:696), so it renames all matches. It returns the former name.
// Transaction: RunInTx
// Lock Order: characters(2) -> store_interiors(8)
func (s *Service) RenameInterior(ctx context.Context, characterID, interiorID, cleanName string) (string, error) {
	cleanName = validation.StripLegacyText(cleanName)
	if err := ValidateInteriorName(cleanName); err != nil {
		return "", err
	}

	now := s.nowFunc().UTC()
	var oldName string

	err := s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		if _, err := s.charRepo.FindByIDForUpdate(txCtx, characterID); err != nil {
			return err
		}
		if err := s.checkMutation(txCtx, characterID); err != nil {
			return err
		}
		st, err := s.repo.GetStoreByCharacterID(txCtx, characterID)
		if err != nil {
			return err
		}
		if !st.IsActive(now) {
			return ErrStoreExpired
		}

		interiors, err := s.repo.GetInteriorsByStoreID(txCtx, st.ID)
		if err != nil {
			return err
		}

		i := slices.IndexFunc(interiors, func(in Interior) bool { return in.ID == interiorID })
		if i < 0 {
			return ErrInteriorNotFound
		}
		oldName = interiors[i].Name
		for _, in := range interiors {
			if in.Name == oldName {
				if err := s.repo.UpdateInteriorName(txCtx, in.ID, cleanName); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return oldName, nil
}

// CleanInteriors clears all furniture from the store.
// Transaction: RunInTx
// Lock Order: characters(2) -> store_interiors(8)
func (s *Service) CleanInteriors(ctx context.Context, characterID string) error {
	now := s.nowFunc().UTC()

	return s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		if _, err := s.charRepo.FindByIDForUpdate(txCtx, characterID); err != nil {
			return err
		}
		if err := s.checkMutation(txCtx, characterID); err != nil {
			return err
		}
		st, err := s.repo.GetStoreByCharacterID(txCtx, characterID)
		if err != nil {
			return err
		}
		if !st.IsActive(now) {
			return ErrStoreExpired
		}

		return s.repo.DeleteInteriorsByStoreID(txCtx, st.ID)
	})
}
