package adventure

import (
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/runhost"
)

func scaleCooperativeEarnings(e runhost.Earnings, partySize int) (runhost.Earnings, error) {
	bonusPercent := min(3, max(0, partySize-1)) * 10
	if bonusPercent == 0 {
		return e, nil
	}
	exp, err := economy.SafeMultiply(e.EXP, 100+bonusPercent)
	if err != nil {
		return runhost.Earnings{}, err
	}
	gold, err := economy.SafeMultiply(e.Gold, 100+bonusPercent)
	if err != nil {
		return runhost.Earnings{}, err
	}
	e.EXP, e.Gold = exp/100, gold/100
	return e, nil
}

func scaleStage26RowEXP(exp, partySize int) (int, error) {
	bonus, err := economy.SafeMultiply(exp, partySize-1)
	if err != nil {
		return 0, err
	}
	return economy.SafeAdd(exp, bonus/10)
}

func scaleTryEarnings(e runhost.Earnings) (runhost.Earnings, error) {
	// int(total * 1.5), without floating-point rounding or intermediate overflow.
	return runhost.AddEarnings(e, runhost.Earnings{EXP: e.EXP / 2, Gold: e.Gold / 2, Crystals: e.Crystals / 2})
}
