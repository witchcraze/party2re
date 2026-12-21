package god

import (
	"context"
	"errors"
	"fmt"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/progression"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/guild"
)

func (s *Service) executeHeavenWish(
	ctx context.Context,
	char *corecharacter.Character,
	wishID string,
	res *WishResult,
) error {
	wish := heavenCatalogWish(*char, wishID)

	switch wishID {
	case WishStats:
		if char.OverLevel {
			refuse(char, wish, res)
			return nil
		}
		char.Stats.MaxHP += 40
		char.Stats.MaxMP += 40
		char.Stats.Attack += 40
		char.Stats.Defense += 40
		char.Stats.Agility += 40

	case WishSP:
		if err := char.AddSP(50); err != nil {
			return err
		}

	case WishMoney:
		if err := char.AddMoney(100000); err != nil {
			return err
		}

	case WishCasinoCoins:
		if s.casino != nil {
			if _, err := s.casino.AdjustCoins(ctx, char.ID, 50000); err != nil {
				return err
			}
		}

	case WishSmallMedals:
		if err := char.AddSmallMedals(20); err != nil {
			return err
		}

	case WishLotteryTickets:
		if s.lottery != nil {
			if _, err := s.lottery.AddRaffleTickets(ctx, char.ID, 1000); err != nil {
				return err
			}
		}

	case WishGuildRank:
		if s.guilds == nil {
			return ErrWishRequirement
		}
		// Outside a guild the wish is granted with no effect (god.cgi:38).
		g, _, err := s.guilds.GetByCharacter(ctx, char.ID)
		if err == nil {
			err = s.guilds.AddPoints(ctx, g.ID, 1000)
		}
		if err != nil && !errors.Is(err, guild.ErrCharacterNotInGuild) {
			return err
		}

	case WishGuildGorgeous:
		if s.guilds == nil {
			return ErrWishRequirement
		}
		if err := s.guilds.MakeGorgeous(ctx, char.ID); err != nil && !errors.Is(err, guild.ErrCharacterNotInGuild) {
			return err // outside a guild: granted with no effect (god.cgi:46)
		}

	case WishRefresh:
		char.ReduceTired(150)

	case WishAllOrbs:
		char.SetAllOrbs()

	case WishCelestialDragon:
		if char.JobID == "job-70" || char.OldJobID == "job-70" || char.JobID == "70" || char.OldJobID == "70" {
			refuse(char, wish, res)
			return nil
		}
		if s.jobs == nil {
			return ErrNilDependency
		}
		wasOverLevel := char.OverLevel
		if err := s.jobs.ApplyGrantedJobChange(ctx, char, "job-70"); err != nil {
			return err
		}
		char.OverLevel = wasOverLevel

	case WishGodOfNewWorld:
		if s.appearance != nil {
			undo, err := s.appearance.ApplyCostume(ctx, char.ID, "chr_052")
			if err != nil {
				return err
			}
			economy.OnRollback(ctx, undo)
		}
		if s.homes != nil {
			if err := s.homes.UpdateHomeWallpaper(ctx, char.ID, "god.gif"); err != nil {
				return err
			}
		}

	case WishOrtega:
		if s.homeMembers != nil {
			err := s.homeMembers.AddMember(ctx, HomeMember{
				CharacterID: char.ID,
				IsNPC:       true,
				Name:        "オルテガ",
				Icon:        "chr_029",
			})
			if err != nil {
				return err
			}
		}

	case WishSecretMaid:
		if s.homeMembers != nil {
			err := s.homeMembers.AddMember(ctx, HomeMember{
				CharacterID: char.ID,
				IsNPC:       true,
				Name:        "メイド",
				Icon:        "chr_026",
			})
			if err != nil {
				return err
			}
		}

	case WishCat:
		catName := "白猫"
		catIcon := "chr_030"
		if s.randFloat() >= 0.5 {
			catName = "黒猫"
			catIcon = "chr_031"
		}
		if s.homeMembers != nil {
			err := s.homeMembers.AddMember(ctx, HomeMember{
				CharacterID: char.ID,
				IsNPC:       true,
				Name:        catName,
				Icon:        catIcon,
			})
			if err != nil {
				return err
			}
		}

	case WishEroticBook:
		if s.depots == nil {
			return ErrNilDependency
		}
		dep, err := s.depots.FindByCharacterIDForUpdate(ctx, char.ID)
		if errors.Is(err, depot.ErrNotFound) {
			dep, err = depot.NewDepotWithCapacity(char.ID, char.JobLevel, 0, char.OverDepot)
			if err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		dep.RefreshCapacity(char.JobLevel, char.OverDepot)
		inst, err := coreitem.NewInstance("item-058", 1)
		if err != nil {
			return err
		}
		dep.Deliver(inst)
		if err := s.depots.Save(ctx, dep); err != nil {
			return err
		}

	case WishAlchemyRecipe:
		if s.depots == nil {
			return ErrNilDependency
		}
		recipeID := "item-128"
		if s.randFloat() >= 0.5 {
			recipeID = "item-129"
		}
		dep, err := s.depots.FindByCharacterIDForUpdate(ctx, char.ID)
		if errors.Is(err, depot.ErrNotFound) {
			dep, err = depot.NewDepotWithCapacity(char.ID, char.JobLevel, 0, char.OverDepot)
			if err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		dep.RefreshCapacity(char.JobLevel, char.OverDepot)
		inst, err := coreitem.NewInstance(recipeID, 1)
		if err != nil {
			return err
		}
		dep.Deliver(inst)
		if err := s.depots.Save(ctx, dep); err != nil {
			return err
		}

	case WishLover:
		refuse(char, wish, res)
		return nil

	case WishLimitBreakLevel:
		if char.Level < 99 || char.OverLevel || char.JobMemory.IsTemporary() {
			return fmt.Errorf("%w: %w", ErrWishRequirement, ErrLimitBreakUnavailable)
		}
		char.OverLevel = true

	case WishRestoreLevelLimit:
		if !char.OverLevel {
			return fmt.Errorf("%w: %w", ErrWishRequirement, ErrLimitBreakNotActive)
		}
		char.OverLevel = false

	default:
		return ErrWishNotFound
	}

	char.Stats.Clamp(char.OverLevel, char.Level)
	progression.ClampLevel(char)
	if err := s.characters.Update(ctx, *char); err != nil {
		return err
	}

	// Guild wishes can be granted with no effect even when unavailable in the list.
	wish.Available = true
	*res = WishResult{Character: *char, Wish: wish}
	return nil
}
