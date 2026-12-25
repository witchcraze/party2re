package plantation

import (
	"testing"
	"time"
)

// WithNow configures custom clock for testing.
func WithNow(now func() time.Time) Option {
	return func(s *Service) {
		s.now = now
	}
}

// WithRNG configures custom random generator for testing.
func WithRNG(rng RNG) Option {
	return func(s *Service) {
		s.rng = rng
	}
}

// UseCatalog replaces the seed and fertilizer catalogs until the test ends.
func UseCatalog(t *testing.T, seeds []Seed, ferts []Fertilizer) {
	oldSeeds, oldFerts := defaultSeeds, selectableFertilizers
	defaultSeeds, selectableFertilizers = seeds, ferts
	t.Cleanup(func() { defaultSeeds, selectableFertilizers = oldSeeds, oldFerts })
}
