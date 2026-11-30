package challenge

import (
	"context"
	"errors"

	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/runhost"
)

// runKind namespaces Challenge run identities on the shared run host.
const runKind = "challenge"

var (
	ErrLeaderOnly    = errors.New("only the leader can make the first advance")
	ErrEnemiesRemain = errors.New("defeat every enemy before advancing")
	ErrActorFallen   = errors.New("a fallen character can only leave or be revived")
)

// Run is the Challenge room library's snapshot: the host state plus legacy
// $win, the stage's world record when the room opened or last beat it.
type Run struct {
	runhost.State
	Record int `json:"record"`
}

func (r *Run) Host() *runhost.State { return &r.State }

// HallOfFame reads, lists and raises the stages' world records.
type HallOfFame interface {
	GetHallOfFame(ctx context.Context, tierID string) (*HallOfFameEntry, error)
	ListHallOfFame(ctx context.Context) ([]HallOfFameEntry, error)
	RaiseHallOfFame(ctx context.Context, entry HallOfFameEntry) (bool, error)
}

// ReadStageRecord returns zero until the stage has a Hall of Fame entry.
func ReadStageRecord(ctx context.Context, hof HallOfFame, stageID string) (int, error) {
	entry, err := hof.GetHallOfFame(ctx, stageID)
	if err != nil || entry == nil {
		return 0, err
	}
	return entry.HighestRound, nil
}

type RunConfig struct {
	Store       runhost.Store[Run]
	Characters  runhost.Characters
	Inventories runhost.Inventories
	Builder     runhost.ActorBuilder
	Settler     runhost.Settler
	HallOfFame  HallOfFame
	Jobs        job.DefinitionProvider
	Admission   runhost.Lobby
	Blessings   runhost.Blessings
	Penalty     runhost.Penalty
	Clock       runhost.Clock
	RNG         random.Generator
	CheckEntry  func(context.Context, string) error
	ExitEffects func(context.Context, string) error
	// Tiers overrides the shipped catalog.
	Tiers map[string]ChallengeTier

	JobAssetRunner    economy.TransactionRunner
	JobAssetHelpers   func(context.Context) ([]int, error)
	JobAssetDepots    runhost.JobAssetDepots
	JobAssetEquipment depot.EquipmentRepository
}

// RunService runs Challenge waves on the shared run host: the host owns
// enrollment, commands and their combat executor, receipts, exit and cleanup;
// stageRoom supplies the vs_challenge rules.
type RunService struct {
	*runhost.Service[Run, *Run]
	cfg     RunConfig
	summons map[string]runhost.Summons
}

func NewRunService(cfg RunConfig) (*RunService, error) {
	if cfg.Characters == nil || cfg.HallOfFame == nil {
		return nil, runhost.ErrUnavailable
	}
	if cfg.Tiers == nil {
		var err error
		if cfg.Tiers, err = LoadTiers(); err != nil {
			return nil, err
		}
	}
	if cfg.RNG == nil {
		cfg.RNG = random.Default()
	}
	summons, err := challengeSummonPools()
	if err != nil {
		return nil, err
	}
	s := &RunService{cfg: cfg, summons: summons}
	room := stageRoom{s: s}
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

// EnterSolo enrolls actor alone in stageID's room named name without creating
// an encounter (quest.cgi challenge). The caller retains key on retries.
func (s *RunService) EnterSolo(ctx context.Context, player, actor, key, name, stageID string, speed int) (runhost.Receipt, error) {
	return s.Enroll(ctx, player, key, runhost.Admission{ActorID: actor, Name: name, StageID: stageID, Speed: speed})
}

// ListTiers lists the stage catalog in legacy order.
func (s *RunService) ListTiers() []ChallengeTier {
	list := make([]ChallengeTier, 0, len(stageOrder))
	for _, id := range stageOrder {
		if t, ok := s.cfg.Tiers[id]; ok {
			list = append(list, t)
		}
	}
	return list
}

// AvailableTiers lists the ＠チャレンジ selector's ordered stage prefix for
// jobLevel (quest.cgi:272–277).
func (s *RunService) AvailableTiers(jobLevel int) []ChallengeTier {
	list := make([]ChallengeTier, 0, len(stageOrder))
	for i, id := range stageOrder {
		if t, ok := s.cfg.Tiers[id]; ok {
			list = append(list, t)
		}
		if (i+1)*3 >= jobLevel {
			break
		}
	}
	return list
}

// GetHallOfFame is stageID's world record (challenge.cgi), nil while none exists.
func (s *RunService) GetHallOfFame(ctx context.Context, stageID string) (*HallOfFameEntry, error) {
	if _, ok := s.cfg.Tiers[stageID]; !ok {
		return nil, ErrTierNotFound
	}
	return s.cfg.HallOfFame.GetHallOfFame(ctx, stageID)
}

// ListHallOfFame lists every stage's world record.
func (s *RunService) ListHallOfFame(ctx context.Context) ([]HallOfFameEntry, error) {
	return s.cfg.HallOfFame.ListHallOfFame(ctx)
}

// SetBlessings installs provider for both the host and the treasure wave roll.
func (s *RunService) SetBlessings(provider runhost.Blessings) {
	s.cfg.Blessings = provider
	s.Service.SetBlessings(provider)
}
