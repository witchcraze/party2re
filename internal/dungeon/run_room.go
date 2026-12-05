package dungeon

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/validation"
)

const onceCategory = timer.CategoryDungeonOnce

// mapRoom is the Dungeon room library (vs_dungeon.cgi and the selected map
// file) the run host consults inside its command transaction.
type mapRoom struct{ s *RunService }

// Room actions: すすむ, the four directions and map16's さいくつ.
const (
	actionAdvance = "advance"
	actionMine    = "mine"
)

// directionSources are add_battle_action's moves in legacy order (vs_dungeon.cgi:38).
var directionSources = []struct {
	dir    Direction
	source string
}{{DirectionWest, "にし"}, {DirectionNorth, "きた"}, {DirectionSouth, "みなみ"}, {DirectionEast, "ひがし"}}

// Prepare checks the room name and fixes the map; Dungeon has no season or mode.
func (room mapRoom) Prepare(a *runhost.Admission) error {
	name, err := validation.ValidateQuestName(a.Name)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidQuestName, err)
	}
	a.Name, a.StageID, a.Season, a.Mode = name, strings.TrimSpace(a.StageID), "", ""
	if _, ok := room.s.dungeons[a.StageID]; !ok {
		return ErrDungeonNotFound
	}
	return nil
}

// AdmitMember gates only the leader, who started the room; joiners are not
// gated (add_member, quest.cgi:928–1079). The once quota is claimed in Open.
func (room mapRoom) AdmitMember(ctx context.Context, r *Run, id string) error {
	if id != r.Admission.ActorID {
		return nil
	}
	c, err := room.s.cfg.Characters.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if c.JobLevel < room.s.dungeons[r.Admission.StageID].LeaderJobLevel {
		return ErrJobLevelRequired
	}
	return nil
}

// Open picks the initial layout and draws the map's run state at round 0
// (get_dungeon_data, quest.cgi:623–703). A solo start on a Once map claims
// the leader's quota with the run identity as its token; a Party lobby
// claimed it at creation (quest.cgi:653).
func (room mapRoom) Open(ctx context.Context, r *Run) (func(context.Context) error, error) {
	s := room.s
	d := s.dungeons[r.Admission.StageID]
	if len(d.Variants) == 0 {
		return nil, errInvalidFloor
	}
	var release func(context.Context) error
	if d.Once && r.Admission.PartyID == "" {
		quota, leader := s.cfg.Quota, r.Admission.ActorID
		if quota == nil {
			return nil, errOnceQuotaUnavailable
		}
		// A failed earlier attempt may own this token but no committed receipt.
		if _, err := quota.ReleaseLockWithToken(ctx, onceCategory, leader, r.ID); err != nil {
			return nil, err
		}
		ok, err := quota.TryLockWithToken(ctx, onceCategory, leader, r.ID, 0)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrOnceQuotaUsed
		}
		release = func(ctx context.Context) error {
			_, err := quota.ReleaseLockWithToken(ctx, onceCategory, leader, r.ID)
			return err
		}
	}
	initial := d.Initial
	if initial == 0 {
		initial = len(d.Variants)
	}
	r.MapVariant = s.cfg.RNG.Intn(initial) + 1
	floor := d.Variants[r.MapVariant-1]
	r.PosX, r.PosY, r.RoundLimit = floor.StartX, floor.StartY, d.limitOf(floor)
	if d.newState != nil {
		r.MapState = d.newState(s.cfg.RNG)
	}
	return release, nil
}

func (mapRoom) Actions() []string {
	return []string{actionAdvance, string(DirectionNorth), string(DirectionSouth), string(DirectionEast), string(DirectionWest), actionMine}
}

func (room mapRoom) Act(ctx context.Context, r *Run, cmd runhost.Command) (runhost.Effects, error) {
	switch cmd.Action {
	case actionAdvance:
		return runhost.Effects{}, room.s.advance(ctx, r, cmd.ActorID)
	case actionMine:
		return runhost.Effects{}, room.s.mine(ctx, r, cmd.ActorID)
	default:
		return room.s.move(ctx, r, cmd.ActorID, Direction(cmd.Action))
	}
}

// Exit is nigeru's Dungeon part: the menu never offers calm mode
// (quest.cgi:41,46,319).
func (room mapRoom) Exit(r *Run, actor string) (runhost.Earnings, int, error) {
	return r.DefaultExit(actor, room.s.cfg.RNG)
}

// Record is a no-op: legacy keeps no Dungeon history, and nigeru only prints
// the result screen.
func (mapRoom) Record(context.Context, *Run, string, string) error { return nil }

func (mapRoom) Conditional(*Run) bool { return false }

// Choices are add_battle_action's entries (vs_dungeon.cgi:32–51): すすむ at
// round 0, しらべる while chests lead the enemies, then the moves and map16's
// さいくつ while nothing blocks. ちず is the room observation.
func (room mapRoom) Choices(r *Run, actor string) []runhost.Choice {
	if r.Round == 0 {
		return []runhost.Choice{{Action: actionAdvance, Source: "すすむ"}}
	}
	if !room.Responds(r) {
		return []runhost.Choice{{Action: "chest", Source: "しらべる"}}
	}
	if r.blocked() {
		return nil
	}
	choices := make([]runhost.Choice, 0, len(directionSources)+1)
	for _, d := range directionSources {
		choices = append(choices, runhost.Choice{Action: string(d.dir), Source: d.source})
	}
	if room.s.canMine(r) {
		choices = append(choices, runhost.Choice{Action: actionMine, Source: "さいくつ"})
	}
	return choices
}

// Responds is false while chests lead the enemies (vs_dungeon.cgi:45–46).
func (mapRoom) Responds(r *Run) bool {
	return !slices.ContainsFunc(r.Boxes, runhost.TreasureBox.IsUnopened)
}

// blocked reports a living enemy or unopened chest, which rejects movement
// (vs_dungeon.cgi:77–80).
func (r *Run) blocked() bool { return r.LivingEnemies() }
