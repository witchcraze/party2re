package lottery

func WithClock(c Clock) Option {
	return func(s *Service) { s.clock = c }
}

func EvaluateRaffleRoll(raffleType RaffleType, roll int, wday int, specialSubRoll ...int) RafflePrize {
	return evaluateRaffleRoll(nil, raffleType, roll, wday, specialSubRoll...)
}

func SpecialGrandPrizeCount() int {
	return len(specialGrandPrizeIDs)
}
