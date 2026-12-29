package boss

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/stagedata"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
)

type bossScriptRNG struct {
	t      *testing.T
	values []int
	calls  []int
}

func (r *bossScriptRNG) Intn(n int) int {
	if len(r.values) == 0 {
		r.t.Fatalf("unplanned Intn(%d) draw", n)
	}
	r.calls = append(r.calls, n)
	v := r.values[0]
	r.values = r.values[1:]
	return v
}

func (r *bossScriptRNG) Float64() float64 {
	r.t.Fatal("unplanned Float64 draw")
	return 0
}

type bossFixedClock time.Time

func (c bossFixedClock) Now() time.Time { return time.Time(c) }

type bossBlessingStub struct {
	value battle.Blessing
	err   error
}

func (b bossBlessingStub) GetActiveBlessing(context.Context, string) (battle.Blessing, error) {
	return b.value, b.err
}

func TestNewRunServiceRequiresItsClockAndNews(t *testing.T) {
	for name, remove := range map[string]func(*RunConfig){
		"":             func(*RunConfig) {},
		"unseal clock": func(c *RunConfig) { c.UnsealClock = nil },
		"news":         func(c *RunConfig) { c.News = nil },
	} {
		cfg := RunConfig{
			Common: runhosttest.WithStubs(runhost.Common{
				Characters: struct{ runhost.Characters }{}, Inventories: struct{ runhost.Inventories }{}, Jobs: struct{ job.DefinitionProvider }{},
				Builder: struct{ runhost.ActorBuilder }{}, Settler: struct{ runhost.Settler }{}, Penalty: struct{ runhost.Penalty }{},
				Clock:       bossFixedClock{},
				ExitEffects: func(context.Context, string) (*runhost.DeliveryOutcome, error) { return nil, nil },
			}),
			Store:       struct{ runhost.Store[Run] }{},
			UnsealClock: struct{ UnsealClockReader }{},
			News:        func(context.Context, string, string) error { return nil },
		}
		remove(&cfg)
		if _, err := NewRunService(cfg); errors.Is(err, runhost.ErrMissingDependency) != (name != "") {
			t.Errorf("without %q: %v", name, err)
		}
	}
}

func TestSealingRoomAddTreasureBonusDrawOrder(t *testing.T) {
	stage := BossStage{Treasures: stagedata.Treasure{Items: []string{"item-001"}}}
	monday := bossFixedClock(time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC))

	t.Run("unblessed consumes bonus draw before box selection", func(t *testing.T) {
		rng := &bossScriptRNG{t: t, values: []int{0, 1, 2, 0}}
		room := sealingRoom{s: &RunService{cfg: RunConfig{Common: runhost.Common{RNG: rng, Clock: monday, Blessings: bossBlessingStub{}}}}}
		actor := &corebattle.LifetimeActor{Participant: corebattle.Participant{ID: "hero", HP: 10, TeamID: "allies"}}
		r := &Run{State: runhost.State{Battle: corebattle.LifetimeState{Actors: []corebattle.LifetimeActor{*actor}}}}
		if err := room.addTreasure(context.Background(), r, stage, actor); err != nil {
			t.Fatal(err)
		}
		if len(r.Boxes) != 1 || r.Boxes[0].Name != "大きい宝箱A" || r.Boxes[0].ItemID != "item-001" {
			t.Fatalf("boxes = %+v", r.Boxes)
		}
		if !slices.Equal(rng.calls, []int{5, 7, 4, 2}) || len(rng.values) != 0 {
			t.Fatalf("calls = %v, leftover = %v", rng.calls, rng.values)
		}
	})

	t.Run("blessed hit adds one chest", func(t *testing.T) {
		rng := &bossScriptRNG{t: t, values: []int{0, 0, 2, 0, 1, 2, 0}}
		room := sealingRoom{s: &RunService{cfg: RunConfig{Common: runhost.Common{RNG: rng, Clock: monday, Blessings: bossBlessingStub{value: battle.BlessingTreasure}}}}}
		actor := &corebattle.LifetimeActor{Participant: corebattle.Participant{ID: "hero", HP: 10, TeamID: "allies"}}
		r := &Run{State: runhost.State{Battle: corebattle.LifetimeState{Actors: []corebattle.LifetimeActor{*actor}}}}
		if err := room.addTreasure(context.Background(), r, stage, actor); err != nil {
			t.Fatal(err)
		}
		if len(r.Boxes) != 2 || r.Boxes[0].Name != "普通の宝箱A" || r.Boxes[1].Name != "大きい宝箱B" {
			t.Fatalf("boxes = %+v", r.Boxes)
		}
		if !slices.Equal(rng.calls, []int{5, 7, 4, 2, 7, 4, 3}) || len(rng.values) != 0 {
			t.Fatalf("calls = %v, leftover = %v", rng.calls, rng.values)
		}
	})

	t.Run("blessing lookup error aborts before drawing", func(t *testing.T) {
		wantErr := errors.New("blessing read failure")
		rng := &bossScriptRNG{t: t}
		room := sealingRoom{s: &RunService{cfg: RunConfig{Common: runhost.Common{RNG: rng, Clock: monday, Blessings: bossBlessingStub{err: wantErr}}}}}
		actor := &corebattle.LifetimeActor{Participant: corebattle.Participant{ID: "hero", HP: 10, TeamID: "allies"}}
		r := &Run{State: runhost.State{Battle: corebattle.LifetimeState{Actors: []corebattle.LifetimeActor{*actor}}}}
		if err := room.addTreasure(context.Background(), r, stage, actor); !errors.Is(err, wantErr) {
			t.Fatalf("err = %v, want %v", err, wantErr)
		}
		if len(r.Boxes) != 0 || len(rng.calls) != 0 {
			t.Fatalf("boxes = %+v, calls = %v", r.Boxes, rng.calls)
		}
	})
}
