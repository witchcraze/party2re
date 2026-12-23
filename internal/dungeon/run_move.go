package dungeon

import (
	"context"
	"fmt"
	"slices"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/stagedata"
)

// advance is susumu (vs_dungeon.cgi:57–65): only the leader's first advance
// from round 0, which resets every member and dispatches nothing.
func (s *RunService) advance(ctx context.Context, r *Run, actorID string) error {
	if a := r.Actor(actorID); a == nil || a.HP <= 0 {
		return ErrActorFallen
	}
	if r.Round != 0 {
		return ErrAlreadyAdvanced
	}
	if r.LeaderID != actorID {
		return ErrLeaderOnly
	}
	if _, err := s.resetAll(ctx, r, actorID); err != nil {
		return err
	}
	r.Round++
	return nil
}

// move is _susumu (vs_dungeon.cgi:74–104). The limit rejects before any
// state or RNG changes; a wall sets the actor's face and dispatches the wall event.
func (s *RunService) move(ctx context.Context, r *Run, actorID string, dir Direction) (runhost.Effects, error) {
	d, floor, err := s.admitMap(r, actorID)
	if err != nil {
		return runhost.Effects{}, err
	}
	if r.Round >= r.RoundLimit {
		return runhost.Effects{}, ErrMovementExhausted
	}
	x, y := r.PosX, r.PosY
	switch dir {
	case DirectionNorth:
		y--
	case DirectionSouth:
		y++
	case DirectionEast:
		x++
	case DirectionWest:
		x--
	default:
		return runhost.Effects{}, ErrInvalidDirection
	}
	if x < 0 || x >= floor.Width || y < 0 || y >= floor.Height || floor.Grid[y][x] == cellWall {
		return s.bumpWall(r, actorID, floor), nil
	}
	if w, ok := floor.event(floor.Grid[y][x]).action.(conditionalWall); ok {
		if closed, err := w.closed(r); err != nil {
			return runhost.Effects{}, err
		} else if closed {
			return s.bumpWall(r, actorID, floor), nil
		}
	}
	actor, err := s.resetAll(ctx, r, actorID)
	if err != nil {
		return runhost.Effects{}, err
	}
	r.Battle.Fields.ResetFloor()
	r.DiscardEncounter()
	n := s.nativeStep(ctx, r, d, floor, actor, x, y)
	r.Round++
	n.tell(runhost.LoggedNarration{Kind: NarrateStep, Actor: n.quest(), Name: string(dir)})
	if err := floor.event(n.cell).action.apply(n); err != nil {
		return runhost.Effects{}, err
	}
	return runhost.Effects{NPCComment: true, ResponseDisabled: true, ResponseNarration: n.found, WallBump: n.wallFace}, s.applyStep(ctx, r, n)
}

func (s *RunService) bumpWall(r *Run, actorID string, floor Floor) runhost.Effects {
	face := bumpFace(r.Actor(actorID), s.cfg.RNG)
	if ev, ok := floor.event(cellWall).action.(scatterEvent); ok {
		r.PosX, r.PosY = ev.landing(s.cfg.RNG)
	}
	return runhost.Effects{WallBump: face, ResponseDisabled: true}
}

// mine is map16's さいくつ at the active site: it spends no round, ignores
// the limit and resets no one (map/16/1.cgi:37–77). A depleted site accepts
// the command with no draw and no change.
func (s *RunService) mine(ctx context.Context, r *Run, actorID string) (runhost.Effects, error) {
	d, floor, err := s.admitMap(r, actorID)
	if err != nil {
		return runhost.Effects{}, err
	}
	st, err := decodeMapState[map16State](r.MapState, "map16")
	if err != nil {
		return runhost.Effects{}, err
	}
	if floor.mine == nil || st.Site == "" {
		return runhost.Effects{}, ErrNoMiningSite
	}
	actor, err := s.cfg.Characters.FindByID(ctx, actorID)
	if err != nil {
		return runhost.Effects{}, err
	}
	n := s.nativeStep(ctx, r, d, floor, actor, r.PosX, r.PosY)
	if st.depleted(st.Site) {
		n.say(NarrateMineDepleted)
	} else if err := floor.mine.apply(n); err != nil {
		return runhost.Effects{}, err
	}
	return runhost.Effects{NPCComment: true, ResponseNarration: n.found}, s.applyStep(ctx, r, n)
}

// canMine reports that the map16 site under the party is active; depletion
// is not disclosed.
func (s *RunService) canMine(r *Run) bool {
	_, floor, err := s.floor(r)
	if err != nil || floor.mine == nil {
		return false
	}
	st, err := decodeMapState[map16State](r.MapState, "map16")
	return err == nil && st.Site != ""
}

// admitMap admits a living member's map command after the first advance
// while no living enemy or unopened chest remains.
func (s *RunService) admitMap(r *Run, actorID string) (Dungeon, Floor, error) {
	if a := r.Actor(actorID); a == nil || a.HP <= 0 {
		return Dungeon{}, Floor{}, ErrActorFallen
	}
	if r.Round < 1 {
		return Dungeon{}, Floor{}, ErrNotStarted
	}
	if r.blocked() {
		return Dungeon{}, Floor{}, ErrCombatActive
	}
	return s.floor(r)
}

// floor resolves the layout saved on a run.
func (s *RunService) floor(r *Run) (Dungeon, Floor, error) {
	d, ok := s.dungeons[r.Admission.StageID]
	if !ok {
		return Dungeon{}, Floor{}, ErrDungeonNotFound
	}
	if r.MapVariant < 1 || r.MapVariant > len(d.Variants) {
		return d, Floor{}, errInvalidFloor
	}
	return d, d.Variants[r.MapVariant-1], nil
}

// resetAll is reset_status_all on the locked run, item 188's revival pass
// included (_battle.cgi:1404–1440), and returns the requester's record.
func (s *RunService) resetAll(ctx context.Context, r *Run, actorID string) (corecharacter.Character, error) {
	requester, err := s.cfg.Characters.FindByID(ctx, actorID)
	if err != nil {
		return requester, err
	}
	reset, err := r.ResetContext(ctx, actorID, &requester.Level)
	if err != nil {
		return requester, err
	}
	return requester, battle.ResetAll(&r.Battle, &reset, s.cfg.RNG)
}

// eachAlly calls fn for every non-enemy actor in member order, fallen included (legacy @partys).
func (r *Run) eachAlly(fn func(*corebattle.LifetimeActor)) {
	for i := range r.Battle.Actors {
		if a := &r.Battle.Actors[i]; !slices.Contains(r.Enemies, a.ID) {
			fn(a)
		}
	}
}

func (s *RunService) nativeStep(ctx context.Context, r *Run, d Dungeon, floor Floor, actor corecharacter.Character, x, y int) *nativeStep {
	prevX, prevY := r.PosX, r.PosY
	r.PosX, r.PosY = x, y
	cell := floor.Grid[y][x]
	key := floor.event(cell).stateKey(cell, x, y)
	return &nativeStep{
		run: r, actor: &actor, dungeon: d, floor: floor,
		cell: cell, prevX: prevX, prevY: prevY, rng: s.cfg.RNG, now: s.cfg.Clock.Now().UTC(),
		key: key, consumed: slices.Contains(r.ConsumedEvents, key),
		loginMessage: func() (string, error) {
			if s.cfg.LoginMessage == nil {
				return "", nil
			}
			return s.cfg.LoginMessage(ctx, actor.ID)
		},
	}
}

// applyStep finishes port-backed and post-spawn work for one dispatched event:
// chest placement, the actor's wallet, spawned enemies and the special boss field.
// Combat is never resolved here.
func (s *RunService) applyStep(ctx context.Context, r *Run, n *nativeStep) error {
	if n.treasure != nil && n.treasure.count > 0 {
		if err := s.placeTreasure(ctx, r, n.actor.ID, *n.treasure, n.treasure.count); err != nil {
			return err
		}
	}
	if n.wallet != 0 {
		c, err := s.cfg.Characters.FindByID(ctx, n.actor.ID)
		if err != nil {
			return err
		}
		c.AdjustMoney(n.wallet)
		if err := s.cfg.Characters.Update(ctx, c); err != nil {
			return err
		}
	}
	if b := n.battle; b != nil {
		r.spawn(b.enemies)
		if b.phantomLord != "" {
			spawned := r.Enemies[len(r.Enemies)-len(b.enemies):]
			r.Phantom = &runhost.PhantomRoster{}
			for i, a := range b.enemies {
				if a.EncounterIdentity == b.phantomLord {
					r.Phantom.Target = spawned[i]
				} else {
					r.Phantom.Copies = append(r.Phantom.Copies, spawned[i])
				}
			}
		}
		if b.specialField {
			reset, err := r.ResetContext(ctx, n.actor.ID, &n.actor.Level)
			if err != nil {
				return err
			}
			return r.Battle.ApplySpecialBossField(&reset, s.cfg.RNG)
		}
	}
	return nil
}

// spawn enters an event's rolled group into the room's explicit combat.
func (r *Run) spawn(enemies []corebattle.LifetimeActor) {
	for i, a := range enemies {
		a.ID = fmt.Sprintf("%s-r%d-v%d-%d", r.ID, r.Round, r.Version+1, i)
		if i < stagedata.MaxEncounterEnemies {
			a.EncounterIdentity += string(rune('A' + i))
		}
		a.BaseStats.Attack, a.BaseStats.Defense, a.BaseStats.Agility = a.Attack, a.Defense, a.Agility
		a.TeamID = enemyTeamID
		r.Battle.Actors = append(r.Battle.Actors, a)
		r.Enemies = append(r.Enemies, a.ID)
	}
}
