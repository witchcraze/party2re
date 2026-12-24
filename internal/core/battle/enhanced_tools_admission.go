package battle

import "github.com/witchcraze/party2re/internal/core/random"

// validateEnhancedTool admits only the branch the current hand reaches: helper
// facts are purchase-only and reset owners are item13/87-only. An unknown hand
// rejects before the use-versus-purchase choice; an NPC never touches the durable
// hand, so that fact is required only for a player actor.
func (s *LifetimeState) validateEnhancedTool(c *JobAssetContext, rng random.Generator) error {
	a := s.actor(c.ActorID)
	if a.HeldToolID == nil {
		return ErrUnsupportedEffect
	}
	if !a.NPC && (c.Assets.HeldToolID == nil || *c.Assets.HeldToolID != *a.HeldToolID) {
		return ErrUnsupportedEffect
	}
	if *a.HeldToolID == "" {
		if c.Assets.HelperToolIDs == nil {
			return ErrUnsupportedEffect
		}
		return nil
	}
	if number, ok := enhancedToolNumber(*a.HeldToolID); ok && number == 78 {
		if c.Roster == nil {
			return ErrUnsupportedEffect
		}
		roster := *c.Roster
		roster.TargetContext = c.TargetContext
		return s.validateEnemySummon(&roster, "tool-78")
	}
	return nil
}
