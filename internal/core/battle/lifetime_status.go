package battle

import "github.com/witchcraze/party2re/internal/core/random"

// StatusDecision reports the reached normal-action block, a possible defeat and
// the narration the check wrote; the actor's state records it before any defeat.
// The consumer resolves a defeat/reset with fresh equipment facts before saving.
type StatusDecision struct {
	NormalAction bool
	NeedsDefeat  bool
	Narration    []Narration
}

// IncapacitationContext keeps the quest marker distinct from a named field.
type IncapacitationContext struct {
	NPC              bool
	Bypass           bool
	SpecialBossField bool
	PhantomField     bool
}

// CheckPlayerIncapacitation applies the player's accessory cure and bypass in
// source order before the shared status check (_battle.cgi:678–739).
func (a *LifetimeActor) CheckPlayerIncapacitation(rng random.Generator) (StatusDecision, error) {
	if rng == nil {
		return StatusDecision{}, ErrInvalidRequest
	}
	var cured []Narration
	if a.Status != "" && hasItem(a.ItemDefinitionIDs, "item-246") && rng.Float64() < .25 {
		cured = []Narration{{Kind: NarrateStatusCured, Target: a.ID, Status: string(a.Status)}}
		a.Status = ""
	}
	decision, err := a.CheckIncapacitation(IncapacitationContext{Bypass: hasItem(a.ItemDefinitionIDs, "item-204")}, rng)
	decision.Narration = append(cured, decision.Narration...)
	return decision, err
}

// CheckIncapacitation is for explicit operations only. Equipment/ability cure
// hooks precede it. Ordinary NPC confusion cures at 1/3, player confusion at 1/5.
// Extra NPC cures use the explicit boss marker/phantom field predicates.
// _battle.cgi:686–741; _npc_action.cgi:234–310.
func (a *LifetimeActor) CheckIncapacitation(c IncapacitationContext, rng random.Generator) (StatusDecision, error) {
	if rng == nil {
		return StatusDecision{}, ErrInvalidRequest
	}
	cured, err := a.ApplyAbilityCure(rng)
	if err != nil {
		return StatusDecision{}, err
	}
	decision := a.checkIncapacitation(c, rng)
	decision.Narration = append(cured, decision.Narration...)
	return decision, nil
}

func (a *LifetimeActor) checkIncapacitation(c IncapacitationContext, rng random.Generator) StatusDecision {
	say := func(kinds ...NarrationKind) []Narration {
		n := make([]Narration, len(kinds))
		for i, k := range kinds {
			n[i] = Narration{Kind: k, Target: a.ID}
		}
		return n
	}
	// The curse branch draws before checking item204, unlike the other branches.
	if a.Status == StatusKinju && rng.Float64() < 0.25 && !c.Bypass {
		damage := a.poisonDamage(rng)
		a.HP = max(0, a.HP-damage)
		n := []Narration{{Kind: NarrateStatusDamage, Target: a.ID, Status: string(a.Status), Amount: damage}}
		a.Status = ""
		if a.HP == 0 {
			n = append(n, say(NarrateFell)...)
		}
		return StatusDecision{NeedsDefeat: a.HP == 0, Narration: n}
	}
	if !c.Bypass {
		switch a.Status {
		case StatusDofuu:
			a.Status = ""
			return StatusDecision{Narration: say(NarrateImmobile)}
		case StatusParalyze, StatusSleep:
			cured, blocked := NarrateParalysisCured, NarrateParalyzed
			if a.Status == StatusSleep {
				cured, blocked = NarrateWoke, NarrateAsleep
			}
			if rng.Float64() < 1.0/3 || (c.NPC && c.SpecialBossField && rng.Float64() < 0.5) || (c.NPC && c.PhantomField && rng.Float64() < 0.5) {
				a.Status = ""
				return StatusDecision{Narration: say(cured)} // curing does not execute the action
			}
			return StatusDecision{Narration: say(blocked)}
		case StatusSabaku:
			if rng.Float64() < 0.25 {
				if rng.Float64() < 0.5 || (c.NPC && c.SpecialBossField && rng.Float64() < 0.5) {
					a.Status = ""
					return StatusDecision{Narration: say(NarrateImmobile, NarrateChainFreed)}
				}
				return StatusDecision{Narration: say(NarrateImmobile)}
			}
		}
	}
	decision := StatusDecision{NormalAction: true}
	if a.Status == StatusConfusion {
		chance := 0.2
		if c.NPC {
			chance = 1.0 / 3
		}
		if rng.Float64() < chance || (c.NPC && c.SpecialBossField && rng.Float64() < 0.5) || (c.NPC && c.PhantomField && rng.Float64() < 0.5) {
			a.Status = ""
			decision.Narration = say(NarrateConfusionCured)
		} else {
			decision.Narration = say(NarrateConfused)
		}
	}
	return decision
}

func (a LifetimeActor) poisonDamage(rng random.Generator) int {
	damage := a.MaxHP / 10
	if damage > 999 {
		damage = 950 + rng.Intn(100)
	}
	return damage
}

// ApplyPoison runs only in the reached normal-action block, regardless of tail
// suppression. Returns defeat facts; no automatic revival or asset restoration.
// Standard poison cures only when the target survives the debit.
func (a *LifetimeActor) ApplyPoison(rng random.Generator) (StatusDecision, error) {
	if a.HP <= 0 {
		return StatusDecision{}, nil
	}
	if a.Status != StatusPoison && a.Status != StatusDeadlyPoison && a.Status != StatusVirulentPoison {
		return StatusDecision{}, nil
	}
	if rng == nil {
		return StatusDecision{}, ErrInvalidRequest
	}
	damage := a.poisonDamage(rng)
	a.HP = max(0, a.HP-damage)
	n := []Narration{{Kind: NarrateStatusDamage, Target: a.ID, Status: string(a.Status), Amount: damage}}
	if a.HP == 0 {
		return StatusDecision{NeedsDefeat: true, Narration: append(n, Narration{Kind: NarrateFell, Target: a.ID})}, nil
	}
	if a.Status == StatusPoison && rng.Float64() < 0.2 {
		a.Status = ""
		n = append(n, Narration{Kind: NarratePoisonCured, Target: a.ID})
	}
	return StatusDecision{Narration: n}, nil
}

// poison applies id's poison tick, narrates it and resolves its defeat.
func (s *LifetimeState) poison(id string, defeat func(string) error, rng random.Generator) error {
	decision, err := s.actor(id).ApplyPoison(rng)
	if err != nil {
		return err
	}
	s.Narrate(decision.Narration...)
	if !decision.NeedsDefeat {
		return nil
	}
	return defeat(id)
}

// regenerate is the 回復 temporary's normal-action recovery.
func (s *LifetimeState) regenerate(id string, rng random.Generator) {
	a := s.actor(id)
	if a.HP <= 0 || a.Temporary != TemporaryRegeneration {
		return
	}
	var amount int
	if a.MaxHP > 999 {
		amount = int(rng.Float64() * 100)
	} else {
		amount = int(float64(a.MaxHP) * (.1 + rng.Float64()*.1))
	}
	a.HP = min(a.MaxHP, a.HP+amount)
	s.Narrate(Narration{Kind: NarrateHealed, Target: id, Stat: StatHP, Amount: amount})
}

// ApplyPartyPoison is the player normal-action block's other-ally virulent
// poison pass. NPC normal actions omit it. Each death is defeated before the
// next ally's tick and before the actor's own poison (_battle.cgi:792–807).
func (s *LifetimeState) ApplyPartyPoison(actorID string, partyIDs []string, defeat func(string) error, rng random.Generator) error {
	if s.actor(actorID) == nil || rng == nil || defeat == nil {
		return ErrInvalidRequest
	}
	for _, id := range partyIDs {
		if s.actor(id) == nil {
			return ErrInvalidParticipant
		}
	}
	for _, id := range partyIDs {
		if id != actorID && s.actor(id).Status == StatusVirulentPoison {
			if err := s.poison(id, defeat, rng); err != nil {
				return err
			}
		}
	}
	return nil
}

// AdvanceTension applies the base staged rule. Accessory recursion/defense hooks
// are separate effects; requesterLevel is the requesting player's original level.
func (a *LifetimeActor) AdvanceTension(requesterLevel int, rng random.Generator) error {
	if a.Status == StatusSabaku {
		return nil
	}
	return a.advanceTension(requesterLevel, rng)
}

func (a *LifetimeActor) advanceTension(requesterLevel int, rng random.Generator) error {
	switch {
	case a.Tension <= 1:
		a.Tension = 1.7
	case a.Tension <= 2:
		a.Tension = 3
	case a.Tension <= 3:
		a.Tension = 5
	case requesterLevel < 25 || a.Tension >= 8:
		return nil
	default:
		if rng == nil {
			return ErrInvalidRequest
		}
		if requesterLevel >= int(rng.Float64()*50+20) {
			a.Tension = 8
		}
	}
	return nil
}
