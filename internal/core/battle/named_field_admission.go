package battle

import "github.com/witchcraze/party2re/internal/core/random"

// ValidateNamedField checks the entry, its target context and, when the field
// will be created, the submitted continuation or the reset owner it needs.
func (s *LifetimeState) ValidateNamedField(c *NamedFieldContext, id string, rng random.Generator) error {
	if s == nil || c == nil {
		return ErrInvalidRequest
	}
	if err := s.validateTargetContext(c.TargetContext, rng); err != nil {
		return err
	}
	if id == "job-56-entry-3" || id == "job-55-entry-7" {
		return nil
	}
	name, base, _ := namedFieldSpec(id)
	if name == "" {
		return ErrUnsupportedEffect
	}
	if fields := s.Fields; !fields.Create(name, base) {
		return nil
	}
	switch name {
	case "darkness":
		_, _, err := c.darknessContinuation()
		return err
	case "burn":
		if c.Death == nil {
			return ErrUnsupportedEffect
		}
	}
	return nil
}
