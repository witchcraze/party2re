package eventplaza

import (
	"context"
	"errors"
	"time"

	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/depot"
)

// withStubs answers the dependencies a test does not exercise. A Depot delivery
// fails until the test supplies the repository.
func withStubs(s *Service) { s.depotRepo, s.helper, s.recorder = stubDepots{}, stubs{}, stubs{} }

type stubs struct{}

func (stubs) GetActiveHelperItemIDs(context.Context, time.Time) ([]string, error) { return nil, nil }
func (stubs) RecordHeldItems(context.Context, string, coreinventory.Inventory, ...map[string]string) ([]string, error) {
	return nil, nil
}

type stubDepots struct{}

func (stubDepots) FindByCharacterID(context.Context, string) (depot.Depot, error) {
	return depot.Depot{}, depot.ErrNotFound
}
func (stubDepots) FindByCharacterIDForUpdate(context.Context, string) (depot.Depot, error) {
	return depot.Depot{}, depot.ErrNotFound
}
func (stubDepots) Save(context.Context, depot.Depot) error {
	return errors.New("unexpected Depot write on eventplaza stubs")
}

func WithRNG(rng interface{ Intn(int) int }) Option {
	return func(s *Service) { s.rng = rng }
}

func WithClock(clock Clock) Option {
	return func(s *Service) {
		s.clock = clock
	}
}

func WithHelperProvider(helper HelperProvider) Option {
	return func(s *Service) {
		s.helper = helper
	}
}

func WithCollectionRecorder(recorder CollectionRecorder) Option {
	return func(s *Service) {
		s.recorder = recorder
	}
}
