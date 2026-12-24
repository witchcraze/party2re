package skill

import (
	"errors"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

func TestNPC98RegistrationWholePoolAndUnsupportedDescendants(t *testing.T) {
	s, c, d := npc98Fixture()
	f := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{"enemy"}, Damage: c, Defeat: c.Defeat}
	if len(d.Invocations.Entries) != 11 || len(d.Invocations.JobTables[98].Variants[0]) != 11 {
		t.Fatal(d)
	}
	if _, err := (BattleDefinitions{}).InvocationAction(&s, &f, []string{"npc-job-98-position-0"}, noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
		t.Fatal(err)
	}
	for _, id := range []string{"npc-job-98-position-11", "item-110", "gem-101", "gem-102"} {
		if _, err := d.InvocationAction(&s, &f, []string{id}, noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
			t.Fatal(id, err)
		}
	}
	d.Invocations.Entries["current-job"] = corebattle.CallbackDefinition{Invocation: corebattle.CallbackInvocation{Kind: "tool-84"}}
	if _, err := d.InvocationAction(&s, &f, []string{"current-job"}, noArithmeticDraws{t}); err != nil {
		t.Fatal(err)
	}
	// Either duplicate position is directly addressable by a naked invocation;
	// ordinary NPC name-to-last-binding remains the selector owner's contract.
	for _, pos := range []int{0, 5} {
		s, c, d := npc98Fixture()
		f := corebattle.CallbackContext{TargetContext: c.TargetContext, Damage: c, Defeat: c.Defeat}
		if err := s.ApplyInvocations(&f, d.Invocations, []corebattle.CallbackInvocation{{Kind: "tool-84"}}, &npcJobRNG{t: t, draws: []float64{(float64(pos) + .5) / 11, 0}}); err != nil || s.Actors[1].HP != 1 || s.Actors[0].MP != 80 {
			t.Fatal(err, s)
		}
	}
	c.Defeat = &corebattle.DefeatContext{}
	f.Defeat = c.Defeat
	if err := s.ApplyInvocations(&f, d.Invocations, []corebattle.CallbackInvocation{{Kind: "entry", EntryID: "npc-job-98-position-4"}, {Kind: "entry", EntryID: "missing"}}, noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrUnsupportedEffect) || s.Actors[0].Tension != 1 || s.Actors[0].Temporary != "" {
		t.Fatal(err, s)
	}
	d.Invocations.Entries["opaque"] = corebattle.CallbackDefinition{
		Validate: func(*corebattle.LifetimeState, *corebattle.CallbackContext) error { return nil },
		Execute:  func(*corebattle.LifetimeState, *corebattle.CallbackContext, random.Generator) error { return nil },
	}
	assertAtomicAfterUnknown(t, &s, &f, d, "opaque", "npc-job-98-position-0")
}

func TestNPC98NoEnemiesAndDamageNullification(t *testing.T) {
	for pos := range 11 {
		s, c, d := npc98Fixture()
		s.Actors[1].TeamID = "party"
		c.PartyIDs, c.EnemyIDs = append(c.PartyIDs, "enemy"), nil
		if pos != 1 {
			c.Defeat = nil
		}
		var draws []float64
		switch pos {
		case 6:
			draws = []float64{0, 0, 0}
		case 9:
			draws = []float64{0}
		}
		executeNPC98(t, &s, c, d, pos, nil, draws...)
		wantHP := 1000
		if pos == 6 {
			wantHP = 999 // Healing retains its MaxHP clamp even above MaxHP.
		}
		if c.DamageCalls != 0 || s.Actors[1].HP != wantHP {
			t.Fatal(pos, s, c)
		}
	}
	// Magic nullification is accepted without a defeat port, while healing
	// still executes; accepted no-effect differs from whole-entry rejection.
	for _, pos := range []int{6, 9, 10} {
		s, c, d := npc98Fixture()
		s.Actors[1].Temporary, c.Defeat = corebattle.TemporaryNullMagic, nil
		draws := []float64(nil)
		if pos == 6 {
			draws = []float64{0, 0}
		} else if pos == 9 {
			draws = []float64{0, 0, 0, 0, 0}
		}
		executeNPC98(t, &s, c, d, pos, nil, draws...)
		if c.DamageCalls != 0 || s.Actors[1].HP != 1000 {
			t.Fatal(pos, s, c)
		}
	}
}
