package job

import "context"

type LegendInductorFunc func(ctx context.Context, category, characterID string) error

func (f LegendInductorFunc) RecordLegend(ctx context.Context, category, characterID string) error {
	return f(ctx, category, characterID)
}

func WithJobChangeTracker(tracker JobChangeTracker) Option {
	return func(s *Service) {
		s.jobTracker = tracker
	}
}

// WithJobPopularityTracker sets the optional job popularity tracker (job_ranking.cgi).
func WithJobPopularityTracker(tracker JobPopularityTracker) Option {
	return func(s *Service) {
		s.jobPopularity = tracker
	}
}

func WithSkillProvider(provider SkillProvider) Option {
	return func(s *Service) {
		s.skills = provider
	}
}

// WithCostumeResetter sets the optional costume rental resetter on job change (goods.cgi:28).
func WithCostumeResetter(c CostumeResetter) Option {
	return func(s *Service) {
		s.costume = c
	}
}

// WithLegendInductor sets the optional Hall of Fame legend inductor (legend.cgi).
func WithLegendInductor(inductor LegendInductor) Option {
	return func(s *Service) {
		s.legend = inductor
	}
}
