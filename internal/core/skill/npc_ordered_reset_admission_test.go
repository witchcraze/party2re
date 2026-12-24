package skill

import (
	"errors"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

func TestNPCOrderedRegistrationAndDescendants(t *testing.T) {
	s, c, d := npcOrderedFixture()
	f := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{"enemy"}, Damage: c, Defeat: c.Defeat}
	if len(d.Invocations.Entries) != 4 || len(d.Invocations.JobTables[403].Variants[0]) != 4 {
		t.Fatal(d)
	}
	if _, err := (BattleDefinitions{}).InvocationAction(&s, &f, []string{"npc-job-403-position-0"}, noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
		t.Fatal(err)
	}
	for _, id := range []string{"npc-job-403-position-4", "item-110", "gem-101", "gem-102"} {
		if _, err := d.InvocationAction(&s, &f, []string{id}, noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
			t.Fatal(id, err)
		}
	}
	d.Invocations.Entries["current-job"] = corebattle.CallbackDefinition{Invocation: corebattle.CallbackInvocation{Kind: "tool-84"}}
	if _, err := d.InvocationAction(&s, &f, []string{"current-job"}, noArithmeticDraws{t}); err != nil {
		t.Fatal(err)
	}
	c.Defeat, f.Defeat = nil, nil
	if err := s.ApplyInvocations(&f, d.Invocations, []corebattle.CallbackInvocation{{Kind: "entry", EntryID: "npc-job-403-position-1"}, {Kind: "entry", EntryID: "missing"}}, noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrUnsupportedEffect) || s.Actors[0].Defense != 80 || s.Actors[0].Temporary != "" {
		t.Fatal(err, s)
	}
	d.Invocations.Entries["opaque"] = corebattle.CallbackDefinition{
		Validate: func(*corebattle.LifetimeState, *corebattle.CallbackContext) error { return nil },
		Execute:  func(*corebattle.LifetimeState, *corebattle.CallbackContext, random.Generator) error { return nil },
	}
	assertAtomicAfterUnknown(t, &s, &f, d, "opaque", "npc-job-403-position-0")
}

func TestNPCOrderedNoEnemyAndDeadCaster(t *testing.T) {
	for pos := range 4 {
		s, c, d := npcOrderedFixture()
		s.Actors[1].TeamID = "party"
		c.PartyIDs = append(c.PartyIDs, "enemy")
		c.EnemyIDs = nil
		if pos != 3 {
			c.Defeat = nil
		}
		executeNPCOrdered(t, &s, c, d, pos, nil)
		if c.DamageCalls != 0 || s.Actors[0].MP != 80 || s.Actors[1].HP != 1000 {
			t.Fatal(pos, s, c)
		}
	}
	for _, pos := range []int{0, 2} {
		s, c, d := npcOrderedFixture()
		s.Actors[0].HP, s.Actors[0].Tension = 0, 5
		c.Defeat = nil
		executeNPCOrdered(t, &s, c, d, pos, []string{"enemy"})
		if c.DamageCalls != 0 || pos == 2 && s.Actors[0].Tension != 1 {
			t.Fatal(pos, s, c)
		}
	}
}
