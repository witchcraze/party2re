package http

import (
	"maps"
	"slices"

	"github.com/witchcraze/party2re/internal/runhost"
)

// MatchView is a PvP or GvG match header and tally.
type MatchView struct {
	RoomName   string      `json:"room_name"`
	TargetWins int         `json:"target_wins"`
	Wins       []MatchWins `json:"wins"`
	// State and Winner tell how the match stands; both are absent before round 1.
	State  runhost.MatchState `json:"state,omitempty"`
	Winner *MatchTeam         `json:"winner,omitempty"`
}

// MatchTeam names the team that won the round or the match.
type MatchTeam struct {
	TeamID string `json:"team_id"`
	Name   string `json:"name"`
}

// MatchWins is one team's counted wins; a team without one is omitted.
type MatchWins struct {
	TeamID string `json:"team_id"`
	Name   string `json:"name"`
	Wins   int    `json:"wins"`
}

func newMatchView(name string, targetWins int, wins map[string]int, state runhost.MatchState, winner string, team func(color string) string) *MatchView {
	view := &MatchView{RoomName: name, TargetWins: targetWins, Wins: []MatchWins{}, State: state}
	if winner != "" {
		view.Winner = &MatchTeam{TeamID: winner, Name: team(winner)}
	}
	for _, color := range slices.Sorted(maps.Keys(wins)) {
		view.Wins = append(view.Wins, MatchWins{TeamID: color, Name: team(color), Wins: wins[color]})
	}
	return view
}
