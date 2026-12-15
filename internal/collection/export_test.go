package collection

func WithLegendInductor(inductor LegendInductor) Option {
	return func(s *Service) {
		s.legend = inductor
	}
}

func WithTotalWeapons(n int) Option {
	return func(s *Service) {
		s.totalWeapons = n
	}
}

func WithTotalArmors(n int) Option {
	return func(s *Service) {
		s.totalArmors = n
	}
}
