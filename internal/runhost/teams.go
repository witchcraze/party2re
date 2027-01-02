package runhost

import (
	"context"
	"slices"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

// Both match forms offer fewer wins than room creation accepts (quest.cgi:280–284,544).
const (
	MinTargetWins        = 1
	MaxOfferedTargetWins = 3
	MaxTargetWins        = 4
)

// KaishiLabel is a team room's かいし as discovery lists it.
const KaishiLabel = "かいし"

// InRoom is legacy @members: the actors still in the room's roster arrays.
func (r *State) InRoom() []corebattle.LifetimeActor {
	return slices.DeleteFunc(slices.Clone(r.Battle.Actors), func(a corebattle.LifetimeActor) bool { return a.Banished || a.RosterDetached })
}

// livingTeams lists, in room order, the colors with a living member in the
// room: the survivors a team room's later かいし judges.
func (r *State) livingTeams() []string {
	var colors []string
	for _, a := range r.InRoom() {
		if a.HP > 0 && !slices.Contains(colors, a.TeamID) {
			colors = append(colors, a.TeamID)
		}
	}
	return colors
}

// MatchState is how a match stands, as a later かいし would find it.
type MatchState string

const (
	MatchFighting MatchState = "fighting"  // several teams stand
	MatchRoundWon MatchState = "round_won" // one team stands; かいし counts it and starts the next round
	MatchWon      MatchState = "match_won" // one team stands for the target; かいし settles the match
	MatchDrawn    MatchState = "drawn"     // nobody stands; かいし starts the next round
	MatchFinished MatchState = "finished"  // settled; the room is only left
	MatchLimit    MatchState = "limit"     // past the last counted round; the room is only left
)

// maxCountedRound is checked before the tally, so round 11 is played but never counted.
const maxCountedRound = 10

// MatchStanding tells how the match stands and, where it has one, the color
// that won the round or the match; both are empty before round 1. It changes nothing.
func (r *State) MatchStanding(paid bool, wins map[string]int, target int) (MatchState, string) {
	if r.Round == 0 {
		return "", ""
	}
	if paid {
		for color, n := range wins {
			if n >= target {
				return MatchFinished, color
			}
		}
		return MatchFinished, ""
	}
	if r.Round > maxCountedRound {
		return MatchLimit, ""
	}
	switch alive := r.livingTeams(); {
	case len(alive) == 0:
		return MatchDrawn, ""
	case len(alive) > 1:
		return MatchFighting, ""
	case wins[alive[0]]+1 >= target:
		return MatchWon, alive[0]
	default:
		return MatchRoundWon, alive[0]
	}
}

// TeamMatch is a team room's match state and the mode's own rules for a later
// かいし. Wins is updated in place; the errors stay mode-owned.
type TeamMatch struct {
	Paid       bool
	Wins       map[string]int
	TargetWins int
	// Finished and Undecided are the mode's errors for a paid match and for
	// more than one standing team; RoundLimit is its error past round 10.
	Finished, Undecided error
	RoundLimit          func(round int) error
	// Name labels a color in the tally.
	Name func(color string) string
	// RoundWin is a won round's effect short of the target; nil for none.
	RoundWin func(color string) Effects
	// MatchWin pays the match to the color that reached the target.
	MatchWin func(color string) Effects
}

// TeamKaishi is a team room's later かいし (vs_player.cgi:94–183,
// vs_guild.cgi:60–152); it sets NPCComment ($npc_com) as both rooms do. Its
// checks run in legacy order; a fallen member may call it (_battle.cgi:659–662).
func (s *Service[R, P]) TeamKaishi(ctx context.Context, r *State, actor string, m TeamMatch) (Effects, error) {
	fx, err := s.teamKaishi(ctx, r, actor, m)
	fx.NPCComment = true
	return fx, err
}

func (s *Service[R, P]) teamKaishi(ctx context.Context, r *State, actor string, m TeamMatch) (Effects, error) {
	if m.Paid {
		return Effects{}, m.Finished
	}
	if r.Round > maxCountedRound {
		return Effects{}, m.RoundLimit(r.Round)
	}
	var fx Effects
	result := &RoundResult{Round: r.Round}
	switch alive := r.livingTeams(); len(alive) {
	case 0:
		result.Draw = true
	case 1:
		color := alive[0]
		m.Wins[color]++
		if m.Wins[color] >= m.TargetWins {
			return m.MatchWin(color), nil
		}
		result.Tally = Tally(m.Wins, m.Name)
		if m.RoundWin != nil {
			fx = m.RoundWin(color)
		}
	default:
		return Effects{}, m.Undecided
	}
	requester, err := s.cfg.Characters.FindByID(ctx, actor)
	if err != nil {
		return Effects{}, err
	}
	if err := s.startTeamRound(ctx, r, requester, &fx); err != nil {
		return Effects{}, err
	}
	result.Started = r.Round
	fx.Round = result
	return fx, nil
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
	if err := s.startTeamRound(ctx, r, leader, nil); err != nil {
		return err
	}
	r.logCommand(s.logLimit(), now, leader, &LoggedOperation{First: LoggedStep{Name: KaishiLabel}}, Effects{Round: &RoundResult{Started: r.Round}}, nil, false)
	return nil
}

// startTeamRound is a team room's round start at かいし (vs_player.cgi:165–182,
// vs_guild.cgi:135–152): reset every status, clear the field, group the room
// by color in a random color order and restore HP but not MP. The waits it
// gives other members only drive their countdown display, never the action gate.
func (s *Service[R, P]) startTeamRound(ctx context.Context, r *State, requester corecharacter.Character, fx *Effects) error {
	reset, err := r.ResetContext(ctx, requester.ID, &requester.Level)
	if err != nil {
		return err
	}
	// A fallen caller dispatches かいし before player-turn setup. Bind the
	// team room's real reward hooks only for a reached round reset that can
	// cast; terminal payouts and unrelated starts need no battle setup.
	// The opening handoff admits only conscious players.
	if fx != nil && reset.Deaths == nil && len(reset.EnemyIDs) > 0 && slices.ContainsFunc(r.Battle.Actors, corebattle.LifetimeActor.HasFallenBracelet) {
		blessing, err := s.cfg.Blessings.GetActiveBlessing(ctx, requester.ID)
		if err != nil {
			return err
		}
		seals, err := battle.BuildWeaponSealTable(r.Actor(requester.ID).Participant, s.cfg.RNG)
		if err != nil {
			return err
		}
		reset.Seals = &seals
		rewards := defeatRewards(r, RoomCombat{Win: true}, requester, blessing, false, s.cfg.RNG, fx)
		reset.Deaths = newRunPorts(reset.TargetContext, &requester.Level, &seals, r.Battle.Fields.Current(), rewards, false, s.cfg.RNG).status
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

// TeamRoom holds the room hooks vs_player and vs_guild share. A team mode
// embeds it and supplies Open, Act and Exit.
type TeamRoom[R any] struct{}

// Prepare drops the season and mode a team lobby never sets.
func (TeamRoom[R]) Prepare(a *Admission) error {
	a.Season, a.Mode = "", ""
	return nil
}

// AdmitMember is a no-op: members passed the join checks in the lobby and
// the first かいし checks none again.
func (TeamRoom[R]) AdmitMember(context.Context, *R, string) error { return nil }

func (TeamRoom[R]) Actions() []string { return []string{"start"} }

func (TeamRoom[R]) Conditional(*R) bool { return false }

// Choices is add_battle_action's かいし, offered in every round
// (vs_player.cgi:40–41, vs_guild.cgi:31–39): the round-0 entries stay in the
// lobby, and a fallen member may still call かいし (_battle.cgi:654–662).
func (TeamRoom[R]) Choices(*R, string) []Choice {
	return []Choice{{Action: "start", Source: KaishiLabel, Fallen: true}}
}

// Responds is false: team rooms disable npc_turn (vs_player.cgi:219, vs_guild.cgi:238).
func (TeamRoom[R]) Responds(*R) bool { return false }

// Combat sets legacy $win, which every team room has.
func (TeamRoom[R]) Combat(context.Context, *R, string, *corebattle.EquipmentResetContext, bool) (RoomCombat, error) {
	return RoomCombat{Win: true}, nil
}
