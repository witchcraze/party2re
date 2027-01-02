package runhost

import (
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// What others did in between refuses a command only when it no longer means what its actor saw.
func TestStateAcceptsWhatStillHolds(t *testing.T) {
	// a, b and c act in turn on versions 5 to 7 of a room whose present floor began at 4.
	room := func() *State {
		r := &State{Version: 4, RoundVersion: 4, Battle: corebattle.LifetimeState{Actors: []corebattle.LifetimeActor{
			{ID: "a", TeamID: "allies", HP: 9}, {ID: "b", TeamID: "allies", HP: 9}, {ID: "c", TeamID: "allies"},
			{ID: "foe", TeamID: "enemies", HP: 9}, {ID: "fallen", TeamID: "enemies"},
		}}}
		for _, id := range []string{"a", "b", "c"} {
			r.commit(id, r.Round, r.StageID)
		}
		return r
	}
	for name, tc := range map[string]struct {
		cmd    Command
		change func(*State)
		want   bool
	}{
		"the present version":                        {cmd: Command{ActorID: "a", Version: 7, TargetID: "fallen"}, want: true},
		"others acted since":                         {cmd: Command{ActorID: "a", Version: 5, TargetID: "foe"}, want: true},
		"no target":                                  {cmd: Command{ActorID: "a", Version: 5}, want: true},
		"a fallen friend can still be raised":        {cmd: Command{ActorID: "a", Version: 5, TargetID: "c"}, want: true},
		"the opponent fell":                          {cmd: Command{ActorID: "a", Version: 5, TargetID: "fallen"}},
		"the second opponent fell":                   {cmd: Command{ActorID: "a", Version: 5, TargetID: "foe", SecondTargetID: "fallen"}},
		"the opponent an input names fell":           {cmd: Command{ActorID: "a", Version: 5, Input: "fallen"}},
		"no version, in a room's first round":        {cmd: Command{ActorID: "a"}, change: func(r *State) { r.RoundVersion, r.Acted = 0, nil }},
		"one's own action since, as when sent again": {cmd: Command{ActorID: "b", Version: 5}},
		"a version that does not exist yet":          {cmd: Command{ActorID: "a", Version: 8}},
		"the floor before":                           {cmd: Command{ActorID: "new", Version: 3}},
		"another climbed meanwhile":                  {cmd: Command{ActorID: "a", Version: 7}, change: func(r *State) { r.Round++; r.commit("b", 0, "") }},
		"another traveled to a stage meanwhile":      {cmd: Command{ActorID: "a", Version: 7}, change: func(r *State) { r.StageID = "stage-02"; r.commit("b", 0, "") }},
		"the room timed out":                         {cmd: Command{ActorID: "a", Version: 7}, change: func(r *State) { r.Version++; r.TimedOut = true }},
	} {
		t.Run(name, func(t *testing.T) {
			r := room()
			if tc.change != nil {
				tc.change(r)
			}
			if got := r.accepts(tc.cmd); got != tc.want {
				t.Fatalf("accepts(%+v) = %t, want %t", tc.cmd, got, tc.want)
			}
		})
	}
}
