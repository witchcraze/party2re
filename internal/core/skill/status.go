package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

// RegisterStatuses binds this owner's concrete bodies, never a partial job
// table. The consumer reconstructs operation contexts after loading saved facts.
func (d *BattleDefinitions) RegisterStatuses(c *corebattle.StatusContext, reset *corebattle.EquipmentResetContext) {
	if d.StatusSkills == nil {
		d.StatusSkills = map[string]bool{}
	}
	inv := d.invocations()
	for _, entry := range corebattle.StatusEntries() {
		d.StatusSkills[entry.ID] = true
		inv.Entries[entry.ID] = d.StatusInvocation(c, reset, entry.ID)
	}
}

func (d BattleDefinitions) StatusAction(s *corebattle.LifetimeState, c *corebattle.StatusContext, reset *corebattle.EquipmentResetContext, id, targetID string, rng random.Generator) (corebattle.StatusEntry, error) {
	if !d.StatusSkills[id] {
		return corebattle.StatusEntry{}, corebattle.ErrUnsupportedEffect
	}
	if err := s.ValidateStatusEntry(c, reset, id, targetID, rng); err != nil {
		return corebattle.StatusEntry{}, err
	}
	for _, entry := range corebattle.StatusEntries() {
		if entry.ID == id {
			return entry, nil
		}
	}
	return corebattle.StatusEntry{}, corebattle.ErrUnsupportedEffect
}

func (d BattleDefinitions) StatusInvocation(c *corebattle.StatusContext, reset *corebattle.EquipmentResetContext, id string) corebattle.CallbackDefinition {
	context := func(frame *corebattle.CallbackContext, copyDefeat bool) corebattle.StatusContext {
		child := *c
		if frame.Status != nil {
			child = *frame.Status
			child.Defeat = c.Defeat
		}
		if frame.Damage != nil {
			child.EffectContext = frame.Damage.EffectContext
		}
		child.TargetContext = frame.TargetContext
		if child.Defeat != nil {
			if copyDefeat {
				defeat := *child.Defeat
				defeat.TargetContext = frame.TargetContext
				if frame.Defeat != nil {
					defeat.Cursor = frame.Defeat.Cursor
				}
				child.Defeat = &defeat
			} else {
				child.Defeat.TargetContext = frame.TargetContext
				if frame.Defeat != nil && frame.Defeat != child.Defeat {
					child.Defeat.Cursor = frame.Defeat.Cursor
				}
			}
		}
		return child
	}
	consume := func(frame *corebattle.CallbackContext) {
		if id == "gem_cure_all_abnormal" || id == "gem_instant_death_1" {
			consumeFrameTarget(frame)
		}
	}
	write := func(frame *corebattle.CallbackContext, child corebattle.StatusContext, prevDefeatCursor corebattle.TargetCursor) {
		frame.Status, frame.TargetContext = &child, child.TargetContext
		if id == "job-35-entry-1" && reset != nil {
			if child.Defeat != nil {
				child.Defeat.Cursor = reset.Cursor
			}
			if frame.Defeat != nil {
				frame.Defeat.Cursor = reset.Cursor
			}
		}
		if child.Defeat != nil {
			if frame.Defeat != nil {
				if frame.Defeat != child.Defeat {
					*frame.Defeat = *child.Defeat
				}
			} else {
				frame.Defeat = child.Defeat
			}
		}
		if frame.Damage != nil {
			frame.Damage.EffectContext = child.EffectContext
		} else {
			damage := corebattle.DamageContext{EffectContext: child.EffectContext}
			frame.Damage = &damage
		}
		if id == "job-35-entry-1" && reset != nil && reset.Cursor != (corebattle.TargetCursor{}) {
			frame.Damage.Cursor = reset.Cursor
		} else if frame.Defeat != nil && frame.Defeat.Cursor != (corebattle.TargetCursor{}) && (frame.Defeat.Cursor != prevDefeatCursor || frame.Damage.Cursor == (corebattle.TargetCursor{})) {
			frame.Damage.Cursor = frame.Defeat.Cursor
		}
		consume(frame)
	}
	return corebattle.CallbackDefinition{
		Validate: func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext) error {
			if c == nil {
				return corebattle.ErrUnsupportedEffect
			}
			child := context(frame, true)
			_, err := d.StatusAction(s, &child, reset, id, frameTarget(frame), random.Default())
			return err
		},
		Execute: func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext, rng random.Generator) error {
			if c == nil {
				return corebattle.ErrUnsupportedEffect
			}
			rollbackContext(frame, c)
			rollbackContext(frame, c.Defeat)
			rollbackContext(frame, reset)
			*c = context(frame, false)
			var prevDefeatCursor corebattle.TargetCursor
			if c.Defeat != nil {
				prevDefeatCursor = c.Defeat.Cursor
			}
			if reset != nil {
				if frame.Damage != nil && frame.Damage.Cursor != (corebattle.TargetCursor{}) {
					reset.Cursor = frame.Damage.Cursor
				}
				if frame.Defeat != nil && frame.Defeat.Cursor != (corebattle.TargetCursor{}) {
					reset.Cursor = frame.Defeat.Cursor
				}
			}
			target := frameTarget(frame)
			_, err := d.StatusAction(s, c, reset, id, target, rng)
			if err != nil {
				return err
			}
			_, err = s.ApplyStatusEntry(c, reset, id, target, rng)
			write(frame, *c, prevDefeatCursor)
			return err
		},
	}
}
