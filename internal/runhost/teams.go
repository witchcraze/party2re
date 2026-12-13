package runhost

import (
	"context"
	"slices"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

// KaishiLabel is a team room's かいし as discovery lists it.
const KaishiLabel = "かいし"

// InRoom is legacy @members: the actors still in the room's roster arrays.
func (r *State) InRoom() []corebattle.LifetimeActor {
	return slices.DeleteFunc(slices.Clone(r.Battle.Actors), func(a corebattle.LifetimeActor) bool { return a.Banished || a.RosterDetached })
}

// LivingTeams lists, in room order, the colors with a living member in the
// room: the survivors a team room's later かいし judges.
func (r *State) LivingTeams() []string {
	var colors []string
	for _, a := range r.InRoom() {
		if a.HP > 0 && !slices.Contains(colors, a.TeamID) {
			colors = append(colors, a.TeamID)
		}
	}
	return colors
}

// StartTeamRound is a team room's round start at かいし (vs_player.cgi:165–182,
// vs_guild.cgi:135–152): reset every status, clear the field, group the room
// by color in a random color order and restore HP but not MP. The waits it
// gives other members only drive their countdown display, never the action gate.
func (s *Service[R, P]) StartTeamRound(ctx context.Context, r *State, actor string) error {
	requester, err := s.cfg.Characters.FindByID(ctx, actor)
	if err != nil {
		return err
	}
	return s.startTeamRound(r, requester)
}

// OpenTeamMatch is the leader's first かいし, run when the round-0 lobby is
// handed off: it is the leader's action (_battle.cgi:1176), starts round 1 and
// writes the rows a later かいし writes through Command (party.cgi:20–27).
func (s *Service[R, P]) OpenTeamMatch(ctx context.Context, r *State) error {
	leader, err := s.cfg.Characters.FindByID(ctx, r.Admission.ActorID)
	if err != nil {
		return err
	}
	now := s.cfg.Clock.Now()
	r.LastActions[leader.ID] = now
	if err := s.startTeamRound(r, leader); err != nil {
		return err
	}
	r.logCommand(s.logLimit(), now, leader, &LoggedOperation{First: LoggedStep{Name: KaishiLabel}}, Effects{Round: &RoundResult{Started: r.Round}}, nil, false)
	return nil
}

func (s *Service[R, P]) startTeamRound(r *State, requester corecharacter.Character) error {
	reset, err := r.ResetContext(requester.ID, &requester.Level)
	if err != nil {
		return err
	}
	if err := battle.ResetAll(&r.Battle, &reset, s.cfg.RNG); err != nil {
		return err
	}
	r.Battle.Fields.ResetFloor()
	shuffleTeams(r, s.cfg.RNG.Intn)
	for i := range r.Battle.Actors {
		r.Battle.Actors[i].HP = r.Battle.Actors[i].MaxHP
	}
	r.Round++
	return nil
}

// shuffleTeams orders the room by color, the colors drawn in random order (_battle.cgi:1433–1457).
func shuffleTeams(r *State, intn func(int) int) {
	var colors []string
	for _, a := range r.Battle.Actors {
		if !slices.Contains(colors, a.TeamID) {
			colors = append(colors, a.TeamID)
		}
	}
	rank := map[string]int{}
	for i := 0; len(colors) > 0; i++ {
		k := intn(len(colors))
		rank[colors[k]] = i
		colors = slices.Delete(colors, k, k+1)
	}
	slices.SortStableFunc(r.Battle.Actors, func(a, b corebattle.LifetimeActor) int { return rank[a.TeamID] - rank[b.TeamID] })
	slices.SortStableFunc(r.Roster, func(a, b string) int { return rank[r.Actor(a).TeamID] - rank[r.Actor(b).TeamID] })
}
