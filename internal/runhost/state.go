package runhost

import (
	"slices"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

func (r *State) Actor(id string) *corebattle.LifetimeActor {
	return findActor(r.Battle.Actors, id)
}

// Watching reports a former member job96's あやつる turned into a puppet: it
// keeps observing the run as a non-member until にげる (_battle.cgi:654–665).
func (r *State) Watching(actor string) bool {
	return r.Recipients[actor].Disposition == "puppet"
}

// Enrolled reports whether actor's enrollment is this run: a member or a watcher.
func (r *State) Enrolled(actor string) bool {
	_, ok := r.Recipients[actor]
	return ok && (slices.Contains(r.Roster, actor) || r.Watching(actor))
}

// unsealingParty is the run's party at a treasure creation (legacy @partys):
// every non-enemy actor, leader first, players with their battle-row rewards.
func (r *State) unsealingParty(legacyRewardSources map[string]corecharacter.Character) []corebattle.LifetimeActor {
	var party []corebattle.LifetimeActor
	for _, a := range r.Battle.Actors {
		if slices.Contains(r.Enemies, a.ID) {
			continue
		}
		a = a.Clone()
		if c, ok := legacyRewardSources[a.ID]; ok {
			a.ExperienceReward, a.GoldReward = c.BattleRowRewards()
		}
		if a.ID == r.LeaderID {
			party = slices.Insert(party, 0, a)
		} else {
			party = append(party, a)
		}
	}
	return party
}

// Ready rejects an actor whose action interval has not elapsed at now.
func (r *State) Ready(actor string, now time.Time) error {
	if now.Before(r.LastActions[actor].Add(time.Duration(r.Admission.Speed) * time.Second)) {
		return ErrCooldown
	}
	return nil
}

// frameEnemies are the candidates for team's enemy frame: the encounter, or
// every other team's member in member order under Teams.
func (r *State) frameEnemies(team string) []string {
	if !r.Teams {
		return r.Enemies
	}
	var ids []string
	for _, a := range r.Battle.Actors {
		if a.TeamID != team {
			ids = append(ids, a.ID)
		}
	}
	return ids
}

// LivingEnemies uses persisted encounter membership, never coordinate-derived IDs.
func (r *State) LivingEnemies() bool {
	for _, box := range r.Boxes {
		if box.IsUnopened() {
			return true
		}
	}
	for _, id := range r.Enemies {
		if a := r.Actor(id); a != nil && a.HP > 0 {
			return true
		}
	}
	return false
}

// PruneFallenNPCs is write_member's save boundary: fallen NPCs and helpers leave
// the room, fallen real players keep their place (_battle.cgi:516–523).
func (r *State) PruneFallenNPCs(actorID string) {
	frame := corebattle.TargetContext{ActorID: actorID}
	r.Battle.PruneRoster(&frame)
	r.Enemies = slices.DeleteFunc(r.Enemies, func(id string) bool {
		if r.Actor(id) != nil {
			return false
		}
		delete(r.LastActions, id)
		return true
	})
}

// DiscardEncounter removes the current enemies, their timing and any boxes.
func (r *State) DiscardEncounter() {
	for _, id := range r.Enemies {
		delete(r.LastActions, id)
	}
	r.Battle.Actors = slices.DeleteFunc(r.Battle.Actors, func(a corebattle.LifetimeActor) bool { return slices.Contains(r.Enemies, a.ID) })
	r.Enemies = nil
	r.Boxes = nil
	r.Phantom = nil
}

// phantomFrame supplies the redirect while the target and at least one of
// its phantoms are on frame's enemy side; the field check stays in core.
func (r *State) phantomFrame(frame *corebattle.TargetContext) {
	if r.Phantom == nil || !slices.Contains(frame.EnemyIDs, r.Phantom.Target) {
		return
	}
	for _, id := range r.Phantom.Copies {
		if slices.Contains(frame.EnemyIDs, id) {
			frame.PhantomEnemyIDs = append(frame.PhantomEnemyIDs, id)
		}
	}
	if len(frame.PhantomEnemyIDs) > 0 {
		frame.PhantomTargetID = r.Phantom.Target
	}
}

func findActor(actors []corebattle.LifetimeActor, id string) *corebattle.LifetimeActor {
	for i := range actors {
		if actors[i].ID == id {
			return &actors[i]
		}
	}
	return nil
}

func Reward(e Earnings) corebattle.Reward {
	return corebattle.Reward{Experience: e.EXP, Currency: e.Gold, Crystals: e.Crystals}
}
