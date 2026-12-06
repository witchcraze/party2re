package pvp

import (
	"context"
	"slices"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/runhost"
)

// matchRoom is the PvP room library (vs_player.cgi) the run host consults
// inside its command transaction.
type matchRoom struct{ s *RunService }

// Prepare drops the season and mode the vs_player lobby never sets.
func (matchRoom) Prepare(a *runhost.Admission) error {
	a.Season, a.Mode = "", ""
	return nil
}

// AdmitMember is a no-op: members passed the join checks in the lobby and
// the first かいし checks none again.
func (matchRoom) AdmitMember(context.Context, *Run, string) error { return nil }

// Open adopts the lobby room committed under the handoff lock: target wins,
// bet escrow and team colors. Then it starts round 1 as かいし does.
func (room matchRoom) Open(ctx context.Context, r *Run) (func(context.Context) error, error) {
	t, err := room.s.cfg.Lobby.transitions.FindTransition(ctx, r.Admission.PartyID)
	if err != nil {
		return nil, err
	}
	if t.Pending || t.Detail.Room.Status != StatusRecruiting || len(t.Detail.Members) != len(r.Roster) {
		return nil, ErrTransitionConflict
	}
	r.Teams, r.TargetWins, r.Pool, r.Wins = true, t.Detail.Room.TargetWins, t.Detail.Room.PrizePool, map[string]int{}
	// vs_player doubles created field durations (_battle.cgi:1615) and still
	// exercises named-field tails with npc_turn disabled (_battle.cgi:1718).
	r.Battle.Fields.DoubleTurns, r.Battle.Fields.ExerciseWithoutResponse = true, true
	for _, m := range t.Detail.Members {
		a := r.Actor(m.CharacterID)
		if a == nil {
			return nil, ErrTransitionConflict
		}
		a.TeamID = m.TeamColor
	}
	// The leader's first かいし is its action (_battle.cgi:1176).
	r.LastActions[r.Admission.ActorID] = room.s.cfg.Clock.Now()
	return nil, room.s.StartTeamRound(ctx, &r.State, r.Admission.ActorID)
}

func (matchRoom) Actions() []string { return []string{"start"} }

func (room matchRoom) Act(ctx context.Context, r *Run, cmd runhost.Command) (runhost.Effects, error) {
	return room.s.kaishi(ctx, r, cmd.ActorID)
}

// Exit is nigeru's PvP part. The bet stays in the pool: only a lobby departure
// before round 1 refunds it (_battle.cgi:1229–1233).
func (room matchRoom) Exit(r *Run, actor string) (runhost.Earnings, int, error) {
	return r.DefaultExit(actor, room.s.cfg.RNG)
}

// Record is a no-op: nigeru writes history only for quest types 1–3.
func (matchRoom) Record(context.Context, *Run, string, string) error { return nil }

func (matchRoom) Conditional(*Run) bool { return false }

// Choices is add_battle_action's かいし, offered in every round (vs_player.cgi:40–41);
// a fallen member may still call it (_battle.cgi:654–662).
func (matchRoom) Choices(*Run, string) []runhost.Choice {
	return []runhost.Choice{{Action: "start", Source: "かいし", Fallen: true}}
}

// Responds is false: vs_player disables npc_turn (vs_player.cgi:219).
func (matchRoom) Responds(*Run) bool { return false }

// Combat sets legacy $win, which every PvP room has.
func (matchRoom) Combat(context.Context, *Run, string, *corebattle.EquipmentResetContext, bool) (runhost.RoomCombat, error) {
	return runhost.RoomCombat{Win: true}, nil
}

// kaishi is a later かいし (vs_player.cgi:94–183). Its checks run in legacy
// order; a fallen member may call it (_battle.cgi:659–662).
func (s *RunService) kaishi(ctx context.Context, r *Run, actor string) (runhost.Effects, error) {
	if r.Paid {
		return runhost.Effects{}, ErrMatchFinished
	}
	// Checked before the tally, so round 11 is played but never counted.
	if r.Round > 10 {
		return runhost.Effects{}, RoundLimitError{Round: r.Round}
	}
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
		result.Tally = runhost.Tally(r.Wins, TeamColorName)
	default:
		return runhost.Effects{}, ErrNotDecided
	}
	if err := s.StartTeamRound(ctx, &r.State, actor); err != nil {
		return runhost.Effects{}, err
	}
	result.Started = r.Round
	return runhost.Effects{Round: result}, nil
}

// giveBet pays int(pool / n) to each roster member of the winning color
// (vs_player.cgi:186–216). n counts every room member of that color, so an
// allied summon dilutes the share without receiving one; the remainder is lost.
func (s *RunService) giveBet(r *Run, color string) runhost.Effects {
	var names, winners []string
	for _, a := range r.InRoom() {
		if a.TeamID != color {
			continue
		}
		names = append(names, a.Name)
		if slices.Contains(r.Roster, a.ID) {
			winners = append(winners, a.ID)
		}
	}
	share := r.Pool / max(len(names), 1)
	name := r.Admission.Name
	r.Pool, r.Paid = 0, true
	return runhost.Effects{Round: &runhost.RoundResult{Round: r.Round, Payout: &runhost.Payout{Names: names, Share: share}}, Settled: func(ctx context.Context) error {
		for _, id := range winners {
			if err := s.cfg.Prizes.HoldPrize(ctx, id, name, share); err != nil {
				return err
			}
		}
		return nil
	}}
}
