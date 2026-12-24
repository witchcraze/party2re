package battle

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestNamedFieldSavedTailAndQueueMatchUninterrupted(t *testing.T) {
	for _, field := range []string{"burn", "grave", "library", "darkness"} {
		s, roster := rosterFixture()
		helper := addRosterHelper(t, &s, &roster, 64)
		c := NamedFieldContext{DamageContext: roster.DamageContext, Roster: &roster}
		s.Fields = LifetimeFields{Temporary: field, Turns: 1}
		tail := NamedFieldTail{Before: field, ResponseEnabled: true, Grave: s.SnapshotGrave()}
		s.actor(helper).HP, s.actor(helper).MP = 0, 1
		c.End.RecordDarkness(80)
		if field == "darkness" {
			c.End.ImmediateRiskCalls = 1
		}
		// Save only facts and pending typed work. Function-bearing contexts are
		// reconstructed by the consumer; the accepted action is never replayed.
		data, err := json.Marshal(struct {
			State  LifetimeState
			Target TargetContext
			Tail   NamedFieldTail
			End    EndProcessing
		}{s, c.TargetContext, tail, c.End})
		if err != nil {
			t.Fatal(err)
		}
		var loaded struct {
			State  LifetimeState
			Target TargetContext
			Tail   NamedFieldTail
			End    EndProcessing
		}
		if err := json.Unmarshal(data, &loaded); err != nil {
			t.Fatal(err)
		}
		lc := NamedFieldContext{DamageContext: DamageContext{EffectContext: EffectContext{TargetContext: loaded.Target}, End: loaded.End}, Roster: &roster}
		finish := func(state *LifetimeState, context *NamedFieldContext, tail NamedFieldTail) int {
			draws := []float64(nil)
			if field == "library" {
				draws = []float64{0, 0}
			}
			rng := &targetRNG{t: t, draws: draws}
			if err := state.ApplyNamedFieldTail(context, tail, rng); err != nil {
				t.Fatal(err)
			}
			state.Fields.FinishOperation(true, false)
			context.End.Flush(state.actor(context.ActorID))
			rng.done()
			return rng.used
		}
		first, second := finish(&s, &c, tail), finish(&loaded.State, &lc, loaded.Tail)
		if !reflect.DeepEqual(s, loaded.State) || first != second || s.Fields.Temporary != "" {
			t.Fatal(field, s, loaded.State, first, second)
		}
	}
}
