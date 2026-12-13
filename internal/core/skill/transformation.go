package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

// RegisterTransformations binds eight bodies at seven source positions and the
// tableless copy book. Other
// bodies in these complete tables remain with their own registration owners.
func (d *BattleDefinitions) RegisterTransformations(c *corebattle.TransformationContext) {
	if d.TransformationSkills == nil {
		d.TransformationSkills = make(map[string]bool)
	}
	inv := d.invocations()
	for job, table := range transformationTables(c) {
		inv.JobTables[job] = table
	}
	for _, id := range []string{"job-36-copy", "job-79-breath", "job-79-speed", "job-82-form", "job-300-tune", "job-300-strike", "job-300-burst", "job-300-form", "book-211-copy"} {
		d.TransformationSkills[id] = true
		inv.Entries[id] = d.TransformationInvocation(c, id)
	}
}

func (d BattleDefinitions) TransformationAction(s *corebattle.LifetimeState, c *corebattle.TransformationContext, id, targetID string, rng random.Generator) (corebattle.CallbackEntry, error) {
	if s == nil || c == nil {
		return corebattle.CallbackEntry{}, corebattle.ErrInvalidRequest
	}
	if !d.TransformationSkills[id] {
		return corebattle.CallbackEntry{}, corebattle.ErrUnsupportedEffect
	}
	for _, table := range transformationTables(c) {
		for _, entries := range table.Variants {
			for _, entry := range entries {
				if entry.ID == id {
					if err := s.ValidateTransformation(c, id, targetID, rng); err != nil {
						return corebattle.CallbackEntry{}, err
					}
					return entry, nil
				}
			}
		}
	}
	return corebattle.CallbackEntry{}, corebattle.ErrUnsupportedEffect
}

// TransformationInvocation preserves captured variant identity; rebuilding a
// table later must not change a previously selected breath/speed callback.
func (d BattleDefinitions) TransformationInvocation(c *corebattle.TransformationContext, id string) corebattle.CallbackDefinition {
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
			return d.transformationGate(s, &child, id, target, random.Default())
		},
		Execute: func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext, rng random.Generator) error {
			_, target, err := context(frame)
			if err != nil {
				return err
			}
			rollbackContext(frame, c)
			c.TargetContext = frame.TargetContext
			if err := d.transformationGate(s, c, id, target, rng); err != nil {
				return err
			}
			r, err := s.ApplyTransformation(c, id, target, rng)
			// Legacy answers these privately ($mes), which keeps the tool: no recallable
			// job, and nobody else in the room (_data.cgi:1716–1748,1888–1892).
			if err == nil && (id == "tool-168-memory" && !r.Applied || id == "tool-214-copy" && r.TargetID == "") {
				if id == "tool-168-memory" && frame.Assets != nil && frame.Assets.StoredItem != "" {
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

// The copy book and the tools have no job table; their holder/cost gate belongs
// to their invoker.
func (d BattleDefinitions) transformationGate(s *corebattle.LifetimeState, c *corebattle.TransformationContext, id, target string, rng random.Generator) error {
	switch id {
	case "book-211-copy", "tool-168-memory", "tool-214-copy":
		return s.ValidateTransformation(c, id, target, rng)
	}
	_, err := d.TransformationAction(s, c, id, target, rng)
	return err
}
