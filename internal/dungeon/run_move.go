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
	exp := r.exploration()
	if x < 0 || x >= floor.Width || y < 0 || y >= floor.Height || floor.Grid[y][x] == cellWall {
		return s.bumpWall(r, actorID, floor), nil
	}
	if w, ok := floor.event(floor.Grid[y][x]).action.(conditionalWall); ok {
		if closed, err := w.closed(exp); err != nil {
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
	n := s.nativeStep(r, d, floor, actor, x, y)
	n.step.RoundDelta = 1
	if err := floor.event(n.cell).action.apply(n); err != nil {
		return runhost.Effects{}, err
	}
	return runhost.Effects{}, s.applyStep(ctx, r, n)
}

func (s *RunService) bumpWall(r *Run, actorID string, floor Floor) runhost.Effects {
	faces := [...]string{"＞＜", "＞o＜", "＞_＜", "＝.＝", "×_×", "×o×", "×.×", "‾◇‾;", "‾□‾;"}
	actor := r.Actor(actorID)
	// The expression replaces the mover's state in the original (vs_dungeon.cgi:89).
	actor.Status = ""
	actor.Face = faces[s.cfg.RNG.Intn(len(faces))]
	if ev, ok := floor.event(cellWall).action.(scatterEvent); ok {
		r.PosX, r.PosY = ev.landing(s.cfg.RNG)
	}
	return runhost.Effects{WallBump: &runhost.WallBump{ActorName: actor.Name, Face: actor.Face}}
}

// mine is map16's さいくつ at the active site: it spends no round, ignores
// the limit and resets no one (map/16/1.cgi:37–77). A depleted site accepts
// the command with no draw and no change.
func (s *RunService) mine(ctx context.Context, r *Run, actorID string) error {
	d, floor, err := s.admitMap(r, actorID)
	if err != nil {
		return err
	}
	st, err := decodeMapState[map16State](r.MapState, "map16")
	if err != nil {
		return err
	}
	if floor.mine == nil || st.Site == "" {
		return ErrNoMiningSite
	}
	if st.depleted(st.Site) {
		return nil
	}
	actor, err := s.cfg.Characters.FindByID(ctx, actorID)
	if err != nil {
		return err
	}
	n := s.nativeStep(r, d, floor, actor, r.PosX, r.PosY)
	if err := floor.mine.apply(n); err != nil {
		return err
	}
	return s.applyStep(ctx, r, n)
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
	reset, err := r.ResetContext(actorID, &requester.Level)
	if err != nil {
		return requester, err
	}
	return requester, battle.ResetAll(&r.Battle, &reset, s.cfg.RNG)
}

// exploration is the map events' view of the run: the saved header and
// legacy @partys, every non-enemy actor in member order, fallen included.
// shortcut: events still read the Valkey engine's ActiveExpedition; read the
// run directly once #2890 deletes that engine.
func (r *Run) exploration() *ActiveExpedition {
	exp := &ActiveExpedition{
		ID: r.ID, CharacterID: r.LeaderID, DungeonID: r.Admission.StageID, MapVariant: r.MapVariant,
		PosX: r.PosX, PosY: r.PosY, Round: r.Round, RoundLimit: r.RoundLimit,
		ConsumedEvents: slices.Clone(r.ConsumedEvents), MapState: r.MapState, Status: StatusExploring,
	}
	for _, a := range r.Battle.Actors {
		if slices.Contains(r.Enemies, a.ID) {
			continue
		}
		exp.Members = append(exp.Members, ExpeditionMember{
			CharacterID: a.ID, Name: a.Name, JobID: a.Jobs.JobID, CurrentHP: a.HP, MaxHP: a.MaxHP,
			CurrentMP: a.MP, MaxMP: a.MaxMP, ItemIDs: slices.Clone(a.ItemDefinitionIDs), mpKnown: true, itemsKnown: true,
		})
		if a.ID == r.LeaderID {
			exp.CurrentHP = a.HP
		}
	}
	return exp
}

func (s *RunService) nativeStep(r *Run, d Dungeon, floor Floor, actor corecharacter.Character, x, y int) *nativeStep {
	exp := r.exploration()
	cell := floor.Grid[y][x]
	key := floor.event(cell).stateKey(cell, x, y)
	return &nativeStep{
		exp: exp, leader: &corecharacter.Character{ID: r.LeaderID}, actor: &actor, dungeon: d, floor: floor,
		cell: cell, rng: s.cfg.RNG, key: key, consumed: slices.Contains(exp.ConsumedEvents, key),
		step: StepParams{NewX: x, NewY: y, Now: s.cfg.Clock.Now().UTC()},
	}
}

// applyStep saves one dispatched event into the run: header, flags, map
// state, the party's HP/MP and status changes, the actor's wallet, the run's
// default field, a treasure's chests and an encounter's enemies with the
// special boss field.
// Combat is never resolved here.
func (s *RunService) applyStep(ctx context.Context, r *Run, n *nativeStep) error {
	st := n.step
	if st.MapVariant != 0 {
		r.MapVariant, r.RoundLimit = st.MapVariant, st.RoundLimit
	}
	r.PosX, r.PosY = st.NewX, st.NewY
	r.Round += st.RoundDelta
	// A keyed encounter's event is spent when it spawns (event_B, vs_dungeon.cgi:109).
	for _, key := range []string{st.EventKey, n.battleKey()} {
		if key != "" && !slices.Contains(r.ConsumedEvents, key) {
			r.ConsumedEvents = append(r.ConsumedEvents, key)
		}
	}
	if st.MapState != nil {
		r.MapState = st.MapState
	}
	for id, d := range st.MemberHPDeltas {
		if a := r.Actor(id); a != nil {
			a.HP = min(max(a.HP+d, 0), max(a.MaxHP, a.HP))
		}
	}
	for id, d := range st.MemberMPDeltas {
		if a := r.Actor(id); a != nil {
			a.MP = min(max(a.MP+d, 0), max(a.MaxMP, a.MP))
		}
	}
	if enc := st.Encounter; enc != nil && enc.EventType == EventTreasure {
		t := nativeTreasure{}
		if n.treasure != nil {
			t = *n.treasure
		}
		if err := s.placeTreasure(ctx, r, n.actor.ID, t, len(enc.Chests)); err != nil {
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
	if n.status != "" {
		for i := range r.Battle.Actors {
			if a := &r.Battle.Actors[i]; !slices.Contains(r.Enemies, a.ID) {
				a.Status = n.status
			}
		}
	}
	if n.defaultField != "" {
		r.Battle.Fields.Default = n.defaultField
	}
	if b := n.battle; b != nil {
		r.spawn(b.enemies)
		if b.specialField {
			reset, err := r.ResetContext(n.actor.ID, &n.actor.Level)
			if err != nil {
				return err
			}
			return r.Battle.ApplySpecialBossField(&reset, s.cfg.RNG)
		}
	}
	return nil
}

// spawn enters an event's rolled group into the room's explicit combat.
func (r *Run) spawn(enemies []DungeonMonster) {
	for i, m := range enemies {
		a := m.payload()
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

// payload is m's combat actor: the source or rolled stats with legacy
// defaults, unscaled.
func (m DungeonMonster) payload() corebattle.LifetimeActor {
	a := *enemyCombat(corebattle.LifetimeActor{})
	if m.combat != nil {
		a = m.combat.Clone()
	}
	a.ID, a.Name, a.EncounterIdentity = m.ID, m.Name, m.ID
	a.HP, a.Attack, a.Defense, a.Agility = m.HP, m.Attack, m.Defense, m.Agility
	a.ExperienceReward, a.GoldReward = m.ExpReward, m.GoldReward
	a.NPC = true
	if a.Gear == nil {
		a.Gear = &corebattle.BattleGearStats{}
	}
	return a
}

func (n *nativeStep) battleKey() string {
	if n.battle == nil {
		return ""
	}
	return n.battle.key
}
