package challenge

import (
	"context"
	"errors"

	"github.com/witchcraze/party2re/internal/core/random"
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
	runhost.Common
	Store      runhost.Store[Run]
	HallOfFame HallOfFame
	Admission  runhost.Lobby
	// Tiers overrides the shipped catalog.
	Tiers map[string]ChallengeTier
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
		Common:        cfg.Common,
		Kind:          runKind,
		Store:         cfg.Store,
		Lobby:         cfg.Admission,
		Room:          room,
		CombatRoom:    room,
		ObserveRoom:   room.observe,
		BattleSummary: true,
	})
	if err != nil {
		return nil, err
	}
	s.Service = host
	return s, nil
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
