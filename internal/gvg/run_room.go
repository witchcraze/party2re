package gvg

import (
	"context"
	"encoding/json"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/runhost"
)

// matchRoom is the GvG room library (vs_guild.cgi) the run host consults
// inside its command transaction.
type matchRoom struct{ s *RunService }

// Prepare drops the season and mode the vs_guild lobby never sets.
func (matchRoom) Prepare(a *runhost.Admission) error {
	a.Season, a.Mode = "", ""
	return nil
}

// AdmitMember is a no-op: members passed the join checks in the lobby and
// the first かいし checks none again.
func (matchRoom) AdmitMember(context.Context, *Run, string) error { return nil }

// Open adopts the lobby facts frozen in the admission: target wins, pool,
// guild colors and guild.cgi. Then it starts round 1 as かいし does. Unlike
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
	// The leader's first かいし is its action (_battle.cgi:1176).
	r.LastActions[r.Admission.ActorID] = room.s.cfg.Clock.Now()
	return nil, room.s.StartTeamRound(ctx, &r.State, r.Admission.ActorID)
}

func (matchRoom) Actions() []string { return []string{"start"} }

func (room matchRoom) Act(ctx context.Context, r *Run, cmd runhost.Command) (runhost.Effects, error) {
	return room.s.kaishi(ctx, r, cmd.ActorID)
}

// Exit is nigeru's GvG part. The pool stays: only a lobby departure before
// round 1 subtracts from it (_battle.cgi:1236–1239).
func (room matchRoom) Exit(r *Run, actor string) (runhost.Earnings, int, error) {
	return r.DefaultExit(actor, room.s.cfg.RNG)
}

// Record is a no-op: nigeru writes history only for quest types 1–3.
func (matchRoom) Record(context.Context, *Run, string, string) error { return nil }

func (matchRoom) Conditional(*Run) bool { return false }

// Choices is add_battle_action's かいし (vs_guild.cgi:31–39): しらべる stays in
// the round-0 lobby, and a fallen member may still call かいし (_battle.cgi:654–662).
func (matchRoom) Choices(*Run, string) []runhost.Choice {
	return []runhost.Choice{{Action: "start", Source: "かいし", Fallen: true}}
}

// Responds is false: vs_guild disables npc_turn (vs_guild.cgi:238).
func (matchRoom) Responds(*Run) bool { return false }

// Combat sets legacy $win, which every GvG room has.
func (matchRoom) Combat(context.Context, *Run, string, *corebattle.EquipmentResetContext, bool) (runhost.RoomCombat, error) {
	return runhost.RoomCombat{Win: true}, nil
}

// kaishi is a later かいし (vs_guild.cgi:60–152). Its checks run in legacy
// order; a fallen member may call it (_battle.cgi:659–662).
func (s *RunService) kaishi(ctx context.Context, r *Run, actor string) (runhost.Effects, error) {
	if r.Paid {
		return runhost.Effects{}, ErrMatchFinished
	}
	// Checked before the tally, so round 11 is played but never counted.
	if r.Round > 10 {
		return runhost.Effects{}, RoundLimitError{Round: r.Round}
	}
	var effects runhost.Effects
	result := &runhost.RoundResult{Round: r.Round}
	alive := r.LivingTeams()
	switch len(alive) {
	case 0:
		result.Draw = true
	case 1:
		color := alive[0]
		r.Wins[color]++
		if r.Wins[color] >= r.TargetWins {
			return s.giveBet(r, color), nil
		}
		result.Tally = runhost.Tally(r.Wins, func(color string) string { return r.Guilds[color].Name })
		effects = s.award(map[string]int{r.Guilds[color].ID: RoundWinGP}, "")
	default:
		return runhost.Effects{}, ErrNotDecided
	}
	if err := s.StartTeamRound(ctx, &r.State, actor); err != nil {
		return runhost.Effects{}, err
	}
	result.Started = r.Round
	effects.Round = result
	return effects, nil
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
