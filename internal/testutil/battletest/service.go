package battletest

import (
	"context"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/customskill"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/randomtest"
)

// WithStubs sets every dependency and hook but the character and inventory
// repositories, the transaction provider and the runner. Reads find nothing and
// recorders keep nothing. The depot and the monster tamer panic when called.
// Options passed after it replace them.
func WithStubs() battle.Option {
	return func(s *battle.Service) {
		battle.WithEquipmentRepository(bareHands{})(s)
		battle.WithDepotRepository(struct{ battle.DepotRepository }{})(s)
		battle.WithJobDefinitionProvider(testutil.Must(job.InitialCatalog()))(s)
		battle.WithJobHistoryRepository(nothing{})(s)
		battle.WithCustomSkillRepository(nothing{})(s)
		battle.WithAppearanceProvider(nothing{})(s)
		battle.WithUnsealClockWriter(nothing{})(s)
		battle.WithRandomSource(randomtest.NewDeterministic(1))(s)
		s.SetMonsterTamer(struct{ battle.MonsterTamer }{})
		s.SetMonsterDefeatRecorder(nothing{})
		s.SetBlessingProvider(nothing{})
		s.SetCollectionRecorder(nothing{})
	}
}

type bareHands struct{}

func (bareHands) FindByCharacterID(_ context.Context, id string) (coreequipment.Equipment, error) {
	return coreequipment.New(id)
}

func (bareHands) Save(context.Context, coreequipment.Equipment) error { return nil }

type nothing struct{}

func (nothing) FindByCharacterID(context.Context, string) (job.CharacterJob, error) {
	return job.CharacterJob{}, job.ErrCharacterJobNotFound
}

func (nothing) FindCustomSkill(context.Context, string) (*customskill.CustomSkill, error) {
	return nil, nil
}

func (nothing) GetActiveAppearance(context.Context, string) (string, error) { return "", nil }

func (nothing) SaveUnsealedAt(context.Context, time.Time) error { return nil }

func (nothing) RecordMonsterDefeat(context.Context, string, battle.DefeatedMonsterRecord) (added, completed bool, err error) {
	return false, false, nil
}

func (nothing) GetActiveBlessing(context.Context, string) (battle.Blessing, error) {
	return battle.BlessingNone, nil
}

func (nothing) RecordHeldItems(context.Context, string, coreinventory.Inventory, ...map[string]string) ([]string, error) {
	return nil, nil
}
