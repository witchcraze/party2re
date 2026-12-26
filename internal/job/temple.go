package job

import (
	"context"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	corejob "github.com/witchcraze/party2re/internal/core/job"
)

// TempleStatus is what the job temple offers a character right now. Every
// list holds only choices the matching command would currently accept.
type TempleStatus struct {
	Changeable      []corejob.Definition
	Recallable      []corejob.Definition
	RecallOld       []corejob.Definition
	RecallItem      string // the held recall item ExchangeJob would use, or ""
	FutureMemories  []corecharacter.FutureMemory
	CanRecall       bool
	CanRestore      bool
	CanRecallFuture bool
}

// TempleStatus reads the job temple choices without mutating anything; any
// required read failure fails the whole status.
func (s *Service) TempleStatus(ctx context.Context, characterID string) (TempleStatus, error) {
	char, err := s.characters.FindByID(ctx, characterID)
	if err != nil {
		return TempleStatus{}, err
	}
	state, err := s.loadState(ctx, char)
	if err != nil {
		return TempleStatus{}, err
	}
	var inv coreinventory.Inventory
	if s.inventories != nil {
		if inv, err = s.inventories.FindByCharacterID(ctx, characterID); err != nil {
			return TempleStatus{}, err
		}
	}
	var equip coreequipment.Equipment
	if s.equipment != nil {
		if equip, err = s.equipment.FindByCharacterID(ctx, characterID); err != nil {
			return TempleStatus{}, err
		}
	}
	memories, err := s.ListFutureMemories(ctx, characterID)
	if err != nil {
		return TempleStatus{}, err
	}
	status := TempleStatus{FutureMemories: memories}
	for _, id := range recallItemPreference {
		if inv.Quantity(id) > 0 {
			status.RecallItem = id
			break
		}
	}
	canStart := !char.OverLevel && recallKind(status.RecallItem).CanStartOver(char.JobMemory)
	reqCtx := s.buildChangeContextNoItems(char, state)
	for _, def := range s.ListDefinitions() {
		genderOK := def.RequiredGender == "" || def.RequiredGender == char.Gender
		// Legacy checks gender only for the recalled current job (job_change.cgi:388-395,411-438).
		if _, ok := state.SavedSP(def.ID); ok && state.HasRecordedJob(def.ID) && def.ID != "starter" && canStart {
			status.RecallOld = append(status.RecallOld, def)
			if genderOK {
				status.Recallable = append(status.Recallable, def)
			}
		}
		if !genderOK {
			continue
		}
		if char.JobMemory != nil || corejob.ValidateRequirements(def, reqCtx) != nil {
			continue
		}
		if corejob.RequiresItemPossession(def, char.JobID, char.OldJobID) && inv.Quantity(def.RequiredItemID) < 1 {
			continue
		}
		if corejob.IsArmorConsumed(def.ID, char.JobID, char.OldJobID) && !armorEquipped(equip, inv) {
			continue
		}
		status.Changeable = append(status.Changeable, def)
	}
	// job_change.cgi:118-127 offers only the memory commands that apply.
	status.CanRecall = canStart && status.RecallItem != "" && len(status.Recallable) >= 1 && len(status.RecallOld) >= 2
	status.CanRestore = char.JobMemory.IsPersistent() && !char.OverLevel && status.RecallItem != temporaryRecallItemID
	status.CanRecallFuture = char.JobMemory == nil && len(status.FutureMemories) > 0
	return status, nil
}

// armorEquipped reports whether armor-29, which job-84 consumes, is worn.
func armorEquipped(equip coreequipment.Equipment, inv coreinventory.Inventory) bool {
	instID, ok := equip.Equipped(coreitem.SlotBody)
	if !ok {
		return false
	}
	inst, found := inv.Find(instID)
	return found && inst.DefinitionID == RequiredArmorItemID
}
