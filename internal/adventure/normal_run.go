package adventure

import (
	"context"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/stagedata"
)

// normalRunKind namespaces stage-run identities on the shared run host.
const normalRunKind = "normal-adventure"

// NormalRun is the stage room library's snapshot: the host state plus the
// stage, floor-progress and encounter fields only Adventure stages use.
type NormalRun struct {
	runhost.State
	Stage         Stage                      `json:"stage"`
	RecordSeason  string                     `json:"record_season"`
	ClearPending  bool                       `json:"clear_pending"`
	EXUnlocked    bool                       `json:"ex_unlocked"`
	EncounterPool []corebattle.LifetimeActor `json:"encounter_pool,omitempty"`
	// Color is every member's display color: the leader's (quest.cgi add_member).
	Color string `json:"color,omitempty"`
}

func (r *NormalRun) Host() *runhost.State { return &r.State }

// StageObservation is the room's current stage, which travel can change.
type StageObservation struct {
	StageName  string
	Background string // asset ID
}

// UnsealHook runs after a stage19 treasure creation commits (make_vs_king).
// unsealers is the unsealing party, leader first; partyName is its quest name.
type UnsealHook func(ctx context.Context, partyName string, unsealers []corebattle.LifetimeActor)

type NormalRunConfig struct {
	runhost.Common
	Store   runhost.Store[NormalRun]
	History interface {
		Repository
		UnlockReader
	}
	Stages        *StageCatalog
	Monsters      *MonsterCatalog
	Admission     runhost.Lobby
	WaitingScenes func(context.Context, string) (func(context.Context, string) error, error)
	OnceQuota     *timer.OnceQuota
	// Unsealed runs after a command's stage19 treasure creation commits.
	Unsealed UnsealHook
	// Scenes records operations and exits for Replay.
	Scenes runhost.SceneRecorder
}

// NormalRunService runs Adventure stages on the shared run host: the host owns
// enrollment, commands and their combat executor, receipts, exit and cleanup;
// stageRoom supplies the stage rules and combat seams.
type NormalRunService struct {
	*runhost.Service[NormalRun, *NormalRun]
	cfg NormalRunConfig
}

func NewNormalRunService(cfg NormalRunConfig) (*NormalRunService, error) {
	if cfg.History == nil || cfg.Stages == nil || cfg.Monsters == nil || cfg.OnceQuota == nil {
		return nil, runhost.ErrMissingDependency
	}
	if cfg.RNG == nil {
		cfg.RNG = random.Default()
	}
	s := &NormalRunService{cfg: cfg}
	room := stageRoom{s: s}
	host, err := runhost.NewService[NormalRun](runhost.Config[NormalRun]{
		Common:        cfg.Common,
		Kind:          normalRunKind,
		Store:         cfg.Store,
		Lobby:         cfg.Admission,
		WaitingScenes: cfg.WaitingScenes,
		Room:          room,
		CombatRoom:    room,
		Unsealed:      cfg.Unsealed,
		ObserveRoom: func(r *NormalRun, _ string) any {
			return StageObservation{StageName: r.Stage.Name, Background: stagedata.Background(r.Stage.ID, r.Stage.Season)}
		},
		BattleSummary: true,
		Scenes:        cfg.Scenes,
		SceneView:     sceneView,
	})
	if err != nil {
		return nil, err
	}
	s.Service = host
	return s, nil
}
