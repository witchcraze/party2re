package dungeon

import (
	"context"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/runhost"
)

const NativeMap6ID = nativeMap6ID

// NativeMap13 exposes the unlisted map13 definition to tests until its destination units list it.
var NativeMap13 = nativeMap13

const NativeMap13ID = nativeMap13ID

var Map13Route = map13Route

func (m DungeonMonster) EnemyCombatForTest() *corebattle.LifetimeActor { return m.combat }

// NativeMap16 exposes the unlisted map16 definition to tests until #2943 lists it.
var NativeMap16 = nativeMap16

const NativeMap16ID = nativeMap16ID

// WithCombatForTest gives m a combat payload with the legacy enemy defaults.
func (m DungeonMonster) WithCombatForTest(a corebattle.LifetimeActor) DungeonMonster {
	m.combat = enemyCombat(a)
	return m
}

var SummonPool = summonPool

// RoomForTest is the room library without a host: its map commands apply
// directly to a Run, as the host's command transaction would.
func RoomForTest(cfg RunConfig) *RunService {
	if cfg.Dungeons == nil {
		cfg.Dungeons = DefaultDungeonCatalog()
	}
	s := &RunService{cfg: cfg, dungeons: make(map[string]Dungeon, len(cfg.Dungeons))}
	for _, d := range cfg.Dungeons {
		s.dungeons[d.ID] = d
	}
	return s
}

// OpenForTest runs the room's opening draws on r (Admission.StageID and ActorID set).
func (s *RunService) OpenForTest(ctx context.Context, r *Run) error {
	if err := (mapRoom{s: s}).Prepare(&r.Admission); err != nil {
		return err
	}
	_, err := mapRoom{s: s}.Open(ctx, r)
	return err
}

func (s *RunService) AdvanceForTest(ctx context.Context, r *Run, actor string) error {
	return s.advance(ctx, r, actor)
}

func (s *RunService) MoveForTest(ctx context.Context, r *Run, actor string, dir Direction) error {
	_, err := s.move(ctx, r, actor, dir)
	return err
}

func (s *RunService) MineForTest(ctx context.Context, r *Run, actor string) error {
	return s.mine(ctx, r, actor)
}

func (s *RunService) ObserveForTest(r *Run, actor string) RoomObservation {
	return mapRoom{s: s}.observe(r, actor).(RoomObservation)
}

func (s *RunService) ChoicesForTest(r *Run, actor string) []runhost.Choice {
	return mapRoom{s: s}.Choices(r, actor)
}

// AdmitMemberForTest is the room's enrollment gate for id.
func (s *RunService) AdmitMemberForTest(ctx context.Context, r *Run, id string) error {
	return mapRoom{s: s}.AdmitMember(ctx, r, id)
}
