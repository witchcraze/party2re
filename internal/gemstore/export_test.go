package gemstore

import "github.com/witchcraze/party2re/internal/core/random"

// WithRandomSource configures an explicit random source (useful for deterministic tests).
func WithRandomSource(r random.Source) Option {
	return func(s *Service) {
		s.randomSource = r
	}
}

// OrbPool returns an orb item's weighted candidate gem IDs.
func (c *Catalog) OrbPool(orbID string) []string { return c.orbPools[orbID] }
