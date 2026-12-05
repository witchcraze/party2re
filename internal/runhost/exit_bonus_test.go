package runhost_test

import (
	"math"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/runhost"
)

type exitStubRNG struct {
	value float64
	calls int
}

func (r *exitStubRNG) Intn(n int) int   { return int(r.Float64() * float64(n)) }
func (r *exitStubRNG) IntN(n int) int   { return r.Intn(n) }
func (r *exitStubRNG) Float64() float64 { r.calls++; return r.value }

func TestExitBonus(t *testing.T) {
	for _, tc := range []struct {
		item      string
		round     int
		draw      float64
		exp, gold int
	}{
		{"item-105", 0, .5, 0, 0}, {"item-105", 3, .5, 60, 0}, {"item-106", 0, .5, 0, 0},
		{"item-106", 3, .5, 0, 115}, {"item-106", 2, .999, 0, 153},
		{"item-106", 5, 0.0, 0, 0}, {"item-106", 5, 0.9999999, 0, 5*77 - 1},
		{"", 3, .5, 0, 0},
	} {
		exp, gold, err := runhost.ExitBonus(tc.item, tc.round, tc.draw)
		if err != nil || exp != tc.exp || gold != tc.gold {
			t.Fatalf("%+v got=%d/%d %v", tc, exp, gold, err)
		}
	}
	for _, item := range []string{"item-105", "item-106"} {
		if _, _, err := runhost.ExitBonus(item, math.MaxInt, .5); err == nil {
			t.Fatalf("%s MaxInt overflow expected error", item)
		}
	}
}

func TestStateDefaultExit(t *testing.T) {
	rng := &exitStubRNG{value: .5}
	s := runhost.State{
		Round: 3,
		Battle: corebattle.LifetimeState{Actors: []corebattle.LifetimeActor{
			{Participant: corebattle.Participant{ID: "a", ItemDefinitionIDs: []string{"item-105"}, Gear: &corebattle.BattleGearStats{AccessoryID: "item-105"}}},
			{Participant: corebattle.Participant{ID: "b", ItemDefinitionIDs: []string{"item-106"}, Gear: &corebattle.BattleGearStats{AccessoryID: "item-106"}}},
			{Participant: corebattle.Participant{ID: "c", Gear: &corebattle.BattleGearStats{AccessoryID: "item-106"}}},
		}},
	}
	if bonus, fatigue, err := s.DefaultExit("a", rng); err != nil || bonus.EXP != 60 || bonus.Gold != 0 || fatigue != 10 || rng.calls != 0 {
		t.Fatalf("item-105 got=%+v fatigue=%d draws=%d err=%v", bonus, fatigue, rng.calls, err)
	}
	if bonus, fatigue, err := s.DefaultExit("b", rng); err != nil || bonus.EXP != 0 || bonus.Gold != 115 || fatigue != 10 || rng.calls != 1 {
		t.Fatalf("item-106 got=%+v fatigue=%d draws=%d err=%v", bonus, fatigue, rng.calls, err)
	}
	if bonus, fatigue, err := s.DefaultExit("c", rng); err != nil || bonus.EXP != 0 || bonus.Gold != 0 || fatigue != 10 || rng.calls != 1 {
		t.Fatalf("unowned item-106 got=%+v fatigue=%d draws=%d err=%v", bonus, fatigue, rng.calls, err)
	}
}
