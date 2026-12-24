package battle

import "github.com/witchcraze/party2re/internal/core/random"

// SongDanceDrainContext shares operation counters and effect ports. Rebuild
// runtime hooks from saved facts; Arguments belong to the invocation frame.
type SongDanceDrainContext struct {
	DamageContext
	Arguments
	Status *StatusContext
}

// ApplySongDanceDrain executes intrinsic bodies only. Ordinary listed charges
// and random/delegated cost handling remain with the invocation/consumer owner.
func (s *LifetimeState) ApplySongDanceDrain(c *SongDanceDrainContext, id string, rng random.Generator) error {
	if err := s.validateTargetContext(c.TargetContext, rng); err != nil {
		return err
	}
	if s.applyExactSongDanceDrain(c, id) {
		return nil
	}
	defer s.ownTargetResources(&c.EffectContext)()
	switch id {
	case "job-13-entry-0":
		_, err := s.ApplyPartyStat(&c.EffectContext, .25, CategorySong, StatMP, true, rng)
		return err
	case "job-13-entry-1", "job-14-entry-6":
		power, category := 30.0, CategorySong
		if id == "job-14-entry-6" {
			power, category = 140, CategoryDance
		}
		_, err := s.ApplyPartyHealing(&c.EffectContext, power, category, rng)
		return err
	case "job-13-entry-3", "job-13-entry-5":
		coefficient, stat := .4, StatDefense
		if id == "job-13-entry-5" {
			coefficient, stat = .6, StatAttack
		}
		_, err := s.ApplyPartyStat(&c.EffectContext, coefficient, CategorySong, stat, false, rng)
		return err
	case "job-14-entry-0":
		_, err := s.ApplyStatUp(&c.EffectContext, controlEffect(c.ActorID, .4, CategoryDance), StatAgility, rng)
		return err
	case "job-14-entry-1":
		_, err := s.ApplyStatDown(&c.EffectContext, controlEffect(c.shift(), .4, CategoryDance), StatMP, rng)
		return err
	case "job-14-entry-3":
		_, err := s.ApplyAreaDamage(&c.DamageContext, float64(s.actor(c.ActorID).Attack)*.8, CategoryPhysical, false, rng)
		return err
	case "job-14-entry-5":
		count := 2 + int(rng.Float64()*3)
		for range count {
			a := s.actor(c.ActorID)
			if a.HP <= 0 {
				break
			}
			if _, err := s.ApplyDamage(&c.DamageContext, controlEffect("", float64(a.Attack)*.8, CategoryDance), rng); err != nil {
				return err
			}
		}
		return nil
	case "job-20-entry-1", "job-20-entry-6":
		coefficient, recovery := .9, .1
		if id == "job-20-entry-6" {
			coefficient, recovery = 1.7, .5
		}
		hit, err := s.ApplyDamage(&c.DamageContext, controlEffect(c.shift(), float64(s.actor(c.ActorID).Attack)*coefficient, CategoryPhysical), rng)
		if err != nil || !hit.Returned || hit.TargetID == "" {
			return err
		}
		e := controlEffect(c.ActorID, float64(int(float64(hit.Amount)*recovery)), CategoryPhysical)
		if id == "job-20-entry-1" {
			_, err = s.ApplyMPHealing(&c.EffectContext, e, rng)
		} else {
			_, err = s.ApplyHealing(&c.EffectContext, e, rng)
		}
		return err
	default:
		return withStatusContext(&c.EffectContext, c.Status, func(sc *StatusContext) error {
			var err error
			switch id {
			case "job-13-entry-2":
				_, err = s.ApplyPartyCure(sc, controlSymbol("", StatusSleep, CategorySong), rng)
			case "job-13-entry-4":
				_, err = s.ApplyAreaStatus(sc, controlSymbol("", StatusSleep, CategorySong), 50, false, false, rng)
			case "job-20-entry-0":
				_, err = s.ApplyStatus(sc, controlSymbol(c.shift(), StatusDofuu, CategoryDance), 85, false, false, rng)
			case "job-20-entry-3":
				_, err = s.ApplyAreaStatus(sc, controlSymbol("", StatusSleep, CategoryBreath), 35, false, false, rng)
			case "job-20-entry-4":
				_, err = s.ApplyAreaStatus(sc, controlSymbol("", StatusConfusion, CategoryDance), 60, false, false, rng)
			case "job-20-entry-5":
				_, err = s.ApplyAreaStatus(sc, controlSymbol("", "instant_death", CategoryDance), 17, false, true, rng)
			default:
				err = ErrUnsupportedEffect
			}
			return err
		})
	}
}

// applyExactSongDanceDrain applies the deterministic bodies; false leaves the
// entry to the general executor. Neither body has a category/living caster guard.
func (s *LifetimeState) applyExactSongDanceDrain(c *SongDanceDrainContext, id string) bool {
	switch id {
	case "job-14-entry-2":
		s.actor(c.ActorID).Temporary = TemporaryDeflect
		s.Narrate(Narration{Kind: NarrateParryStance, Target: c.ActorID})
	case "job-20-entry-2":
		// Source20.2 omits the magic-seal check present in guardian17.2.
		for _, target := range c.PartyIDs {
			if t := s.actor(target); t.HP > 0 {
				t.Temporary = TemporaryReduceMagic
				s.Narrate(Narration{Kind: NarrateMagicLight, Target: target})
			}
		}
	default:
		return false
	}
	return true
}
