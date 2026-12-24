package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

// RegisterTransformations binds eight bodies at seven source positions and the
// tableless copy book. Other bodies in these complete tables remain with their
// own registration owners.
func (d *BattleDefinitions) RegisterTransformations(c *corebattle.TransformationContext) {
	inv := d.invocations()
	for job, table := range transformationTables(c) {
		inv.JobTables[job] = table
	}
	for _, id := range []string{"job-36-copy", "job-79-breath", "job-79-speed", "job-82-form", "job-300-tune", "job-300-strike", "job-300-burst", "job-300-form", "book-211-copy"} {
		inv.Entries[id] = transformationInvocation(c, id)
	}
}

// transformationInvocation preserves captured variant identity; rebuilding a
// table later must not change a previously selected breath/speed callback.
func transformationInvocation(c *corebattle.TransformationContext, id string) corebattle.CallbackDefinition {
	context := func(frame *corebattle.CallbackContext) (corebattle.TransformationContext, string, error) {
		if c == nil {
			return corebattle.TransformationContext{}, "", corebattle.ErrUnsupportedEffect
		}
		child := *c
		child.TargetContext = frame.TargetContext
		return child, frameTarget(frame), nil
	}
	return corebattle.CallbackDefinition{
		Validate: func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext) error {
			child, target, err := context(frame)
			if err != nil {
				return err
			}
			return s.ValidateTransformation(&child, id, target, random.Default())
		},
		Execute: func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext, rng random.Generator) error {
			_, target, err := context(frame)
			if err != nil {
				return err
			}
			rollbackContext(frame, c)
			c.TargetContext = frame.TargetContext
			r, err := s.ApplyTransformation(c, id, target, rng)
			// Legacy answers these privately ($mes), which keeps the tool: no recallable
			// job, and nobody else in the room (_data.cgi:1716–1748,1888–1892).
			if err == nil && (id == "tool-168-memory" && !r.Applied || id == "tool-214-copy" && r.TargetID == "") {
				if frame.StoredTool && frame.Assets != nil {
					frame.Assets.SelectionError = true
				} else {
					err = corebattle.ErrUnsupportedEffect
				}
			}
			frame.TargetContext = c.TargetContext
			if id == "job-36-copy" || id == "job-300-strike" || id == "job-300-burst" {
				consumeFrameTarget(frame)
			}
			return err
		},
	}
}
