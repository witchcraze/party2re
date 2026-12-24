package skill

import (
	"errors"
	"reflect"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

func TestNPCStatusRegistrationAndIndirectAdmission(t *testing.T) {
	s, c, d := npcStatusFixture()
	if len(d.Invocations.Entries) != 19 || len(d.Invocations.JobTables) != 6 {
		t.Fatal(d)
	}
	for _, job := range []int{88, 90, 91, 92, 93, 94} {
		if !reflect.DeepEqual(d.Invocations.JobTables[job].Variants[0], corebattle.JobEntries(job)) {
			t.Fatal(job)
		}
	}
	eligible := 0
	for _, entry := range corebattle.JobEntries(88) {
		if entry.RequiredSP <= 20 {
			eligible++
		}
	}
	if eligible != 2 {
		t.Fatal(eligible)
	}
	f := corebattle.CallbackContext{TargetContext: c.TargetContext, Damage: c, Defeat: c.Defeat}
	for _, id := range []string{"npc-job-88-position-4", "npc-job-89-position-0", "item-110", "tool-110", "gem-101", "gem-102", "job-88-entry-0"} {
		if _, err := d.InvocationAction(&s, &f, []string{id}, noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
			t.Fatal(id, err)
		}
	}
	if _, err := (BattleDefinitions{}).InvocationAction(&s, &f, []string{"npc-job-90-position-0"}, noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
		t.Fatal(err)
	}
	s.Actors[0].Jobs.JobID = "job-93"
	c.Defeat, f.Defeat = nil, nil
	d.Invocations.Entries["opaque"] = corebattle.CallbackDefinition{
		Validate: func(*corebattle.LifetimeState, *corebattle.CallbackContext) error { return nil },
		Execute:  func(*corebattle.LifetimeState, *corebattle.CallbackContext, random.Generator) error { return nil },
	}
	assertAtomicAfterUnknown(t, &s, &f, d, "opaque", "npc-job-94-position-1")
	if _, err := d.InvocationAction(&s, &f, []string{"npc-job-88-position-3", "missing"}, noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
		t.Fatal(err)
	}
}
