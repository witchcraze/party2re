package skill

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

func TestResourceRegistrationAndBoundaries(t *testing.T) {
	want := map[string][2]int{
		"gem_mp_heal_sky_1": {24, 146}, "gem_mp_heal_sky_2": {25, 191},
		"gem_drain_mp_sky": {27, 119}, "gem_debuff_mp": {97, 100},
		"job-50-entry-5": {0, 146},
	}
	if len(corebattle.ResourceEntries()) != len(want) {
		t.Fatal("entry coverage")
	}
	for _, entry := range corebattle.ResourceEntries() {
		t.Run(entry.ID, func(t *testing.T) {
			s, base := recoveryGemFixture(false)
			for i := range s.Actors {
				s.Actors[i].MaxMP = 1000
				s.Actors[i].Gear = &corebattle.BattleGearStats{}
				if s.Actors[i].ID == "enemy" {
					s.Actors[i].HP = 10000
					s.Actors[i].MaxMP = 100
				}
			}
			c := corebattle.DamageContext{EffectContext: base, GuaranteedHit: true}
			c.Defeat = nativeDefeatContext(c.TargetContext) // High-HP fixture cannot reach defeat.
			var d BattleDefinitions
			d.RegisterResources(&c)
			if len(d.Invocations.JobTables) != 0 {
				t.Fatal("partial table")
			}
			w, ok := want[entry.ID]
			if !ok || entry.SourceID != w[0] {
				t.Fatal(entry, w)
			}
			if entry.ID == "job-50-entry-5" && (entry.RequiredSP != 110 || entry.MPCost != 50) {
				t.Fatal(entry)
			}
			f := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{"self"}}
			before := append([]corebattle.LifetimeActor(nil), s.Actors...)
			ops, err := d.InvocationAction(&s, &f, []string{entry.ID}, noArithmeticDraws{t})
			if err != nil || !reflect.DeepEqual(before, s.Actors) {
				t.Fatal(err, s)
			}
			if err := s.ApplyInvocations(&f, d.Invocations, ops, recoveryGemRNG{}); err != nil {
				t.Fatal(err)
			}
			if s.Actors[0].MP != w[1] || s.Actors[0].HP != 100 {
				t.Fatal(entry, s.Actors)
			}
		})
	}
}

func TestResourceToolsRestoreOnlyMP(t *testing.T) {
	for _, tc := range []struct {
		id   string
		want int
	}{{"tool-11", 37}, {"tool-12", 91}, {"tool-13", 900}, {"tool-101", 46}} {
		s, c, d := ordinaryToolFixture()
		s.Actors[0].MP, s.Actors[0].MaxMP = 0, 1000
		hp := s.Actors[0].HP
		executeOrdinaryTool(t, &s, c, d, tc.id, []string{"self"}, 0)
		if s.Actors[0].MP != tc.want || s.Actors[0].HP != hp {
			t.Fatal(tc, s.Actors)
		}
	}
}

func TestResourceRandomWrapperRestoresDecreaseRetainsIncrease(t *testing.T) {
	for _, tc := range []struct{ mp, want int }{{80, 80}, {0, 55}} {
		s, base := recoveryGemFixture(false)
		s.Fields.Default = "sanctuary"
		s.Actors[0].MP, s.Actors[0].MaxMP = tc.mp, 100
		s.Actors[0].Jobs.JobID = "job-50"
		base.Custom = false
		c := corebattle.DamageContext{EffectContext: base}
		var d BattleDefinitions
		d.RegisterResources(&c)
		// Only the invocation boundary is under test; production job50 assembly
		// requires its complete table from the table owner.
		entry := corebattle.ResourceEntries()[4].CallbackEntry
		d.Invocations.JobTables = map[int]corebattle.CallbackTable{50: {Variants: [][]corebattle.CallbackEntry{{entry}}}}
		f := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{"self"}}
		if err := s.ApplyInvocations(&f, d.Invocations, []corebattle.CallbackInvocation{{Kind: "tool-84"}}, recoveryGemRNG{}); err != nil || s.Actors[0].MP != tc.want {
			t.Fatal(err, s.Actors)
		}
	}
}

func TestResourceRejectsUnsupportedClosureBeforeEffects(t *testing.T) {
	s, base := recoveryGemFixture(false)
	c := corebattle.DamageContext{EffectContext: base}
	var d BattleDefinitions
	d.RegisterResources(&c)
	f := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{"ally"}}
	before, _ := json.Marshal(s)
	for _, ids := range [][]string{{"gem_mp_heal_sky_1", "missing"}} {
		_, err := d.InvocationAction(&s, &f, ids, noArithmeticDraws{t})
		if !errors.Is(err, corebattle.ErrInternal) {
			t.Fatal(err)
		}
		after, _ := json.Marshal(s)
		if string(before) != string(after) {
			t.Fatal("admission mutated state")
		}
	}
}
