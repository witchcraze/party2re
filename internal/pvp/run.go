package pvp

import (
	"errors"

	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/stagedata"
)

// runKind namespaces PvP run identities on the shared run host.
const runKind = "pvp"

var (
	ErrMatchFinished = errors.New("the prize has been paid; leave the room to disband")
	ErrRoundLimit    = errors.New("the match ended undecided at the round limit; leave the room to disband")
	ErrNotDecided    = errors.New("more than one team is still standing")
)

// UnsetColorsError names, in room order, the members the first かいし found
// without a color (vs_player.cgi:78–87).
type UnsetColorsError struct{ Names []string }

func (e UnsetColorsError) Error() string { return ErrTeamsNotConfigured.Error() }
func (UnsetColorsError) Unwrap() error   { return ErrTeamsNotConfigured }

// RoundLimitError carries the round a later かいし found past the limit (vs_player.cgi:100–103).
type RoundLimitError struct{ Round int }

func (e RoundLimitError) Error() string { return ErrRoundLimit.Error() }
func (RoundLimitError) Unwrap() error   { return ErrRoundLimit }

// Run is the PvP room library's snapshot: legacy $win, bet.cgi and win.cgi.
type Run struct {
	runhost.State
	TargetWins int `json:"target_wins"`
	// Pool is the bet escrow handed off from the lobby; Paid is give_bet's
	// emptied bet.cgi.
	Pool int  `json:"pool"`
	Paid bool `json:"paid"`
	// Wins counts round wins per team color.
	Wins map[string]int `json:"wins"`
}

// MatchObservation contains the public match facts.
type MatchObservation struct {
	State      runhost.MatchState // empty before round 1
	Winner     string             // the color that won the round or the match, if one has
	Name       string
	TargetWins int
	Wins       map[string]int
	Background string // asset ID
}

func (r *Run) Host() *runhost.State { return &r.State }

type RunConfig struct {
	runhost.Common
	Store runhost.Store[Run]
	// Lobby is the round-0 room whose first かいし hands the match to the host.
	Lobby  *Service
	Prizes PrizeRemitter
}

// RunService runs PvP rounds on the shared run host: the host owns commands,
// their combat executor, receipts, exit and cleanup; matchRoom supplies the
// vs_player rules. EnterParty with the lobby room ID is the first かいし.
type RunService struct {
	*runhost.Service[Run, *Run]
	cfg RunConfig
}

func NewRunService(cfg RunConfig) (*RunService, error) {
	if cfg.Lobby == nil || cfg.Prizes == nil {
		return nil, runhost.ErrMissingDependency
	}
	if cfg.RNG == nil {
		cfg.RNG = random.Default()
	}
	s := &RunService{cfg: cfg}
	room := matchRoom{s: s}
	host, err := runhost.NewService[Run](runhost.Config[Run]{
		Common:     cfg.Common,
		Kind:       runKind,
		MaxMembers: MaxMembers,
		Store:      cfg.Store,
		Lobby:      matchLobby{s: s},
		Room:       room,
		CombatRoom: room,
		ObserveRoom: func(r *Run, _ string) any {
			state, winner := r.MatchStanding(r.Paid, r.Wins, r.TargetWins)
			return MatchObservation{State: state, Winner: winner, Name: r.Admission.Name, TargetWins: r.TargetWins, Wins: r.Wins, Background: stagedata.Background(r.Admission.StageID, "")}
		},
	})
	if err != nil {
		return nil, err
	}
	s.Service = host
	return s, nil
}
