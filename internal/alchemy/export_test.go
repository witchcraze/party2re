package alchemy

import (
	"context"
	"time"

	"github.com/witchcraze/party2re/internal/core/random"
)

type LegendInductorFunc func(ctx context.Context, category, characterID string) error

func (f LegendInductorFunc) RecordLegend(ctx context.Context, category, characterID string) error {
	return f(ctx, category, characterID)
}

func WithNowFunc(fn func() time.Time) Option {
	return func(s *Service) {
		s.nowFunc = fn
	}
}

func WithRNG(rng random.Generator) Option {
	return func(s *Service) {
		s.rng = rng
	}
}

// withStubs answers the hook production registers after construction.
func withStubs(s *Service) {
	s.legend = LegendInductorFunc(func(context.Context, string, string) error { return nil })
}
