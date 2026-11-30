package dungeon

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/runhost"
)

// runKind namespaces Dungeon run identities on the shared run host.
const runKind = "dungeon"

var (
	ErrInvalidQuestName = errors.New("dungeon room name must be 1 to 50 characters without whitespace or prohibited characters")
	ErrLeaderOnly       = errors.New("only the leader can make the first advance")
	ErrAlreadyAdvanced  = errors.New("the party has already set out")
	ErrNotStarted       = errors.New("the leader must advance before the party can move")
)

// Run is the Dungeon room library's snapshot: the host state plus the saved
// quest header's map, position and flags (_battle.cgi:521). The stage is
// Admission.StageID; Round is the shared round, never reset by a floor change.
type Run struct {
	runhost.State
	// MapVariant is the 1-based floor the party stands on.
	MapVariant int `json:"map_variant"`
	PosX       int `json:"pos_x"`
	PosY       int `json:"pos_y"`
	// RoundLimit is the current floor's $max_round.
	RoundLimit     int             `json:"round_limit"`
	ConsumedEvents []string        `json:"consumed_events,omitempty"`
	MapState       json.RawMessage `json:"map_state,omitempty"`
	// Chests are the current treasure's unopened chests. They block movement
	// until #2119 makes them host boxes with contents and the map allowance.
	Chests int `json:"chests,omitempty"`
}

func (r *Run) Host() *runhost.State { return &r.State }

type RunConfig struct {
	Store       runhost.Store[Run]
	Characters  runhost.Characters
	Inventories runhost.Inventories
	Builder     runhost.ActorBuilder
	Settler     runhost.Settler
	Jobs        job.DefinitionProvider
	Admission   runhost.Lobby
	Blessings   runhost.Blessings
	Penalty     runhost.Penalty
	Clock       runhost.Clock
	RNG         random.Generator
	CheckEntry  func(context.Context, string) error
	ExitEffects func(context.Context, string) error
	// Quota is the leader's once quota for a Once map (timer.CategoryDungeonOnce).
	Quota OnceQuota
	// Dungeons overrides the shipped catalog.
	Dungeons []Dungeon

	JobAssetRunner    economy.TransactionRunner
	JobAssetHelpers   func(context.Context) ([]int, error)
	JobAssetDepots    runhost.JobAssetDepots
	JobAssetEquipment depot.EquipmentRepository
}

// RunService runs Dungeon expeditions on the shared run host: the host owns
// enrollment, commands and their combat executor, receipts, personal exit and
// idle cleanup; mapRoom supplies the vs_dungeon rules and the native maps.
type RunService struct {
	*runhost.Service[Run, *Run]
	cfg      RunConfig
	dungeons map[string]Dungeon
}

func NewRunService(cfg RunConfig) (*RunService, error) {
	if cfg.Characters == nil {
		return nil, runhost.ErrUnavailable
	}
	if cfg.Dungeons == nil {
		cfg.Dungeons = DefaultDungeonCatalog()
	}
	if cfg.RNG == nil {
		cfg.RNG = random.Default()
	}
	s := &RunService{cfg: cfg, dungeons: make(map[string]Dungeon, len(cfg.Dungeons))}
	for _, d := range cfg.Dungeons {
		s.dungeons[d.ID] = d
	}
	room := mapRoom{s: s}
	host, err := runhost.NewService[Run](runhost.Config[Run]{
		Kind: runKind, Store: cfg.Store, Characters: cfg.Characters, Inventories: cfg.Inventories,
		Builder: cfg.Builder, Settler: cfg.Settler, Jobs: cfg.Jobs, Lobby: cfg.Admission, Penalty: cfg.Penalty,
		Clock: cfg.Clock, RNG: cfg.RNG, CheckEntry: cfg.CheckEntry, ExitEffects: cfg.ExitEffects, Room: room, CombatRoom: room,
		ObserveRoom: room.observe, Blessings: cfg.Blessings,
		JobAssetRunner: cfg.JobAssetRunner, JobAssetHelpers: cfg.JobAssetHelpers,
		JobAssetDepots: cfg.JobAssetDepots, JobAssetEquipment: cfg.JobAssetEquipment,
	})
	if err != nil {
		return nil, err
	}
	s.Service = host
	return s, nil
}
