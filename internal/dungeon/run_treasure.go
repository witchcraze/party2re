package dungeon

import (
	"context"
	"fmt"
	"strconv"
	"strings"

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

// legacyTreasures is a map-owned @treasures table, transcribed in legacy
// notation: comma-separated weapon, armor and tool numbers or from..to ranges.
func legacyTreasures(weapons, armors, items string) []runhost.TreasurePools {
	ids := func(format, list string) []string {
		var out []string
		for _, part := range strings.Split(list, ",") {
			from, to, isRange := strings.Cut(part, "..")
			if !isRange {
				to = from
			}
			a, errA := strconv.Atoi(from)
			b, errB := strconv.Atoi(to)
			if errA != nil || errB != nil || a > b {
				panic("dungeon: bad treasure list " + list)
			}
			for n := a; n <= b; n++ {
				out = append(out, fmt.Sprintf(format, n))
			}
		}
		return out
	}
	return []runhost.TreasurePools{{Weapons: ids("weapon-%02d", weapons), Armors: ids("armor-%02d", armors), Items: ids("item-%03d", items)}}
}

// nativeTreasure is a treasure event's chest source: the allowance key and the
// @treasures table the request loaded, or for add_fixed_treasure (fixed) the
// item every chest holds. Without a key the map's source is not bound yet, so
// its chests hold nothing and cannot be opened.
type nativeTreasure struct {
	key   string
	pools *runhost.TreasurePools
	fixed bool
	item  string
}

// treasureHolder is an event one of whose outcomes is a treasure.
type treasureHolder interface {
	treasure() (treasureEvent, bool)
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
	switch {
	case t.fixed:
		r.Boxes = make([]runhost.TreasureBox, count)
		for i := range r.Boxes {
			r.Boxes[i] = runhost.TreasureBox{ID: fmt.Sprintf("box-%d", i+1), Name: runhost.BoxName(fixedBoxNames[rng(len(fixedBoxNames))], i), ItemID: t.item, Fixed: true}
		}
	case t.pools != nil:
		r.Boxes = runhost.GenerateTreasureBoxes(count, *t.pools, s.cfg.Clock.Now(), rng)
	default:
		r.Boxes = make([]runhost.TreasureBox, count)
		for i := range r.Boxes {
			r.Boxes[i] = runhost.TreasureBox{ID: fmt.Sprintf("box-%d", i+1), Name: runhost.BoxName(runhost.OrdinaryBoxNames[rng(len(runhost.OrdinaryBoxNames))], i)}
		}
	}
	for i := range r.Boxes {
		r.Boxes[i].AllowanceKey = t.key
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
// replaces the chests with a fresh _add_treasure from the @treasures table its
// request loads for the current cell (_skill.cgi:6201–6212). Unbound sources
// stay gated.
func (s *RunService) treasureRetry(ctx context.Context, r *Run, actorID string) runhost.JobRoom {
	room := runhost.JobRoom{}
	source := func() (treasureEvent, byte, error) {
		_, floor, err := s.floor(r)
		if err != nil {
			return treasureEvent{}, 0, err
		}
		cell := floor.Grid[r.PosY][r.PosX]
		h, ok := floor.event(cell).action.(treasureHolder)
		if !ok {
			return treasureEvent{}, 0, corebattle.ErrUnsupportedEffect
		}
		ev, ok := h.treasure()
		if !ok || len(ev.pools) == 0 {
			return treasureEvent{}, 0, corebattle.ErrUnsupportedEffect
		}
		return ev, cell, nil
	}
	room.Validate = func(id string) error {
		if id != "job-78-entry-6" {
			return corebattle.ErrUnsupportedEffect
		}
		_, _, err := source()
		return err
	}
	room.Apply = func(id string) error {
		if err := room.Validate(id); err != nil {
			return err
		}
		ev, cell, err := source()
		if err != nil {
			return err
		}
		t := ev.retry(cell, s.cfg.RNG)
		actor, err := s.cfg.Characters.FindByID(ctx, actorID)
		if err != nil {
			return err
		}
		count := 0
		if enc := treasureEncounter(r.exploration(), actor.JobID, s.cfg.RNG, r.PosX, r.PosY); enc != nil {
			count = len(enc.Chests)
		}
		return s.placeTreasure(ctx, r, actorID, *t, count)
	}
	return room
}
