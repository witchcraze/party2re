package god

import (
	"context"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/depot"
)

func (s *Service) executeUnderworldWish(
	ctx context.Context,
	char *corecharacter.Character,
	wishID string,
	res *WishResult,
) error {
	tier := underworldTier(char, wishID)
	if tier == nil {
		return ErrWishNotFound
	}
	if *tier >= corecharacter.MaxLimitBreakTier {
		refuse(char, catalogWish(buildUnderworldWishes(*char), wishID), res)
		return nil
	}
	*tier++

	if wishID == WishExpandDepot && s.depots != nil {
		dep, err := depot.FindOrCreate(ctx, s.depots, *char)
		if err != nil {
			return err
		}
		if err := s.depots.Save(ctx, dep); err != nil {
			return err
		}
	}

	if err := s.characters.Update(ctx, *char); err != nil {
		return err
	}
	*res = WishResult{Character: *char, Wish: catalogWish(buildUnderworldWishes(*char), wishID)}
	return nil
}
