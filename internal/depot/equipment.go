package depot

import (
	"context"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
)

type EquipmentRepository interface {
	FindByCharacterIDForUpdate(ctx context.Context, characterID string) (coreequipment.Equipment, error)
	Save(ctx context.Context, value coreequipment.Equipment) error
}

func WithEquipmentRepository(repo EquipmentRepository) Option {
	return func(s *Service) { s.equipment = repo }
}

// Called after character/inventory locks and before Depot locks or inventory deletion.
func (s *Service) detachEquipment(ctx context.Context, char *corecharacter.Character, instanceID string) (bool, error) {
	eq, err := s.equipment.FindByCharacterIDForUpdate(ctx, char.ID)
	if err != nil {
		return false, err
	}
	changed, err := eq.Detach(char, instanceID)
	if err != nil || !changed {
		return false, err
	}
	if err := s.equipment.Save(ctx, eq); err != nil {
		return false, err
	}
	return true, nil
}
