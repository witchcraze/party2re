package battle

import (
	"slices"

	"github.com/witchcraze/party2re/internal/core/random"
)

// NPCOperation receives the selected actor and ordered sides from the consumer.
// Damage.ActorID is the NPC. EnemyIDs contains the living opponents at entry;
// fallen opponents are in MemberOnlyIDs. Assets belong to the requester.
type NPCOperation struct {
	Damage DamageContext
	Defeat *DefeatContext
	Field  NamedFieldContext
	Assets *JobAssets
	// ArithmeticDivisor continues from the same command's player operation.
	ArithmeticDivisor int
}

// NPCActionPlan freezes the weighted pool and its definitions before cures.
type NPCActionPlan struct {
	Choices  []NPCChoice
	NextSeed []CallbackBinding
	Catalog  CallbackCatalog
}

// NPCDefeat records the source of the fatal hit. The defeat context owns rewards.
type NPCDefeat struct {
	TargetID, KillerID string
}

type NPCOperationResult struct {
	NormalAction bool
	Choice       CallbackBinding
	NextSeed     []CallbackBinding
	Target       TargetContext
	Defeats      []NPCDefeat
	Consumed     map[string][]ConsumedItem
}

type npcResponseFacts struct {
	defeats []NPCDefeat
	end     EndProcessing
	effects EffectContext
}

func (s *LifetimeState) npcFacts() *npcResponseFacts {
	if s == nil {
		return nil
	}
	return s.npcResponse
}

// Native bodies can bind distinct damage/healing contexts. The NPC response
// owns counters and mirror activation across those bodies and equipment tails.
func mergeNPCEffects(dst, src *EffectContext) {
	dst.DamageCalls = max(dst.DamageCalls, src.DamageCalls)
	dst.AreaDamageCalls = max(dst.AreaDamageCalls, src.AreaDamageCalls)
	dst.HealCalls = max(dst.HealCalls, src.HealCalls)
	dst.PartyHealCalls = max(dst.PartyHealCalls, src.PartyHealCalls)
	dst.Item185Activated = dst.Item185Activated || src.Item185Activated
	dst.Item195Activated = dst.Item195Activated || src.Item195Activated
}

// ApplyNPCOperation executes one response on isolated state and publishes the
// result only after all tails succeed. prepare binds fresh, operation-local
// callbacks to the working frame. It must not execute effects.
func (s *LifetimeState) ApplyNPCOperation(op NPCOperation, seed []CallbackBinding, prepare func(*LifetimeState, *CallbackContext) (NPCActionPlan, error), rng random.Generator) (_ NPCOperationResult, err error) {
	if s == nil || prepare == nil || !op.Damage.ActorNPC {
		return NPCOperationResult{}, ErrInvalidRequest
	}
	if err := s.validateTargetContext(op.Damage.TargetContext, rng); err != nil {
		return NPCOperationResult{}, err
	}
	a := s.actor(op.Damage.ActorID)
	if a.HP <= 0 {
		return NPCOperationResult{}, ErrInvalidParticipant
	}
	if err := a.ValidateOrdinaryNPC(); err != nil {
		return NPCOperationResult{}, err
	}
	// The choice may write through actor pointers, so a later rejection needs a full copy.
	work := s.executionCopy()
	var rollbacks []func()
	work.rollbacks = &rollbacks
	defer func() {
		if err != nil {
			runRollbacks(rollbacks)
		}
	}()
	op.Damage.Item185Activated, op.Damage.Item195Activated = false, false
	op.Damage.DamageCalls, op.Damage.AreaDamageCalls = 0, 0
	op.Damage.HealCalls, op.Damage.PartyHealCalls, op.Damage.TensionCalls = 0, 0, 0
	op.Damage.End = EndProcessing{}
	op.Damage.Defeat = nil
	frame := cloneCallbackContext(CallbackContext{TargetContext: op.Damage.TargetContext, Damage: &op.Damage, Defeat: op.Defeat, Assets: op.Assets, ArithmeticDivisor: op.ArithmeticDivisor})
	if len(frame.EnemyIDs) == 0 {
		return NPCOperationResult{Target: frame.TargetContext, NextSeed: slices.Clone(seed)}, nil
	}
	if frame.Defeat != nil {
		frame.Defeat.TargetContext = frame.TargetContext
		if frame.Damage.Cursor != (TargetCursor{}) {
			frame.Defeat.Cursor = frame.Damage.Cursor
		}
		frame.Damage.Defeat = frame.Defeat
	}
	if op.Field.Death != nil {
		op.Field.Death = cloneCallbackContext(CallbackContext{Defeat: op.Field.Death}).Defeat
	}
	work.npcResponse = &npcResponseFacts{}
	if a.Curse > 0 {
		if err := work.releaseCurse(&frame, rng); err != nil {
			return NPCOperationResult{}, err
		}
		if frame.Defeat != nil {
			frame.Damage.Cursor = frame.Defeat.Cursor
		}
	}
	var result NPCOperationResult
	if len(frame.EnemyIDs) > 0 {
		result, err = work.applyNPCResponse(&op.Field, &frame, prepare, rng)
		if err != nil {
			return NPCOperationResult{}, err
		}
	} else {
		work.flushRecoil(work.actor(a.ID), work.npcResponse.end)
		result = NPCOperationResult{Target: frame.TargetContext, NextSeed: slices.Clone(seed), Defeats: work.npcResponse.defeats}
	}
	for _, a := range work.Actors {
		count := 0
		if previous := s.actor(a.ID); previous != nil {
			count = len(previous.ConsumedItems)
		}
		if len(a.ConsumedItems) > count {
			if result.Consumed == nil {
				result.Consumed = make(map[string][]ConsumedItem)
			}
			result.Consumed[a.ID] = slices.Clone(a.ConsumedItems[count:])
		}
	}
	work.npcResponse, work.rollbacks = nil, s.rollbacks
	if s.rollbacks != nil {
		*s.rollbacks = append(*s.rollbacks, rollbacks...)
	}
	*s = work
	if op.Assets != nil {
		*op.Assets = *frame.Assets
	}
	return result, nil
}

func (s *LifetimeState) applyNPCResponse(field *NamedFieldContext, frame *CallbackContext, prepare func(*LifetimeState, *CallbackContext) (NPCActionPlan, error), rng random.Generator) (NPCOperationResult, error) {
	result := NPCOperationResult{}
	c := EquipmentTailContext{DamageContext: *frame.Damage, Defeat: frame.Defeat}
	c.Completion = LifetimeCompletion{Accepted: true, NPC: true, ActorID: c.ActorID}
	snapshot, err := s.CaptureEquipmentTail(c.TargetContext)
	if err != nil {
		return result, err
	}
	c.Snapshot = snapshot
	tail := NamedFieldTail{Before: s.Fields.Current(), Grave: s.SnapshotGrave(), NPC: true}
	plan, err := prepare(s, frame)
	if err != nil {
		return result, err
	}
	if frame.Damage != nil && c.Damage == nil {
		c.Damage = frame.Damage.Damage
	}
	decision, err := s.beginNPCAction(&c, rng)
	if err != nil {
		return result, err
	}
	result.NormalAction = decision.NormalAction
	result.NextSeed = plan.NextSeed
	if decision.NormalAction {
		choice, err := plan.SelectChoice(rng)
		if err != nil {
			return result, err
		}
		if err := s.actor(c.ActorID).BeginNormalAction(true, false, false, rng); err != nil {
			return result, err
		}
		if err := s.ApplyNPCChoice(frame, plan.Catalog, choice, rng); err != nil {
			return result, err
		}
		result.Choice = choice.CallbackBinding
		if frame.Damage != nil {
			if frame.Defeat != nil {
				frame.Damage.Cursor = frame.Defeat.Cursor
			}
			c.DamageContext = *frame.Damage
		}
		c.Defeat = frame.Defeat
		c.TargetContext = frame.TargetContext
		mergeNPCEffects(&c.EffectContext, &s.npcResponse.effects)
		if c.Defeat != nil {
			c.Defeat.TargetContext = c.TargetContext
		}
		if err := s.FinishNPCNormalAction(&c, rng); err != nil {
			return result, err
		}
	}
	// Kinju or poison can reset the NPC after the last callback.
	if c.Defeat != nil {
		c.Cursor = c.Defeat.Cursor
	}
	if err := s.FinishNPCTails(&c, field, tail, rng); err != nil {
		return result, err
	}
	result.Target, result.Defeats = c.TargetContext, s.npcResponse.defeats
	return result, nil
}
