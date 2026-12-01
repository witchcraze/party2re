package battle

import (
	"context"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/progression"
	"github.com/witchcraze/party2re/internal/depot"
)

func (s *Service) applyRewardsForCharacter(
	ctx context.Context,
	char *corecharacter.Character,
	inv *coreinventory.Inventory,
	held string,
	reward corebattle.Reward,
	drops []string,
	finalized bool,
	deferGrowth bool,
) (int, int, int, progression.LevelUpResult, []coreitem.Instance, []coreitem.Instance, error) {
	blessing := ""
	if !finalized {
		var err error
		blessing, err = s.queryBlessing(ctx, char.ID)
		if err != nil {
			return 0, 0, 0, progression.LevelUpResult{}, nil, nil, err
		}
	}

	gainedGold := reward.Currency
	if gainedGold > 0 {
		// Chapel Blessing 1 ("お金がほしい"): 25% chance of 1.5x Gold (party2/lib/_battle.cgi:186-189, rand(4) < 1)
		if IsGoldBlessing(blessing) && s.rollIntn(4) == 0 {
			gainedGold = int(float64(gainedGold) * 1.5)
		}
		if err := char.AddMoney(gainedGold); err != nil {
			return 0, 0, 0, progression.LevelUpResult{}, nil, nil, err
		}
	}

	gainedEXP := reward.Experience
	var lvlRes progression.LevelUpResult
	if gainedEXP > 0 && deferGrowth {
		if err := progression.AccrueExperience(char, gainedEXP); err != nil {
			return 0, 0, 0, progression.LevelUpResult{}, nil, nil, err
		}
	} else if gainedEXP > 0 {
		// Chapel Blessing 2 ("強くなりたい"): 25% chance of 1.5x EXP (party2/lib/_battle.cgi:190-193, rand(4) < 1)
		if IsExpBlessing(blessing) && s.rollIntn(4) == 0 {
			gainedEXP = int(float64(gainedEXP) * 1.5)
		}
		opts := progression.ApplyExperienceOptions{
			HasSkillOrb:  held == ItemSkillOrb,
			StatOrbItems: map[string]bool{held: true},
		}
		if s.skillProvider != nil && char.JobID != "" {
			opts.JobSkills = s.skillProvider.SkillsForJob(char.JobID)
		}
		var jobDef job.Definition
		if s.jobProvider != nil && char.JobID != "" {
			if def, err := s.jobProvider.FindByID(char.JobID); err == nil {
				jobDef = def
			}
		}
		res, err := progression.ApplyExperienceWithJobFull(char, gainedEXP, jobDef, s.rng, opts)
		if err != nil {
			return 0, 0, 0, progression.LevelUpResult{}, nil, nil, err
		}
		lvlRes = res
	}

	// Crystal rewards (_battle.cgi:145-150, 178-228)
	gainedCrystals := reward.Crystals
	if gainedCrystals > 0 {
		if err := char.AddCrystal(gainedCrystals); err != nil {
			return 0, 0, 0, progression.LevelUpResult{}, nil, nil, err
		}
	}

	var invDrops []coreitem.Instance
	var depotDrops []coreitem.Instance

	for _, definitionID := range drops {
		inst, err := coreitem.NewInstance(definitionID, 1)
		if err != nil {
			continue
		}

		if depot.AcceptsTreasure(inv, definitionID) {
			if err := inv.Add(inst); err == nil {
				invDrops = append(invDrops, inst)
				continue
			}
		}

		// Overflow routes to depot
		depotDrops = append(depotDrops, inst)
	}

	return gainedGold, gainedEXP, gainedCrystals, lvlRes, invDrops, depotDrops, nil
}

// recordHeldCollection is add_collection after a treasure tool entered the
// empty tool hand (_npc_action.cgi:66–71): every held hand item is registered.
// Depot and lost deliveries register nothing.
func (s *Service) recordHeldCollection(ctx context.Context, inv coreinventory.Inventory, handDrops []coreitem.Instance) error {
	if s.collectionRecorder == nil || len(handDrops) == 0 {
		return nil
	}
	catalog, err := coreitem.DefaultCatalog()
	if err != nil {
		return err
	}
	for _, held := range inv.Items {
		def, err := catalog.FindByID(held.DefinitionID)
		if err != nil {
			return err
		}
		if err := s.collectionRecorder.RecordItemDiscovered(ctx, inv.CharacterID, def.ID, def.Name, coreitem.LegacyCollectionCategory(def.LegacyHandKind())); err != nil {
			return err
		}
	}
	return nil
}

func (req ApplyPostBattleRequest) rewardForCharacter(charID string) corebattle.Reward {
	if req.RecipientRewards != nil {
		return req.RecipientRewards[charID]
	}
	return req.BattleResult.TotalReward
}

func (s *Service) deliverToDepot(
	ctx context.Context,
	charID string,
	char corecharacter.Character,
	items []coreitem.Instance,
	resp *ApplyPostBattleResponse,
) error {
	if len(items) == 0 {
		return nil
	}
	if char.ID == "" {
		char.ID = charID
	}
	results, err := depot.DeliverRewardItems(ctx, nil, s.depotRepo, char, items, depot.PolicyTreatOverflowAsLost)
	if err != nil {
		return err
	}
	for _, r := range results {
		if r.DeliveredTo == depot.DeliveredToDepot {
			resp.DepotDeliveries[charID] = append(resp.DepotDeliveries[charID], r.Item)
		} else {
			resp.LostDrops[charID] = append(resp.LostDrops[charID], r.Item)
		}
	}
	return nil
}
