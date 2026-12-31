package adventure

import (
	"math"
	"testing"

	"github.com/witchcraze/party2re/internal/runhost"
)

func TestTryAggregateEarnings(t *testing.T) {
	e, err := runhost.AddEarnings(runhost.Earnings{EXP: 1, Gold: 3}, runhost.Earnings{EXP: 1, Gold: 2, Crystals: 1})
	if err != nil {
		t.Fatal(err)
	}
	e, err = scaleTryEarnings(e)
	if err != nil || e != (runhost.Earnings{EXP: 3, Gold: 7, Crystals: 1}) {
		t.Fatal(e, err)
	}
	if _, err := scaleTryEarnings(runhost.Earnings{Gold: math.MaxInt}); err == nil {
		t.Fatal("overflow accepted")
	}
	if _, err := runhost.AddEarnings(runhost.Earnings{}, runhost.Earnings{Gold: -1}); err == nil {
		t.Fatal("negative earnings accepted")
	}
}

// Playing together pays 10% more for each member beyond the first, up to 30%; the original had no such bonus.
func TestCooperativeEarnings(t *testing.T) {
	for _, tc := range []struct{ size, base, want int }{
		{0, 100, 100}, {1, 100, 100}, {2, 100, 110}, {3, 100, 120}, {4, 100, 130},
		{5, 100, 130}, // the bonus stops at 30%
		{2, 15, 16},   // 16.5 rounds down
	} {
		got, err := scaleCooperativeEarnings(runhost.Earnings{EXP: tc.base, Gold: tc.base, Crystals: 1}, tc.size)
		if err != nil || got != (runhost.Earnings{EXP: tc.want, Gold: tc.want, Crystals: 1}) {
			t.Errorf("%d members earn %+v from %d, %v; want %d EXP and gold", tc.size, got, tc.base, err, tc.want)
		}
	}
}
