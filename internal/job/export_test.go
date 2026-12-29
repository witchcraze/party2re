package job

import (
	"context"
	"errors"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

var errStubs = errors.New("unexpected write on job stubs")

// WithStubs answers the dependencies a test does not exercise: characters hold
// nothing and records are dropped. Asset writes fail until the test supplies
// their repository.
func WithStubs(s *Service) {
	catalog, err := corejob.InitialCatalog()
	if err != nil {
		panic(err)
	}
	s.catalog, s.characters, s.inventories, s.equipment = catalog, stubCharacters{}, stubInventories{}, stubEquipment{}
	s.economy, s.futureMemories, s.guildPoints = txtest.UnusedRunner{}, stubFutureMemories{}, stubs{}
	s.news = func(context.Context, string, string) error { return nil }
	s.memories = func(context.Context, string, corecharacter.MemoryKind, string) error { return nil }
	s.costume, s.jobTracker, s.jobPopularity, s.legend = stubs{}, stubs{}, stubs{}, stubs{}
}

type stubs struct{}

func (stubs) AddGuildPoints(context.Context, string, int) error     { return nil }
func (stubs) ResetCostume(context.Context, string) error            { return nil }
func (stubs) RecordJobChange(context.Context, string, string) error { return nil }
func (stubs) RecordLegend(context.Context, string, string) error    { return nil }
func (stubs) RecordJobPopularity(context.Context, string, corecharacter.Gender, int) error {
	return nil
}

type stubCharacters struct{}

func (stubCharacters) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	return corecharacter.Character{ID: id}, nil
}
func (stubCharacters) FindByIDForUpdate(_ context.Context, id string) (corecharacter.Character, error) {
	return corecharacter.Character{ID: id}, nil
}
func (stubCharacters) Update(context.Context, corecharacter.Character) error { return errStubs }

type stubInventories struct{}

func (stubInventories) FindByCharacterID(_ context.Context, id string) (coreinventory.Inventory, error) {
	return coreinventory.New(id)
}
func (stubInventories) FindByCharacterIDForUpdate(_ context.Context, id string) (coreinventory.Inventory, error) {
	return coreinventory.New(id)
}
func (stubInventories) Save(context.Context, coreinventory.Inventory) error { return errStubs }

type stubEquipment struct{}

func (stubEquipment) FindByCharacterID(_ context.Context, id string) (coreequipment.Equipment, error) {
	return coreequipment.New(id)
}
func (stubEquipment) FindByCharacterIDForUpdate(_ context.Context, id string) (coreequipment.Equipment, error) {
	return coreequipment.New(id)
}
func (stubEquipment) Save(context.Context, coreequipment.Equipment) error { return errStubs }

type stubFutureMemories struct{}

func (stubFutureMemories) FindByCharacterID(context.Context, string) ([]corecharacter.FutureMemory, error) {
	return nil, nil
}
func (stubFutureMemories) Save(context.Context, corecharacter.FutureMemory) error { return errStubs }
func (stubFutureMemories) Delete(context.Context, string, string) error           { return errStubs }

type LegendInductorFunc func(ctx context.Context, category, characterID string) error

func (f LegendInductorFunc) RecordLegend(ctx context.Context, category, characterID string) error {
	return f(ctx, category, characterID)
}

func WithJobChangeTracker(tracker JobChangeTracker) Option {
	return func(s *Service) {
		s.jobTracker = tracker
	}
}

// WithJobPopularityTracker sets the job popularity tracker (job_ranking.cgi).
func WithJobPopularityTracker(tracker JobPopularityTracker) Option {
	return func(s *Service) {
		s.jobPopularity = tracker
	}
}

// WithCostumeResetter sets the costume rental resetter on job change (goods.cgi:28).
func WithCostumeResetter(c CostumeResetter) Option {
	return func(s *Service) {
		s.costume = c
	}
}

// WithLegendInductor sets the Hall of Fame legend inductor (legend.cgi).
func WithLegendInductor(inductor LegendInductor) Option {
	return func(s *Service) {
		s.legend = inductor
	}
}
