package pvp

import (
	"context"
	"slices"

	"github.com/witchcraze/party2re/internal/runhost"
)

// matchRoom is the PvP room library (vs_player.cgi) the run host consults
// inside its command transaction.
type matchRoom struct {
	runhost.TeamRoom[Run]
	s *RunService
}

// Open adopts the lobby room committed under the handoff lock: target wins,
// bet escrow and team colors. Then it runs the leader's first かいし.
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
	return nil, room.s.OpenTeamMatch(ctx, &r.State)
}

func (room matchRoom) Act(ctx context.Context, r *Run, cmd runhost.Command) (runhost.Effects, error) {
	return room.s.TeamKaishi(ctx, &r.State, cmd.ActorID, runhost.TeamMatch{
		Paid: r.Paid, Wins: r.Wins, TargetWins: r.TargetWins,
		Finished: ErrMatchFinished, Undecided: ErrNotDecided,
		RoundLimit: func(round int) error { return RoundLimitError{Round: round} },
		Name:       TeamColorName,
		MatchWin:   func(color string) runhost.Effects { return room.s.giveBet(r, color) },
	})
}

// Exit is nigeru's PvP part. The bet stays in the pool: only a lobby departure
// before round 1 refunds it (_battle.cgi:1229–1233).
func (room matchRoom) Exit(r *Run, actor string) (runhost.Earnings, int, error) {
	return r.DefaultExit(actor, room.s.cfg.RNG)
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
