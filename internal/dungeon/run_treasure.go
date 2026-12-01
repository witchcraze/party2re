package dungeon

import (
	"context"
	"fmt"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/stagedata"
)

// treasureJob is job 78, whose acting member adds 1 + rand(2) chests (vs_dungeon.cgi:132).
const treasureJob = "job-78"

// fixedBoxNames are add_fixed_treasure's chest names (_npc_action.cgi:564–567).
var fixedBoxNames = []string{"煤けた宝箱", "金の宝箱"}

// stageTreasures are the @treasures tables of stages from..to (party2/stage/<n>.cgi).
func stageTreasures(from, to int) []runhost.TreasurePools {
	treasures, err := stagedata.Treasures()
	if err != nil {
		panic(err)
	}
	out := make([]runhost.TreasurePools, 0, to-from+1)
	for n := from; n <= to; n++ {
		t, ok := treasures[fmt.Sprintf("stage-%02d", n)]
		if !ok {
			panic(fmt.Sprintf("dungeon: stage %d treasures missing from stagedata", n))
		}
		out = append(out, runhost.TreasurePools(t))
	}
	return out
}

// nativeTreasure is a treasure event's chest source. key is the event's legacy
// map symbol; without pools the map's source is not bound yet, so its chests
// hold nothing and cannot be opened (#2428).
type nativeTreasure struct {
	key   string
	pools []runhost.TreasurePools
	fixed bool
}

// placeTreasure replaces the room's boxes with count chests of t, adding the
// treasure blessing's 1/5 extra chest for an ordinary treasure (add_treasure).
// Contents are drawn now and stay hidden in the run.
func (s *RunService) placeTreasure(ctx context.Context, r *Run, actorID string, t nativeTreasure, count int) error {
	rng := s.cfg.RNG.Intn
	if !t.fixed && s.cfg.Blessings != nil {
		blessing, err := s.cfg.Blessings.GetActiveBlessing(ctx, actorID)
		if err != nil {
			return err
		}
		if runhost.IsTreasureBlessing(blessing) && rng(5) == 0 {
			count++
		}
	}
	if len(t.pools) > 0 {
		pools := t.pools[rng(len(t.pools))]
		r.Boxes = runhost.GenerateTreasureBoxes(count, pools, s.cfg.Clock.Now(), rng)
		for i := range r.Boxes {
			r.Boxes[i].AllowanceKey = t.key
		}
		return nil
	}
	names := runhost.OrdinaryBoxNames
	if t.fixed {
		names = fixedBoxNames
	}
	r.Boxes = make([]runhost.TreasureBox, count)
	for i := range r.Boxes {
		r.Boxes[i] = runhost.TreasureBox{ID: fmt.Sprintf("box-%d", i+1), Name: runhost.BoxName(names[rng(len(names))], i), Fixed: t.fixed}
	}
	return nil
}

// openable reports a pending treasure whose chests have a bound source.
func (r *Run) openable() bool {
	for _, b := range r.Boxes {
		if b.IsUnopened() && b.AllowanceKey != "" {
			return true
		}
	}
	return false
}

// treasureRetry is job 78's トレハンのいじ in a Dungeon: a successful retry
// replaces the chests with a fresh _add_treasure from the current event's
// source (_skill.cgi:6201–6212). Unbound sources stay gated.
func (s *RunService) treasureRetry(ctx context.Context, r *Run, actorID string) runhost.JobRoom {
	room := runhost.JobRoom{}
	source := func() (nativeTreasure, error) {
		_, floor, err := s.floor(r)
		if err != nil {
			return nativeTreasure{}, err
		}
		ev, ok := floor.event(floor.Grid[r.PosY][r.PosX]).action.(treasureEvent)
		if !ok || len(ev.pools) == 0 {
			return nativeTreasure{}, corebattle.ErrUnsupportedEffect
		}
		return ev.source(), nil
	}
	room.Validate = func(id string) error {
		if id != "job-78-entry-6" {
			return corebattle.ErrUnsupportedEffect
		}
		_, err := source()
		return err
	}
	room.Apply = func(id string) error {
		if err := room.Validate(id); err != nil {
			return err
		}
		t, err := source()
		if err != nil {
			return err
		}
		actor, err := s.cfg.Characters.FindByID(ctx, actorID)
		if err != nil {
			return err
		}
		count := 0
		if enc := treasureEncounter(r.exploration(), actor.JobID, s.cfg.RNG, r.PosX, r.PosY); enc != nil {
			count = len(enc.Chests)
		}
		return s.placeTreasure(ctx, r, actorID, t, count)
	}
	return room
}
