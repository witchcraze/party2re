package gvg

import (
	"context"
	"encoding/json"

	"github.com/witchcraze/party2re/internal/runhost"
)

// matchRoom is the GvG room library (vs_guild.cgi) the run host consults
// inside its command transaction.
type matchRoom struct {
	runhost.TeamRoom[Run]
	s *RunService
}

// Open adopts the lobby facts frozen in the admission: target wins, pool,
// guild colors and guild.cgi. Then it runs the leader's first かいし. Unlike
// vs_player, vs_guild neither doubles field durations nor exercises field
// tails without an NPC turn (_battle.cgi:1615,1718).
func (room matchRoom) Open(ctx context.Context, r *Run) (func(context.Context) error, error) {
	var facts lobbyFacts
	if err := json.Unmarshal(r.Admission.Lobby, &facts); err != nil {
		return nil, err
	}
	r.Teams, r.TargetWins, r.Pool, r.Wins, r.Guilds = true, facts.TargetWins, facts.Pool, map[string]int{}, facts.Guilds
	for i := range r.Battle.Actors {
		a := &r.Battle.Actors[i]
		color := facts.Colors[a.ID]
		if _, ok := facts.Guilds[color]; !ok {
			return nil, runhost.ErrConflict
		}
		a.TeamID = color
	}
	return nil, room.s.OpenTeamMatch(ctx, &r.State)
}

// Act is a later かいし; each round won short of the target earns the
// winning guild RoundWinGP.
func (room matchRoom) Act(ctx context.Context, r *Run, cmd runhost.Command) (runhost.Effects, error) {
	return room.s.TeamKaishi(ctx, &r.State, cmd.ActorID, runhost.TeamMatch{
		Paid: r.Paid, Wins: r.Wins, TargetWins: r.TargetWins,
		Finished: ErrMatchFinished, Undecided: ErrNotDecided,
		RoundLimit: func(round int) error { return RoundLimitError{Round: round} },
		Name:       func(color string) string { return r.Guilds[color].Name },
		RoundWin: func(color string) runhost.Effects {
			return room.s.award(map[string]int{r.Guilds[color].ID: RoundWinGP}, "")
		},
		MatchWin: func(color string) runhost.Effects { return room.s.giveBet(r, color) },
	})
}

// Exit is nigeru's GvG part. The pool stays: only a lobby departure before
// round 1 subtracts from it (_battle.cgi:1236–1239).
func (room matchRoom) Exit(r *Run, actor string) (runhost.Earnings, int, error) {
	return r.DefaultExit(actor, room.s.cfg.RNG)
}

// giveBet adds the whole pool, which can be negative, to the winning guild,
// 4 GP to the guild of every room member's color and one bronze medal to the
// winner (vs_guild.cgi:170–194). Room members include allied summons, which
// carry their summoner's color, so each earns its guild another 4 GP.
func (s *RunService) giveBet(r *Run, color string) runhost.Effects {
	winner := r.Guilds[color].ID
	points := map[string]int{winner: r.Pool}
	var names []string
	for _, a := range r.InRoom() {
		points[r.Guilds[a.TeamID].ID] += MatchParticipantGP
		if a.TeamID == color {
			names = append(names, a.Name)
		}
	}
	r.Pool, r.Paid = 0, true
	effects := s.award(points, winner)
	effects.Round = &runhost.RoundResult{Round: r.Round, Champions: &runhost.Champions{Names: names, Guild: r.Guilds[color].Name}}
	return effects
}

func (s *RunService) award(points map[string]int, medal string) runhost.Effects {
	return runhost.Effects{Settled: func(ctx context.Context) error {
		return s.cfg.Rewards.AwardGuilds(ctx, points, medal)
	}}
}
