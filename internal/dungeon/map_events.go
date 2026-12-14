package dungeon

import (
	"fmt"
	"slices"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/runhost"
)

// Each floor binds its own symbols, with unbound symbols falling back to
// the base events of vs_dungeon.cgi.
type nativeEvent interface {
	apply(*nativeStep) error
}

type mapEvent struct {
	action nativeEvent
	// flag overrides the cell key so different symbols can share once-state.
	flag string
	// perSymbol shares once-state across cells and floors with the same symbol.
	perSymbol bool
	// keepMark preserves the mark after the event is spent (map5 lever).
	keepMark bool
}

const (
	cellWall  = '1'
	cellStart = 'S'
)

var baseEvents = map[byte]mapEvent{'0': {action: spawnEvent{}}, 'B': {action: announcedBoss}}

func (f Floor) event(cell byte) mapEvent {
	if ev, ok := f.events[cell]; ok {
		return ev
	}
	if ev, ok := baseEvents[cell]; ok {
		return ev
	}
	return mapEvent{action: passageEvent{}}
}

func (ev mapEvent) stateKey(cell byte, x, y int) string {
	if ev.flag != "" {
		return ev.flag
	}
	if ev.perSymbol {
		return string(cell)
	}
	return fmt.Sprintf("%c:%d:%d", cell, x, y)
}

// conditionalWall blocks movement like a wall while closed (map17 9).
type conditionalWall interface {
	closed(*Run) (bool, error)
}

func (ev mapEvent) tileSymbol(r *Run, cell byte, x, y int, mark, wall string) (string, error) {
	if shown, ok := ev.action.(interface {
		wallShown(*Run) (bool, error)
	}); ok {
		if isWall, err := shown.wallShown(r); err != nil || isWall {
			return wall, err
		}
	}
	if dynamic, ok := ev.action.(interface {
		mark(*Run, byte) (string, error)
	}); ok {
		return dynamic.mark(r, cell)
	}
	if gated, ok := ev.action.(interface {
		visible(*Run, byte) (bool, error)
	}); ok {
		visible, err := gated.visible(r, cell)
		if err != nil || !visible {
			return "□", err
		}
	}
	hidden, isHidden := ev.action.(hiddenEvent)
	switch {
	case cell == cellWall || isHidden && (hidden.key == 0 || !slices.Contains(r.ConsumedEvents, string(hidden.key))):
		return wall, nil
	case mark != "" && (ev.keepMark || !slices.Contains(r.ConsumedEvents, ev.stateKey(cell, x, y))):
		return mark, nil
	default:
		return "□", nil
	}
}

type passageEvent struct{}

func (passageEvent) apply(n *nativeStep) error {
	if to, ok := n.floor.Warps[n.cell]; ok {
		n.run.PosX, n.run.PosY = to[0], to[1]
	}
	if exit, ok := n.floor.Exits[n.cell]; ok {
		// The destination is drawn first, then each member's damage (map/2 event_T).
		n.setFloor(exit.Variants[n.rng.Intn(len(exit.Variants))])
		switch {
		case exit.Trap > 0:
			n.tell(runhost.LoggedNarration{Kind: NarratePitfall, Actor: n.nameOf(n.run.LeaderID)})
			n.trap(float64(exit.Trap))
		case exit.say == NarrateFloorLeft:
			n.tell(runhost.LoggedNarration{Kind: exit.say, Actor: n.quest(), Name: n.floor.Name})
		default:
			n.say(exit.say)
		}
	}
	return nil
}

// hiddenEvent is a passage shown as a wall until key is consumed, when it
// also falls silent (map/5/1.cgi:22).
type hiddenEvent struct{ key byte }

func (ev hiddenEvent) apply(n *nativeStep) error {
	if ev.key == 0 || !slices.Contains(n.run.ConsumedEvents, string(ev.key)) {
		n.say(NarrateHiddenPassage)
	}
	return nil
}

type spawnEvent struct{}

func (spawnEvent) apply(n *nativeStep) error {
	if 2*n.rng.Float64() <= 1 {
		if pool := n.encounterPool(); len(pool.Monsters) > 0 {
			n.fightGroup(pool, "")
		}
	}
	return nil
}

// mistEvent always spawns (event_T's _add_monster); its status is a partyStatus.
type mistEvent struct{}

func (mistEvent) apply(n *nativeStep) error {
	n.fightGroup(n.encounterPool(), "")
	return nil
}

// partyStatus sets the party's status before its event runs, spawn or not.
type partyStatus struct {
	status corebattle.StatusEffect
	nativeEvent
}

func (ev partyStatus) treasure() (treasureEvent, bool) {
	h, ok := ev.nativeEvent.(treasureHolder)
	if !ok {
		return treasureEvent{}, false
	}
	return h.treasure()
}

func (ev partyStatus) apply(n *nativeStep) error {
	// Status is set on every @partys member, fallen included, whether or not
	// the event spawns (map/9 and map/10 event subs, map3/5/7 event_T); the
	// next move's reset_status_all clears it.
	n.run.eachAlly(func(a *corebattle.LifetimeActor) { a.Status = ev.status })
	return ev.nativeEvent.apply(n)
}

type bossEvent struct {
	pools []EncounterPool
}

func (ev bossEvent) apply(n *nativeStep) error {
	if n.consumed {
		return nil
	}
	if roster, ok := n.floor.Bosses[n.cell]; ok {
		n.fightRoster(roster, n.key)
		return nil
	}
	var pool EncounterPool
	if len(ev.pools) > 0 {
		pool = ev.pools[n.rng.Intn(len(ev.pools))]
	} else {
		pool = n.encounterPool()
	}
	if len(pool.Bosses) > 0 {
		n.fightRoster(pool.Bosses, n.key)
	}
	return nil
}

type keyEvent struct{}

func (keyEvent) apply(n *nativeStep) error {
	if !n.consumed {
		n.consume(n.key)
	}
	return nil
}

// doorEvent opens for an acting job or a consumed key, each with its own line.
type doorEvent struct {
	key                   byte
	jobs                  []string
	byJob, byKey, blocked corebattle.NarrationKind
}

func (ev doorEvent) apply(n *nativeStep) error {
	if n.consumed {
		return nil
	}
	switch {
	case slices.Contains(ev.jobs, n.actor.JobID):
		message, err := n.loginMessage()
		if err != nil {
			return err
		}
		if message != "" {
			n.run.Battle.Narrate(corebattle.Narration{Kind: NarrateLoginMessage, Name: message})
		}
		n.say(ev.byJob)
		n.consume(n.key)
	case ev.key != 0 && slices.Contains(n.run.ConsumedEvents, string(ev.key)):
		n.say(ev.byKey)
		n.consume(n.key)
	default:
		// Locked: the round is spent and the party returns to its only approach.
		n.say(ev.blocked)
		n.run.PosX, n.run.PosY = n.prevX, n.prevY
	}
	return nil
}

// treasureEvent is _add_treasure from pools, the @treasures tables one of which
// the request loads. The allowance
// key is the cell's legacy symbol (shiraberu's $maps[$py][$px]) unless symbol
// renames it. When the event loads its own table, loaded is the one any other
// request, such as job 78's retry, has instead: none for map/11/1.cgi:34–36,
// whose retry chests draw only the weekday orb (_npc_action.cgi:543–549), and
// the floor's for map/15/_2.cgi:59–65.
type treasureEvent struct {
	symbol string
	pools  []runhost.TreasurePools
	loaded []runhost.TreasurePools
}

func (ev treasureEvent) treasure() (treasureEvent, bool) { return ev, true }

func (ev treasureEvent) key(cell byte) string {
	if ev.symbol != "" {
		return ev.symbol
	}
	return string(cell)
}

// draw is the request's stage load, made before the chest count and job 78's
// extra draw.
func (ev treasureEvent) draw(cell byte, rng RandomSource) *nativeTreasure {
	i := 0
	if len(ev.pools) > 1 {
		i = rng.Intn(len(ev.pools))
	}
	return &nativeTreasure{key: ev.key(cell), pools: &ev.pools[i]}
}

// retry is the source a later request loads for this cell.
func (ev treasureEvent) retry(cell byte, rng RandomSource) *nativeTreasure {
	if ev.loaded != nil {
		ev.pools = ev.loaded
	}
	return ev.draw(cell, rng)
}

func (ev treasureEvent) apply(n *nativeStep) error {
	if !n.consumed {
		n.consume(n.key)
		n.findTreasure(ev.draw(n.cell, n.rng))
		n.treasure.count = treasureCount(n.run, n.actor.JobID, n.rng)
	}
	return nil
}

// fixedTreasureEvent is add_fixed_treasure: one chest of item per allied
// player, fallen included, allied NPCs not, with no job-78 bonus
// (_npc_action.cgi:555–598).
// Job 78's retry is an ordinary _add_treasure from the floor's table.
type fixedTreasureEvent struct {
	item  string
	retry treasureEvent
}

func (ev fixedTreasureEvent) treasure() (treasureEvent, bool) { return ev.retry, true }

func (ev fixedTreasureEvent) apply(n *nativeStep) error {
	if n.consumed {
		return nil
	}
	n.consume(n.key)
	count := 0
	n.run.eachAlly(func(a *corebattle.LifetimeActor) {
		if !a.NPC {
			count++
		}
	})
	n.findTreasure(&nativeTreasure{key: string(n.cell), fixed: true, item: ev.item, count: count})
	return nil
}

type attritionEvent struct{}

func (attritionEvent) apply(n *nativeStep) error {
	if loss := attritionLoss(n.run, n.actor); loss > 0 {
		if a := n.run.Actor(n.actor.ID); a != nil {
			a.HP = max(a.HP-loss, 0)
			if a.HP == 0 {
				n.tell(runhost.LoggedNarration{Kind: corebattle.NarrateFell, Target: n.nameOf(a.ID)})
			}
		}
	}
	return nil
}

type recoveryEvent struct{}

func (recoveryEvent) apply(n *nativeStep) error {
	if n.consumed {
		return nil
	}
	if err := recoverOne(n.run, n.actor, n.rng); err != nil {
		return err
	}
	n.consume(n.key)
	return nil
}

type trapEvent struct {
	base   int
	random bool
}

func (ev trapEvent) apply(n *nativeStep) error {
	base := float64(ev.base)
	if ev.random {
		base *= n.rng.Float64()
	}
	n.trap(base)
	return nil
}

type remedyEvent struct{}

func (remedyEvent) apply(n *nativeStep) error {
	if n.consumed {
		return nil
	}
	n.say(NarrateRemedyTable)
	if n.actor.JobID == jobRemedy {
		n.say(NarrateRemedyBrewed)
		fullRestore(n.run)
		n.consume(n.key)
	}
	return nil
}

type choiceEvent struct {
	odds     int
	outcomes [2]nativeEvent
}

func (ev choiceEvent) treasure() (treasureEvent, bool) {
	for _, o := range ev.outcomes {
		if h, ok := o.(treasureHolder); ok {
			return h.treasure()
		}
	}
	return treasureEvent{}, false
}

func (ev choiceEvent) apply(n *nativeStep) error {
	if n.consumed {
		return nil
	}
	outcome := ev.outcomes[0]
	if ev.odds > 0 && float64(ev.odds)*n.rng.Float64() >= 1 {
		outcome = ev.outcomes[1]
	}
	n.consume(n.key)
	if outcome != nil {
		return outcome.apply(n)
	}
	return nil
}

// monsterOutcome is _add_monster over a map-owned @monsters list, or over
// the drawn pool when empty.
type monsterOutcome struct{ monsters []DungeonMonster }

func (o monsterOutcome) apply(n *nativeStep) error {
	pool := EncounterPool{Monsters: o.monsters}
	if len(o.monsters) == 0 {
		pool = n.encounterPool()
	}
	n.fightGroup(pool, n.key)
	return nil
}

// bossOutcome is add_boss over a map-owned @bosses roster, or over the drawn
// pool's when empty.
type bossOutcome struct{ roster []DungeonMonster }

func (o bossOutcome) apply(n *nativeStep) error {
	roster := o.roster
	if len(roster) == 0 {
		roster = n.encounterPool().Bosses
	}
	n.fightRoster(roster, n.key)
	return nil
}

type healOutcome struct{ base int }

func (o healOutcome) apply(n *nativeStep) error {
	return partyHeal(n.run, n.actor, float64(o.base)*n.rng.Float64(), n.rng)
}

// goldOutcome is map6's pickup (+1) or loss (-1) of int(rand(2000)) gold,
// drawn after the outcome, on the mover's own wallet outside run stock
// (map/6/1.cgi:39–40, 5.cgi:44). The loss's floor `$m{money}-=0` is a no-op,
// so the wallet may go negative (#1767). It commits with the move, never at
// exit: an idle-cleaned room would drop it.
type goldOutcome int

func (o goldOutcome) apply(n *nativeStep) error {
	gold := n.rng.Intn(2000)
	n.wallet = int(o) * gold
	kind := NarrateGoldFound
	if o < 0 {
		kind = NarrateGoldLost
	}
	n.tell(runhost.LoggedNarration{Kind: kind, Actor: n.nameOf(n.actor.ID), Amount: gold})
	return nil
}
