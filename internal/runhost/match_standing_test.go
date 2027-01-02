package runhost

import (
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// The standing tells what かいし would do next (TeamKaishi), in its order of checks.
func TestMatchStanding(t *testing.T) {
	for name, tc := range map[string]struct {
		red, blue int // HP
		round     int
		paid      bool
		wins      map[string]int
		target    int
		want      MatchState
		winner    string
	}{
		"before round 1":                    {red: 1, blue: 1, target: 1},
		"both stand":                        {red: 1, blue: 1, round: 1, target: 1, want: MatchFighting},
		"one stands, for the match":         {red: 1, round: 1, target: 1, want: MatchWon, winner: "red"},
		"one stands, short of the target":   {blue: 1, round: 2, target: 2, wins: map[string]int{"red": 1}, want: MatchRoundWon, winner: "blue"},
		"one stands for the last win":       {red: 1, round: 2, target: 2, wins: map[string]int{"red": 1}, want: MatchWon, winner: "red"},
		"nobody stands":                     {round: 1, target: 1, want: MatchDrawn},
		"the last counted round":            {red: 1, round: 10, target: 1, want: MatchWon, winner: "red"},
		"a round that is never counted":     {red: 1, round: 11, target: 1, want: MatchLimit},
		"settled, whoever stands":           {red: 1, blue: 1, round: 3, paid: true, target: 2, wins: map[string]int{"red": 1, "blue": 2}, want: MatchFinished, winner: "blue"},
		"settled in the last counted round": {red: 1, round: 10, paid: true, target: 1, wins: map[string]int{"red": 1}, want: MatchFinished, winner: "red"},
	} {
		t.Run(name, func(t *testing.T) {
			r := &State{Round: tc.round, Battle: corebattle.LifetimeState{Actors: []corebattle.LifetimeActor{{ID: "a", TeamID: "red", HP: tc.red}, {ID: "b", TeamID: "blue", HP: tc.blue}}}}
			if state, winner := r.MatchStanding(tc.paid, tc.wins, tc.target); state != tc.want || winner != tc.winner {
				t.Fatalf("standing = %q, %q; want %q, %q", state, winner, tc.want, tc.winner)
			}
		})
	}
}
