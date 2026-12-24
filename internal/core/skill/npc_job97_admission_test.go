package skill

import (
	"errors"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

func TestNPC97WholePoolRegistrationAndNoEffect(t *testing.T) {
	s, c, d := npc97Fixture()
	f := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{"enemy"}, Damage: c, Defeat: c.Defeat}
	if len(d.Invocations.Entries) != 11 || len(d.Invocations.JobTables[97].Variants[0]) != 11 {
		t.Fatal(d)
	}
	for _, id := range []string{"npc-job-97-position-11", "item-110", "gem-101", "gem-102"} {
		if _, err := d.InvocationAction(&s, &f, []string{id}, noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
			t.Fatal(id, err)
		}
	}
	if _, err := (BattleDefinitions{}).InvocationAction(&s, &f, []string{"npc-job-97-position-0"}, noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
		t.Fatal(err)
	}
	d.Invocations.Entries["current-job"] = corebattle.CallbackDefinition{Invocation: corebattle.CallbackInvocation{Kind: "tool-84"}}
	if _, err := d.InvocationAction(&s, &f, []string{"current-job"}, noArithmeticDraws{t}); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyInvocations(&f, d.Invocations, []corebattle.CallbackInvocation{{Kind: "tool-84"}}, &npcJobRNG{t: t, draws: []float64{6.5 / 11}}); err != nil || s.Actors[0].Tension != 3 {
		t.Fatal(err, s)
	}
	s, c, d = npc97Fixture()
	c.Defeat = &corebattle.DefeatContext{}
	f = corebattle.CallbackContext{TargetContext: c.TargetContext, Damage: c, Defeat: c.Defeat}
	if err := s.ApplyInvocations(&f, d.Invocations, []corebattle.CallbackInvocation{{Kind: "entry", EntryID: "npc-job-97-position-6"}, {Kind: "entry", EntryID: "missing"}}, noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrUnsupportedEffect) || s.Actors[0].Temporary != "" || s.Actors[0].Tension != 1 {
		t.Fatal(err, s)
	}
	// Accepted no-target paths still execute count rolls and unconditional tails.
	for pos := range 11 {
		s, c, d := npc97Fixture()
		s.Actors[1].TeamID = "party"
		c.PartyIDs, c.EnemyIDs = append(c.PartyIDs, "enemy"), nil
		if pos != 2 {
			c.Defeat = nil
		}
		var draws []float64
		if pos == 0 || pos == 1 {
			draws = []float64{0}
		}
		executeNPC97(t, &s, c, d, pos, nil, draws...)
		if c.DamageCalls != 0 || s.Actors[1].HP != 1000 {
			t.Fatal(pos, s.Actors, c)
		}
	}
}
