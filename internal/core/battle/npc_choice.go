package battle

import "github.com/witchcraze/party2re/internal/core/random"

// NPCChoice is a weighted position with the last eligible binding for its name.
type NPCChoice struct {
	CallbackBinding
	Custom       bool
	ChargeCustom bool
	Invocations  []CallbackInvocation
}

func (choice NPCChoice) frame(c *CallbackContext) CallbackContext {
	frame := *c
	frame.Arguments = nil
	frame.Custom = choice.Custom
	if choice.Custom {
		frame.Arguments = []string{c.ActorID}
	}
	return frame
}

func npcFrameTarget(f *CallbackContext) string {
	if len(f.Arguments) > 0 {
		return f.Arguments[0]
	}
	return ""
}

// ownNPCDamage binds the response's target context, defeat port and resource
// hook onto f.Damage for a CallbackContext-based NPC body, returning the
// context and a restore closure.
func (s *LifetimeState) ownNPCDamage(f *CallbackContext) (*DamageContext, func()) {
	damage := f.Damage
	damage.TargetContext = f.TargetContext
	previousDefeat, previousAdditional := damage.Defeat, damage.AdditionalEffect
	damage.Defeat = f.Defeat
	restoreResources := s.ownTargetResources(&damage.EffectContext)
	return damage, func() {
		restoreResources()
		damage.Defeat = previousDefeat
		// The add-effect flag lasts one NPC action (_npc_action.cgi:101).
		damage.AdditionalEffect = previousAdditional
	}
}

func (choice NPCChoice) invocations() []CallbackInvocation {
	if choice.Custom {
		return choice.Invocations
	}
	return []CallbackInvocation{choice.Invocation}
}

func (choice NPCChoice) charge(a *LifetimeActor) {
	a.MP = max(0, a.MP-choice.MPCost)
	if load := a.NPCLoadout; load != nil && load.CustomCost > 0 && (choice.Custom || choice.ChargeCustom) {
		a.CMP -= load.CustomCost
	}
}

// SelectChoice picks a weighted position, clamping edge RNG draws.
func (plan NPCActionPlan) SelectChoice(rng random.Generator) (NPCChoice, error) {
	if rng == nil {
		return NPCChoice{}, ErrInvalidRequest
	}
	if len(plan.Choices) == 0 {
		return NPCChoice{}, ErrUnsupportedEffect
	}
	idx := int(rng.Float64() * float64(len(plan.Choices)))
	idx = max(0, min(len(plan.Choices)-1, idx))
	return plan.Choices[idx], nil
}

// ApplyNPCChoice executes the drawn position, followed by its listed cost.
func (s *LifetimeState) ApplyNPCChoice(c *CallbackContext, d CallbackCatalog, choice NPCChoice, rng random.Generator) error {
	if s == nil || c == nil {
		return ErrInvalidRequest
	}
	if a := s.actor(c.ActorID); a == nil || !a.NPC {
		return ErrInvalidParticipant
	}
	frame := choice.frame(c)
	if choice.ID == "npc-normal-attack" {
		if c.Damage == nil || !c.Damage.ActorNPC {
			return ErrUnsupportedEffect
		}
		c.Damage.TargetContext = frame.TargetContext
		if _, err := s.ApplyNormalAttack(c.Damage, "", rng); err != nil {
			return err
		}
		frame.TargetContext = c.Damage.TargetContext
	} else if err := s.ApplyInvocations(&frame, d, choice.invocations(), rng); err != nil {
		return err
	}
	a := s.actor(frame.ActorID)
	if a == nil || !a.NPC {
		return ErrInvalidParticipant
	}
	*c = frame
	choice.charge(a)
	return nil
}
