package gvg

import (
	"context"
	"errors"

	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/runhost"
)

// runKind namespaces GvG run identities on the shared run host.
const runKind = "gvg"

var (
	ErrMatchFinished = errors.New("the guild points have been paid; leave the room to disband")
	ErrRoundLimit    = errors.New("the match ended undecided at the round limit; leave the room to disband")
	ErrNotDecided    = errors.New("more than one guild is still standing")
)

// RoundLimitError carries the round a later かいし found past the limit (vs_guild.cgi:67–69).
type RoundLimitError struct{ Round int }

func (e RoundLimitError) Error() string { return ErrRoundLimit.Error() }
func (RoundLimitError) Unwrap() error   { return ErrRoundLimit }

// Run is the GvG room library's snapshot: legacy $win, bet.cgi, win.cgi and guild.cgi.
type Run struct {
	runhost.State
	TargetWins int `json:"target_wins"`
	// Pool is the bet.cgi counter copied from the lobby; Paid is give_bet's
	// emptied bet.cgi. It is no escrow: no guild paid into it.
	Pool int  `json:"pool"`
	Paid bool `json:"paid"`
	// Wins counts round wins per guild color.
	Wins map[string]int `json:"wins"`
	// Guilds is guild.cgi: each color's guild, the last joiner's winning.
	Guilds     map[string]MatchGuild `json:"guilds"`
	LastResult *MatchRoundResult     `json:"last_result,omitempty"`
}

type MatchGuild struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// MatchRoundResult is the room's last judged round. Winner is the surviving
// color; Champions name its room members when the round decided the match.
type MatchRoundResult struct {
	Round     int      `json:"round"`
	Draw      bool     `json:"draw,omitempty"`
	Winner    string   `json:"winner,omitempty"`
	Champions []string `json:"champions,omitempty"`
}

// MatchObservation contains the public match facts.
type MatchObservation struct {
	Name       string
	TargetWins int
	Wins       map[string]int
	Guilds     map[string]MatchGuild
	LastResult *MatchRoundResult
}

func (r *Run) Host() *runhost.State { return &r.State }

// GuildRewards writes vs_guild's guild effects in the run command's transaction.
type GuildRewards interface {
	// AwardGuilds adds points to each guild and, when medalGuildID is set, one
	// bronze medal with 5-for-1 promotion to that guild. A guild that no longer
	// exists is skipped (system.cgi:1099–1102, vs_guild.cgi:201).
	// Lock Order: guilds(7, ascending ID) -> gvg_standings(8).
	AwardGuilds(ctx context.Context, points map[string]int, medalGuildID string) error
}

type RunConfig struct {
	Store       runhost.Store[Run]
	Characters  runhost.Characters
	Inventories runhost.Inventories
	Builder     runhost.ActorBuilder
	Settler     runhost.Settler
	Jobs        job.DefinitionProvider
	// Lobby is the round-0 room whose first かいし hands the match to the host.
	// NewRunService binds its roster writers to the handoff boundary.
	Lobby       *Service
	Rewards     GuildRewards
	Blessings   runhost.Blessings
	Penalty     runhost.Penalty
	Clock       runhost.Clock
	RNG         random.Generator
	CheckEntry  func(context.Context, string) error
	ExitEffects func(context.Context, string) (*runhost.DeliveryOutcome, error)

	JobAssetRunner    economy.TransactionRunner
	JobAssetHelpers   func(context.Context) ([]int, error)
	JobAssetDepots    runhost.JobAssetDepots
	JobAssetEquipment depot.EquipmentRepository
}

// RunService runs GvG rounds on the shared run host: the host owns commands,
// their combat executor, receipts, exit and cleanup; matchRoom supplies the
// vs_guild rules. EnterParty with the lobby room ID is the first かいし.
type RunService struct {
	*runhost.Service[Run, *Run]
	cfg RunConfig
}

func NewRunService(cfg RunConfig) (*RunService, error) {
	if cfg.Characters == nil || cfg.Lobby == nil || cfg.Rewards == nil {
		return nil, runhost.ErrUnavailable
	}
	if cfg.RNG == nil {
		cfg.RNG = random.Default()
	}
	s := &RunService{cfg: cfg}
	room := matchRoom{s: s}
	host, err := runhost.NewService[Run](runhost.Config[Run]{
		Kind: runKind, MaxMembers: MaxMembers, Store: cfg.Store, Characters: cfg.Characters, Inventories: cfg.Inventories,
		Builder: cfg.Builder, Settler: cfg.Settler, Jobs: cfg.Jobs, Lobby: matchLobby{s: s}, Penalty: cfg.Penalty,
		Clock: cfg.Clock, RNG: cfg.RNG, CheckEntry: cfg.CheckEntry, ExitEffects: cfg.ExitEffects, Room: room, CombatRoom: room,
		ObserveRoom: func(r *Run, _ string) any {
			return MatchObservation{Name: r.Admission.Name, TargetWins: r.TargetWins, Wins: r.Wins, Guilds: r.Guilds, LastResult: r.LastResult}
		},
		Blessings: cfg.Blessings, JobAssetRunner: cfg.JobAssetRunner, JobAssetHelpers: cfg.JobAssetHelpers,
		JobAssetDepots: cfg.JobAssetDepots, JobAssetEquipment: cfg.JobAssetEquipment,
	})
	if err != nil {
		return nil, err
	}
	s.Service = host
	cfg.Lobby.handoff = host.WithWaitingLobby
	return s, nil
}
