package battle

import (
	"slices"

	"github.com/witchcraze/party2re/internal/core/random"
)

// The curse uses one fixed roster for all waves. Only the following action
// drops fallen opponents from its target pool (_npc_action.cgi:116–137).
func (s *LifetimeState) finishCurse(f *CallbackContext) {
	s.actor(f.ActorID).Curse = 0
	f.EnemyIDs = slices.DeleteFunc(f.EnemyIDs, func(id string) bool {
		if s.actor(id).HP > 0 {
			return false
		}
		f.MemberOnlyIDs = append(f.MemberOnlyIDs, id)
		return true
	})
	f.Damage.TargetContext = f.TargetContext
	if f.Defeat != nil {
		f.Defeat.TargetContext = f.TargetContext
	}
}

func (s *LifetimeState) releaseCurse(f *CallbackContext, rng random.Generator) error {
	c, restore := s.ownNPCDamage(f)
	defer restore()
	for range s.actor(c.ActorID).Curse {
		s.Narrate(Narration{Kind: NarrateCurseReleased, Actor: c.ActorID})
		if _, err := s.ApplyAreaDamage(c, 400, CategoryUntyped, true, rng); err != nil {
			return err
		}
	}
	s.Narrate(Narration{Kind: NarrateCurseEnded})
	s.finishCurse(f)
	return nil
}

func (s *LifetimeState) absorbingPharaoh(c TargetContext) *LifetimeActor {
	if hasAbility(s.actor(c.ActorID).Abilities, "specter") {
		for _, id := range c.PartyIDs {
			if a := s.actor(id); id != c.ActorID && hasAbility(a.Abilities, "pharaoh") {
				return a
			}
		}
	}
	return nil
}

func (a *LifetimeActor) consumeSpecter() {
	a.HP, a.Temporary, a.Extended, a.ExtendedTurns = 0, "", "", 0
}

var specterStats = [...]BattleStat{StatAttack, StatDefense, StatAgility}

func (s *LifetimeState) absorbSpecter(c *EquipmentTailContext, rng random.Generator) error {
	ally := s.absorbingPharaoh(c.TargetContext)
	if ally == nil {
		return nil
	}
	if c.Defeat == nil {
		return ErrUnsupportedEffect
	}
	s.Narrate(Narration{Kind: NarrateSpecterAbsorbed, Actor: c.ActorID, Target: ally.ID})
	ally.Status = ""
	stat := specterStats[int(rng.Float64()*3)]
	if _, err := s.ApplyStatUp(&c.EffectContext, controlEffect(ally.ID, 1, CategoryUntyped), stat, rng); err != nil {
		return err
	}
	heal := float64(700 + int(rng.Float64()*200))
	if _, err := s.ApplyHealing(&c.EffectContext, controlEffect(ally.ID, heal, CategoryUntyped), rng); err != nil {
		return err
	}
	s.actor(c.ActorID).consumeSpecter()
	_, err := s.ApplyDefeat(c.Defeat, c.ActorID, rng)
	return err
}
