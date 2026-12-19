package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

// RegisterRevivals binds concrete native producers without assembling partial
// job tables. The consumer rebuilds these operation-local closures after reload.
func (d *BattleDefinitions) RegisterRevivals(c *corebattle.RevivalContext) {
	if d.RevivalSkills == nil {
		d.RevivalSkills = make(map[string]bool)
	}
	inv := d.invocations()
	for _, entry := range corebattle.RevivalEntries() {
		d.RevivalSkills[entry.ID] = true
		inv.Entries[entry.ID] = d.RevivalInvocation(c, entry.ID)
	}
}

// RevivalAction uses the executor's gate before an owner charges any ordinary
// MP/CMP/tool cost. A registry does not certify learning or complete job tables.
func (d BattleDefinitions) RevivalAction(s *corebattle.LifetimeState, c *corebattle.RevivalContext, id, targetID string, rng random.Generator) (corebattle.CallbackEntry, error) {
	if !d.RevivalSkills[id] {
		return corebattle.CallbackEntry{}, corebattle.ErrUnsupportedEffect
	}
	if err := s.ValidateRevivalAction(c, id, targetID, rng); err != nil {
		return corebattle.CallbackEntry{}, err
	}
	for _, entry := range corebattle.RevivalEntries() {
		if entry.ID == id {
			return entry, nil
		}
	}
	return corebattle.CallbackEntry{}, corebattle.ErrUnsupportedEffect
}

// RevivalInvocation preserves naked/explicit target arguments.
func (d BattleDefinitions) RevivalInvocation(c *corebattle.RevivalContext, id string) corebattle.CallbackDefinition {
	bind := func(child *corebattle.RevivalContext, frame *corebattle.CallbackContext) {
		child.TargetContext = frame.TargetContext
		if child.Defeat != nil {
			child.Defeat.TargetContext = frame.TargetContext
			if frame.Defeat != nil {
				child.Defeat.Cursor = frame.Defeat.Cursor
			}
		}
	}
	return corebattle.CallbackDefinition{
		Validate: func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext) error {
			if c == nil || !d.RevivalSkills[id] {
				return corebattle.ErrUnsupportedEffect
			}
			child := *c
			if c.Defeat != nil {
				defeat := *c.Defeat
				child.Defeat = &defeat
			}
			bind(&child, frame)
			return s.ValidateRevival(&child, id, frameTarget(frame), random.Default())
		},
		Execute: func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext, rng random.Generator) error {
			if c == nil || !d.RevivalSkills[id] {
				return corebattle.ErrUnsupportedEffect
			}
			rollbackContext(frame, c)
			rollbackContext(frame, c.Defeat)
			bind(c, frame)
			var before corebattle.TargetCursor
			if c.Defeat != nil {
				before = c.Defeat.Cursor
			}
			r, err := s.ApplyRevival(c, id, frameTarget(frame), rng)
			if r.TargetConsumed {
				consumeFrameTarget(frame)
			}
			frame.TargetContext = c.TargetContext
			if c.Defeat != nil {
				if frame.Defeat == nil {
					frame.Defeat = c.Defeat
				} else {
					frame.Defeat.Cursor = c.Defeat.Cursor
				}
				if frame.Damage != nil && c.Defeat.Cursor != before {
					frame.Damage.Cursor = c.Defeat.Cursor
				}
			}
			return err
		},
	}
}
