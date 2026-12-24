package battle

import (
	"strings"

	"github.com/witchcraze/party2re/internal/core/random"
)

// LateBreathSongContext freezes BurnStrike at table construction. Book power
// classifies the actor's battle hand when it runs; an unknown hand rejects it.
type LateBreathSongContext struct {
	DamageContext
	Arguments
	BurnStrike bool
	Death      *StatusContext
}

// heldBook is the actor's current book class; ok is false for an unknown hand.
func (a *LifetimeActor) heldBook() (kind string, ok bool) {
	if a == nil || a.HeldToolID == nil {
		return "", false
	}
	return heldBookKind(*a.HeldToolID), true
}

// LateBreathSongBurn uses the requester's gender, independently of the actor's
// original job. Save the result with frozen command input before fields change.
func (a LifetimeActor) LateBreathSongBurn(field, requesterGender string) bool {
	return field == "burn" && strings.Contains(a.Icon, nativeFormIcon("job-84-ex", requesterGender))
}

func (s *LifetimeState) lateSongDamage(c *LateBreathSongContext, id, target string) TargetEffect {
	a := s.actor(c.ActorID)
	switch id {
	case "job-84-entry-1":
		return dualAgilityEffect(target, 140, CategoryBreath, true)
	case "job-84-entry-2":
		coefficient := 2.0
		if c.BurnStrike {
			coefficient = 2.5
		}
		return dualAgilityEffect(target, float64(a.Attack)*coefficient, CategoryPhysical, false)
	case "job-85-entry-4":
		power := 100.0
		if t := s.actor(target); t != nil && t.Status == StatusSabaku {
			power = 700
		}
		return dualAgilityEffect(target, power, CategorySong, true)
	default:
		coefficient := .2
		switch book, _ := a.heldBook(); book {
		case "ordinary":
			coefficient = .4
		case "forbidden":
			coefficient = .75
		}
		return dualAgilityEffect(target, float64(a.MaxMP)*coefficient, CategoryMagic, true)
	}
}

// applyManaRitual is the shared intrinsic HP-to-MP body of source75.4/85.0.
func (s *LifetimeState) applyManaRitual(c *EffectContext, rng random.Generator) error {
	a := s.actor(c.ActorID)
	spent := min(int(float64(a.MaxHP)*.3*(.9+rng.Float64()*.3)), a.HP-1)
	a.HP -= spent
	s.Narrate(Narration{Kind: NarrateHPOffered, Actor: a.ID, Amount: spent})
	_, err := s.ApplyMPHealing(c, controlEffect(a.ID, float64(spent)*.4+5, CategoryUntyped), rng)
	return err
}

// ApplyLateBreathSong executes intrinsic bodies without ordinary MP costs.
func (s *LifetimeState) ApplyLateBreathSong(c *LateBreathSongContext, id string, rng random.Generator) error {
	if err := s.validateTargetContext(c.TargetContext, rng); err != nil {
		return err
	}
	if s.applyExactLateBreathSong(c, id) {
		return nil
	}
	defer s.ownTargetResources(&c.EffectContext)()
	a := s.actor(c.ActorID)
	switch id {
	case "job-84-entry-1", "job-84-entry-2", "job-86-entry-4":
		book, ok := a.heldBook()
		if id == "job-86-entry-4" && !ok {
			return ErrUnsupportedEffect
		}
		e := s.lateSongDamage(c, id, c.shift())
		_, err := s.ApplyDamage(&c.DamageContext, e, rng)
		if err == nil && id == "job-86-entry-4" && book == "forbidden" {
			_, err = s.ApplyRecoil(&c.EffectContext, &c.End, e.Payload.Number*.2, rng)
		}
		return err
	case "job-84-entry-3":
		allowed, err := s.checkCategorySeal(a, CategoryDance, rng)
		if err != nil || !allowed {
			return err
		}
		r, err := s.ResolvePartyTarget(c.TargetContext, controlSymbol(c.shift(), "passion", CategoryUntyped), rng)
		if err != nil {
			return err
		}
		c.targetResources(r)
		if err := s.statTension(&c.EffectContext, a, false, rng); err != nil {
			return err
		}
		if r.TargetID != a.ID {
			return s.statTension(&c.EffectContext, s.actor(r.TargetID), false, rng)
		}
	case "job-85-entry-0":
		return s.applyManaRitual(&c.EffectContext, rng)
	case "job-85-entry-1":
		return withStatusContext(&c.EffectContext, c.Death, func(sc *StatusContext) error {
			_, err := s.ApplyAreaStatus(sc, controlSymbol("", "instant_death", CategorySong), 18, false, true, rng)
			return err
		})
	case "job-85-entry-3", "job-85-entry-4":
		r, err := s.ResolveEnemyTarget(c.TargetContext, controlSymbol(c.shift(), StatusSabaku, CategorySong), rng)
		if err != nil {
			return err
		}
		c.targetResources(r)
		if id == "job-85-entry-3" {
			if !r.Resolved {
				return nil
			}
			if rng.Float64()*5 < 3 {
				s.actor(r.TargetID).Status, s.actor(r.TargetID).Tension = StatusSabaku, 1
				s.Narrate(Narration{Kind: NarrateStatusBecame, Target: r.TargetID, Status: StatusSabaku})
			} else {
				s.Narrate(Narration{Kind: NarrateDodged, Target: r.TargetID})
			}
			return nil
		}
		target := r.TargetID
		if !r.Resolved {
			target = ""
		}
		_, err = s.ApplyDamage(&c.DamageContext, s.lateSongDamage(c, id, target), rng)
		return err
	default:
		return ErrUnsupportedEffect
	}
	return nil
}

// applyExactLateBreathSong applies the deterministic inline bodies; false leaves
// the entry to the general executor.
func (s *LifetimeState) applyExactLateBreathSong(c *LateBreathSongContext, id string) bool {
	a := s.actor(c.ActorID)
	switch id {
	case "job-84-entry-0":
		a.Hit, a.Temporary = 95, TemporaryReduceBreath
		s.Narrate(Narration{Kind: NarrateComposed, Actor: a.ID})
	case "job-85-entry-2":
		t := s.actor(c.shift())
		if t == nil {
			t = a
		}
		if t.Status != "" {
			s.Narrate(Narration{Kind: NarrateStatusCured, Target: t.ID, Status: string(t.Status)})
		}
		if t.Temporary != "" {
			s.Narrate(Narration{Kind: NarrateEffectReleased, Target: t.ID, Status: string(t.Temporary)})
		}
		t.Status, t.Temporary = "", ""
	default:
		return false
	}
	return true
}
