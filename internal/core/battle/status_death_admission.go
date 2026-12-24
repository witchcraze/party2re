package battle

import (
	"math"
	"slices"

	"github.com/witchcraze/party2re/internal/core/random"
)

// Keep helper recovery attached to its original recipient across one-pass
// temporary and field redirects; the redirected target does not absorb again.
func (s *LifetimeState) statusTargetCandidates(c *DamageContext, e TargetEffect) ([]TargetResolution, error) {
	var candidates []TargetResolution
	for _, id := range s.damageInitialTargetIDs(c, e) {
		effects := []TargetEffect{e}
		effects[0].TargetID = id
		recoveries := []TargetResolution{{}}
		if s.actor(c.ActorID).Temporary != TemporaryPhantom {
			effects = s.temporaryTargetCandidates(c.TargetContext, e, []string{id}, nil)
			if s.actor(id).Temporary == TemporaryAbsorbMagic && e.Category == CategoryMagic {
				recoveries = nil
				draws := []float64{0, math.Nextafter(1, 0)}
				for i := 0; i < 20; i++ {
					draws = append(draws, (float64(i)+.5)/20)
				}
				for _, draw := range draws {
					incoming := e
					incoming.TargetID = id
					r, err := s.ResolveTemporary(c.TargetContext, incoming, resetBoundary(draw))
					if err != nil {
						return nil, err
					}
					recoveries = append(recoveries, TargetResolution{MPRecoveryTarget: r.MPRecoveryTarget, MPRecovery: r.MPRecovery})
				}
			}
		}
		for _, effect := range s.phantomTargetCandidates(c.TargetContext, effects) {
			for _, recovery := range recoveries {
				recovery.TargetEffect = effect
				candidates = append(candidates, recovery)
			}
		}
	}
	return candidates, nil
}

// controlTargets lists the possible picks, with "" when the check can fail.
func (s *LifetimeState) controlTargets(c *DamageContext, e TargetEffect) ([]string, error) {
	a := s.actor(c.ActorID)
	converted, _, err := a.ConvertEnemyCategory(c.TargetContext, e)
	if err != nil {
		return nil, err
	}
	var ids []string
	if len(c.EnemyIDs) > 0 {
		for _, candidate := range s.damageCandidates(c, converted) {
			if !slices.Contains(ids, candidate.TargetID) {
				ids = append(ids, candidate.TargetID)
			}
		}
	}
	unresolved := len(c.EnemyIDs) == 0 || a.categorySealed(converted.Category)
	if a.Status != StatusConfusion {
		if t := s.actor(e.TargetID); t != nil && t.TeamID != a.TeamID {
			unresolved = unresolved || t.HP <= 0
		} else {
			for _, target := range c.EnemyIDs {
				unresolved = unresolved || s.actor(target).HP <= 0
			}
		}
	}
	if unresolved {
		ids = append(ids, "")
	}
	return ids, nil
}

// foldFallenStats clears the stats of fallen members but the actor. No later hit
// or death reads them, while item159 alone leaves each with eight variants.
func (s *LifetimeState) foldFallenStats(actorID string) {
	for i := range s.Actors {
		if a := &s.Actors[i]; a.HP <= 0 && a.ID != actorID {
			a.Attack, a.Defense, a.Agility = 0, 0, 0
		}
	}
}

// Each possible recipient keeps its own continuation. Combining mutually
// exclusive hits would invent deaths; dropping survivors loses later lethal hits.
// followed also projects the last reward/field tail before an enclosing effect.
func (s *LifetimeState) projectAreaDeath(c *StatusContext, e TargetEffect, chance float64, bypass, followed bool, rng random.Generator) ([]LifetimeState, error) {
	return s.projectDeathTargets(c, e, chance, bypass, followed, c.EnemyIDs, rng)
}

// An enclosing mixed loop can project one death helper with the full target
// context intact, then continue with a different kind of effect.
func (s *LifetimeState) projectDeathTargets(c *StatusContext, e TargetEffect, chance float64, bypass, followed bool, ids []string, rng random.Generator) ([]LifetimeState, error) {
	p := s.defeatCopy()
	converted, _, err := p.actor(c.ActorID).ConvertEnemyCategory(c.TargetContext, e)
	if err != nil {
		return nil, err
	}
	if p.actor(c.ActorID).categorySealed(converted.Category) {
		p.actor(c.ActorID).Status = ""
	}
	states := []LifetimeState{p}
	for index, id := range ids {
		e.TargetID = id
		var next []LifetimeState
		for _, state := range states {
			if err := state.ValidateStatus(c, e, chance, bypass, true, rng); err != nil {
				return nil, err
			}
			converted, _, err := state.actor(c.ActorID).ConvertEnemyCategory(c.TargetContext, e)
			if err != nil {
				return nil, err
			}
			candidates, err := state.statusTargetCandidates(&DamageContext{EffectContext: c.EffectContext}, converted)
			if err != nil {
				return nil, err
			}
			// A failed death roll still retains the resolved helper's recovery.
			// Only an unresolved helper can continue without those resource facts.
			if len(candidates) == 0 || state.actor(c.ActorID).categorySealed(converted.Category) {
				next = appendDefeatState(next, state)
			}
			for _, candidate := range candidates {
				p := state.defeatCopy()
				t := p.actor(candidate.TargetID)
				applyStatusResources(&p, candidate)
				next = appendDefeatState(next, p)
				if t.HP <= 0 || candidate.Payload.Symbol == "" || statusImmune(t, bypass, true, p.Fields.Current()) {
					continue
				}
				child := *c.Defeat
				child.TargetContext = c.TargetContext
				continuations, err := p.projectDefeatContinuation(&child, t.ID, rng, false, followed || index+1 < len(ids))
				if err != nil {
					return nil, err
				}
				for _, continuation := range continuations {
					continuation.foldFallenStats(c.ActorID)
					next = appendDefeatState(next, continuation)
				}
			}
		}
		states = next
	}
	return states, nil
}
