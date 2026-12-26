package job

import (
	"context"
	"errors"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/economy"
)

// RestoreActiveJob restores state.CurrentJobID to jobID and saves state to repository.
func (s *Service) RestoreActiveJob(ctx context.Context, characterID, jobID string) error {
	if s.repository == nil {
		return errors.New("job repository is nil")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	state, err := s.repository.FindByCharacterID(ctx, characterID)
	if err != nil {
		if isNotFound(err) {
			state, err = corejob.NewCharacterJob(characterID, jobID)
			if err != nil {
				return err
			}
		} else {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	state.RestoreCurrentJob(jobID)
	return s.repository.Save(ctx, state)
}

// RestoreJobMemory returns from a persistent job memory to the remembered jobs
// (job_change.cgi job_reverse). Like legacy job_exchange, it is refused while
// limit-broken; a temporary memory reverts only on sleep (home.cgi:195), and
// holding item-243 turns the command into a temporary recall (job_change.cgi:133-135).
func (s *Service) RestoreJobMemory(ctx context.Context, characterID string) (corecharacter.Character, corejob.CharacterJob, error) {
	char, err := s.preflightJobMemory(ctx, characterID)
	if err != nil {
		return corecharacter.Character{}, corejob.CharacterJob{}, err
	}
	if !char.JobMemory.IsPersistent() {
		return corecharacter.Character{}, corejob.CharacterJob{}, corejob.ErrJobUnavailable
	}
	req := economy.TransactionRequest{CharacterID: characterID, LockInventory: true}
	var restored corecharacter.Character
	var restoredState corejob.CharacterJob
	_, err = s.economy.ExecuteTransaction(ctx, req, func(tc *economy.TxContext) error {
		if tc.Character.OverLevel || !tc.Character.JobMemory.IsPersistent() || tc.Inventory.Quantity(temporaryRecallItemID) > 0 {
			return corejob.ErrJobUnavailable
		}
		tc.Character.RevertJobMemory()
		if err := s.resetCostume(tc.Context, characterID); err != nil {
			return err
		}
		// The trajectory snapshots SQL state before the economy runner's final save.
		if err := s.characters.Update(tc.Context, tc.Character); err != nil {
			return err
		}
		st, err := s.loadState(tc.Context, tc.Character)
		if err != nil {
			return err
		}
		st.RestoreCurrentJob(tc.Character.JobID)
		if err := s.repository.Save(tc.Context, st); err != nil {
			return err
		}
		restoredJobs := s.jobName(tc.Character.JobID)
		if tc.Character.OldJobID != "" {
			restoredJobs += "と" + s.jobName(tc.Character.OldJobID) + "の組み合わせ"
		}
		if err := s.memories.Record(tc.Context, characterID, corecharacter.MemoryJobRevert, restoredJobs+"に戻った。"); err != nil {
			return err
		}
		restored = tc.Character
		restoredState = st
		return nil
	})
	if err != nil {
		return corecharacter.Character{}, corejob.CharacterJob{}, err
	}
	return restored, restoredState, nil
}

// preflightJobMemory loads the character for a memory start or restore and
// applies legacy job_exchange's limit-break refusal (job_change.cgi:361-364).
func (s *Service) preflightJobMemory(ctx context.Context, characterID string) (corecharacter.Character, error) {
	if s.characters == nil {
		return corecharacter.Character{}, errors.New("character repository not configured")
	}
	if s.economy == nil {
		return corecharacter.Character{}, errors.New("economy service not configured")
	}
	char, err := s.characters.FindByID(ctx, characterID)
	if err != nil {
		return corecharacter.Character{}, err
	}
	if char.OverLevel {
		return corecharacter.Character{}, corejob.ErrJobUnavailable
	}
	return char, nil
}

// ExchangeJob starts a job memory with the held recall item: item-243 a
// temporary one, otherwise item-168 a persistent one (job_change.cgi:118-136
// dispatches on the single held item).
func (s *Service) ExchangeJob(ctx context.Context, characterID, targetJobID, targetOldJobID string) (corecharacter.Character, corejob.CharacterJob, error) {
	char, err := s.preflightJobMemory(ctx, characterID)
	if err != nil {
		return corecharacter.Character{}, corejob.CharacterJob{}, err
	}

	state, err := s.loadState(ctx, char)
	if err != nil {
		return corecharacter.Character{}, corejob.CharacterJob{}, err
	}
	if targetJobID == "" || targetOldJobID == "" || targetJobID == targetOldJobID ||
		!state.HasRecordedJob(targetJobID) || !state.HasRecordedJob(targetOldJobID) {
		return corecharacter.Character{}, corejob.CharacterJob{}, corejob.ErrJobUnavailable
	}
	targetDef, err := s.GetDefinition(targetJobID)
	if err != nil {
		return corecharacter.Character{}, corejob.CharacterJob{}, err
	}
	if targetDef.RequiredGender != "" && targetDef.RequiredGender != char.Gender {
		return corecharacter.Character{}, corejob.CharacterJob{}, corejob.ErrJobUnavailable
	}
	targetOldDef, err := s.GetDefinition(targetOldJobID)
	if err != nil {
		return corecharacter.Character{}, corejob.CharacterJob{}, err
	}
	if _, ok := state.SavedSP(targetJobID); !ok {
		return corecharacter.Character{}, corejob.CharacterJob{}, corejob.ErrJobUnavailable
	}
	if _, ok := state.SavedSP(targetOldJobID); !ok {
		return corecharacter.Character{}, corejob.CharacterJob{}, corejob.ErrJobUnavailable
	}

	reqItem, err := s.heldRecallItem(ctx, characterID)
	if err != nil {
		return corecharacter.Character{}, corejob.CharacterJob{}, err
	}
	kind := recallKind(reqItem)
	if !kind.CanStartOver(char.JobMemory) {
		return corecharacter.Character{}, corejob.CharacterJob{}, corejob.ErrJobUnavailable
	}

	req := economy.TransactionRequest{
		CharacterID:   characterID,
		LockInventory: true,
		Cost: economy.ResourceCost{
			ItemDefinitionID:  reqItem,
			ItemDefinitionQty: 1,
		},
	}
	var updated corecharacter.Character
	var updatedState corejob.CharacterJob
	_, err = s.economy.ExecuteTransaction(ctx, req, func(tc *economy.TxContext) error {
		if tc.Character.OverLevel || !kind.CanStartOver(tc.Character.JobMemory) ||
			(targetDef.RequiredGender != "" && targetDef.RequiredGender != tc.Character.Gender) {
			return corejob.ErrJobUnavailable
		}
		st, err := s.loadState(tc.Context, tc.Character)
		if err != nil {
			return err
		}
		if !st.HasRecordedJob(targetJobID) || !st.HasRecordedJob(targetOldJobID) {
			return corejob.ErrJobUnavailable
		}
		spVal, ok := st.SavedSP(targetJobID)
		if !ok {
			return corejob.ErrJobUnavailable
		}
		oldSPVal, ok := st.SavedSP(targetOldJobID)
		if !ok {
			return corejob.ErrJobUnavailable
		}
		tc.Character.JobMemory = &corecharacter.JobMemory{
			Kind:     kind,
			JobID:    tc.Character.JobID,
			SP:       tc.Character.SP,
			OldJobID: tc.Character.OldJobID,
			OldSP:    tc.Character.OldSP,
			Covered:  tc.Character.JobMemory,
		}
		if err := tc.Character.ApplyJobMemory(targetJobID, spVal, targetOldJobID, oldSPVal); err != nil {
			return err
		}
		if err := s.resetCostume(tc.Context, characterID); err != nil {
			return err
		}
		// Recall records the recalled job, unlike a normal job change.
		if err := s.characters.Update(tc.Context, tc.Character); err != nil {
			return err
		}
		st.RestoreCurrentJob(targetJobID)
		if err := s.repository.Save(tc.Context, st); err != nil {
			return err
		}
		if err := s.memories.Record(tc.Context, characterID, corecharacter.MemoryJobRecall,
			targetDef.Name+"と"+targetOldDef.Name+"の記憶がよみがえった。"); err != nil {
			return err
		}
		updated = tc.Character
		updatedState = st
		return nil
	})
	if err != nil {
		if errors.Is(err, economy.ErrItemNotFound) || errors.Is(err, economy.ErrInsufficientItemQuantity) {
			return corecharacter.Character{}, corejob.CharacterJob{}, ErrRequiredItem
		}
		return corecharacter.Character{}, corejob.CharacterJob{}, err
	}
	return updated, updatedState, nil
}

// temporaryRecallItemID starts a temporary memory; item-168 a persistent one.
const temporaryRecallItemID = "item-243"

func recallKind(itemID string) corecharacter.JobMemoryKind {
	if itemID == temporaryRecallItemID {
		return corecharacter.JobMemoryKindTemporary
	}
	return corecharacter.JobMemoryKindPersistent
}

// recallItemPreference orders the recall items; legacy assigns the item-243
// action last, so it wins (job_change.cgi:129-134).
var recallItemPreference = []string{temporaryRecallItemID, "item-168"}

// heldRecallItem is the recall item in the held field; the economy runner
// re-checks it under lock when consuming it.
func (s *Service) heldRecallItem(ctx context.Context, characterID string) (string, error) {
	if s.inventories == nil {
		return "", ErrRequiredItem
	}
	inv, err := s.inventories.FindByCharacterID(ctx, characterID)
	if err != nil {
		return "", err
	}
	for _, id := range recallItemPreference {
		if inv.Quantity(id) > 0 {
			return id, nil
		}
	}
	return "", ErrRequiredItem
}
