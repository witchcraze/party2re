package skill

import (
	"errors"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

func TestNPC402NoEffectNeedsNoDefeatPort(t *testing.T) {
	for pos := range 6 {
		s, c, d := npc402Fixture()
		s.Actors[2].MP = 5
		// Complete empty-enemy contexts do not need a defeat/reset port.
		s.Actors[1].TeamID = "party"
		c.PartyIDs, c.EnemyIDs, c.Defeat = append(c.PartyIDs, "enemy"), nil, nil
		var draws []float64
		if pos == 2 {
			draws = []float64{0, 0}
		}
		executeNPC402(t, &s, c, d, pos, nil, draws...)
		if c.DamageCalls != 0 || s.Actors[1].HP != 1000 {
			t.Fatal(pos, s, c)
		}
	}
	// Three hits stay nonlethal here; an unreachable defeat port is unnecessary.
	s, c, d := npc402Fixture()
	c.Defeat = nil
	executeNPC402(t, &s, c, d, 0, []string{"enemy", "enemy", "enemy"}, 0, 0, 0)
	if s.Actors[1].HP != 703 {
		t.Fatal(s)
	}
}

func TestNPC402WholePoolRegistrationAndUnknownDescendants(t *testing.T) {
	s, c, d := npc402Fixture()
	f := corebattle.CallbackContext{TargetContext: c.TargetContext, Damage: c, Defeat: c.Defeat}
	if len(d.Invocations.Entries) != 6 {
		t.Fatal(d)
	}
	for _, id := range []string{"npc-job-402-position-6", "item-110", "gem-101", "gem-102"} {
		if _, err := d.InvocationAction(&s, &f, []string{id}, noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
			t.Fatal(id, err)
		}
	}
	if _, err := (BattleDefinitions{}).InvocationAction(&s, &f, []string{"npc-job-402-position-0"}, noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
		t.Fatal(err)
	}
	if err := s.ApplyInvocations(&f, d.Invocations, []corebattle.CallbackInvocation{{Kind: "entry", EntryID: "npc-job-402-position-1"}, {Kind: "entry", EntryID: "missing"}}, noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrUnsupportedEffect) || s.Actors[0].Attack != 100 {
		t.Fatal(err, s)
	}
	// Original current-job random invocation visits all six positions, including
	// SP100 entries when actor SP0: bare invocation does not inherit NPC gates.
	s.Actors[0].Jobs.SP = 0
	if err := s.ApplyInvocations(&f, d.Invocations, []corebattle.CallbackInvocation{{Kind: "tool-84"}}, &npcJobRNG{t: t, draws: []float64{5.5 / 6, 0, 0}}); err != nil || s.Actors[1].HP != 949 || s.Actors[1].CMPNeedCharge != 6 {
		t.Fatal(err, s)
	}
}
