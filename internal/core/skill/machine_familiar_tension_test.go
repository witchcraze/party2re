package skill

import (
	"errors"
	"reflect"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

func TestMachineFamiliarTensionFollowsTheHit(t *testing.T) {
	for _, mode := range []string{
		"nonlethal", "supplied-level", "maximum-survives", "reflected-living", "consumed", "one-hit", "miss", "shield-survives",
	} {
		t.Run(mode, func(t *testing.T) {
			s, c, d := machineFamiliarFixture()
			s.Actors[0].ItemDefinitionIDs = []string{"item-145"}
			s.Actors[1].HP, s.Actors[1].MaxHP = 10000, 10000
			c.RequesterLevel = nil
			wantHP, wantTension, wantCalls := 9802, 3.0, 2
			// The recursive145 call does not roll for another recursion.
			draws := []float64{0, 0}
			args := []string{"enemy", "tail"}
			switch mode {
			case "supplied-level":
				level := 99
				c.RequesterLevel = &level
			case "maximum-survives":
				s.Actors[1].HP, wantHP = 265, 67
			case "reflected-living":
				s.Actors[1].Temporary, wantHP = corebattle.TemporaryReflectAttack, 10000
			case "consumed":
				s.Actors[0].Tension, wantHP = 3, 9406
			case "one-hit":
				s.Actors[1].Temporary = corebattle.TemporaryOneHitDefense
				draws, wantHP, wantTension, wantCalls = nil, 10000, 1, 0
			case "miss":
				c.GuaranteedHit, s.Actors[0].Hit = false, 0
				draws, wantHP, wantTension, wantCalls = []float64{.9}, 10000, 1, 0
			case "shield-survives":
				s.Actors[1].ItemDefinitionIDs = []string{"item-162"}
				s.Actors[1].Defense, s.Actors[1].HP = 1000, 3
				draws, wantHP = []float64{0, 0, 0}, 2 // Shield forces indirect damage and the1–2 floor.
			}
			frame := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: args}
			ops, err := d.InvocationAction(&s, &frame, []string{"job-79-entry-4"}, noArithmeticDraws{t})
			if err != nil {
				t.Fatal(err)
			}
			rng := &damageGemDraws{t: t, draws: draws}
			if err := s.ApplyInvocations(&frame, d.Invocations, ops, rng); err != nil {
				t.Fatal(err)
			}
			if s.Actors[1].HP != wantHP || s.Actors[0].Tension != wantTension || c.TensionCalls != wantCalls ||
				c.DamageCalls != 1 || rng.used != len(draws) || s.Actors[0].MP != 80 || s.Actors[0].CMP != 90 ||
				!reflect.DeepEqual([]string(c.Arguments), []string{"tail"}) {
				t.Fatal(s, c, frame, rng.used)
			}
			if mode == "reflected-living" && s.Actors[0].HP != 302 {
				t.Fatal("damage did not use the returned target", s)
			}
		})
	}
	// Felling the target raises tension once more, which needs the requester's level.
	s, c, d := machineFamiliarFixture()
	s.Actors[0].ItemDefinitionIDs = []string{"item-145"}
	s.Actors[1].HP, c.RequesterLevel, c.Defeat = 1, nil, nativeDefeatContext(c.TargetContext)
	frame := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{"enemy"}}
	if err := rejectedAction(t, &s, &frame, d, "job-79-entry-4"); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
		t.Fatal(err, s, c)
	}
}
