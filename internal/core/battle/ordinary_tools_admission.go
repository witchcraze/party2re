package battle

import "github.com/witchcraze/party2re/internal/core/random"

// ValidateOrdinaryTool is the discovery and execution gate. It never calls
// Apply ports, consumes arguments, mutates results or draws committed RNG.
func (s *LifetimeState) ValidateOrdinaryTool(c *OrdinaryToolContext, id string, rng random.Generator) error {
	if s == nil || c == nil {
		return ErrInvalidRequest
	}
	if err := s.validateTargetContext(c.TargetContext, rng); err != nil {
		return err
	}
	if inspectionEntry(id) {
		if id == "job-9-entry-6" || id == "job-16-entry-1" {
			return nil
		}
		return s.validateInspection(c, id)
	}
	found := false
	for _, entry := range OrdinaryToolEntries() {
		found = found || entry.ID == id
	}
	if !found {
		return ErrUnsupportedEffect
	}
	switch id {
	case "tool-41", "tool-42", "tool-75", "tool-77", "tool-82", "tool-213", "tool-248":
		if len(c.EnemyIDs) == 0 {
			return ErrNoBattleTarget
		}
	}
	switch id {
	case "tool-75", "tool-77", "tool-86":
		return s.validateToolCursor(c.Cursor)
	case "tool-87":
		if c.EquipmentReset == nil {
			return ErrUnsupportedEffect
		}
	case "tool-151":
		for _, target := range c.EnemyIDs[:min(10, len(c.EnemyIDs))] {
			if err := c.validateInspectionContent(target); err != nil {
				return err
			}
		}
	case "tool-213":
		if c.RequesterMaxHP == nil || *c.RequesterMaxHP < 0 {
			return ErrUnsupportedEffect
		}
	}
	return nil
}

func (s *LifetimeState) validateToolCursor(cursor TargetCursor) error {
	switch cursor.Source {
	case "":
		if cursor.ActorID == "" {
			return nil
		}
	case "item150", "item159":
		if s.actor(cursor.ActorID) != nil {
			return nil
		}
	}
	return ErrUnsupportedEffect
}
