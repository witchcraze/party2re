package battle

import "github.com/witchcraze/party2re/internal/core/random"

// ValidateJobAssets never invokes external ports or draws. Unsupported tails
// reject before the wallet debit, target resolution or any earlier effect.
func (s *LifetimeState) ValidateJobAssets(c *JobAssetContext, id string, rng random.Generator) error {
	if s == nil || c == nil {
		return ErrInvalidRequest
	}
	if err := s.validateTargetContext(c.TargetContext, rng); err != nil {
		return err
	}
	if c.Assets == nil || c.Assets.RequesterID == "" || c.Assets.Wallet < 0 || s.actor(c.Assets.RequesterID) == nil {
		return ErrUnsupportedEffect
	}
	switch id {
	case "job-78-entry-0":
		return s.validateEnhancedTool(c, rng)
	case "job-50-entry-7":
		return s.validateStoredTool(c, rng)
	case "job-86-entry-0", "job-86-entry-2", "job-86-entry-3", "job-86-entry-5":
		return s.validateBookAssets(c, id, rng)
	case "job-7-entry-0", "job-7-entry-2", "job-8-entry-0", "job-28-entry-3", "job-78-entry-5", "job-81-entry-2":
	default:
		return ErrUnsupportedEffect
	}
	if (id == "job-7-entry-2" || id == "job-81-entry-2") && c.Assets.AddWallet == nil {
		return ErrUnsupportedEffect
	}
	if id == "job-78-entry-5" {
		// Only a player actor writes the durable hand; only an empty hand draws.
		a := s.actor(c.ActorID)
		if a.HeldToolID == nil || (!a.NPC && c.Assets.HeldToolID == nil) || (*a.HeldToolID == "" && c.Assets.HelperToolIDs == nil) {
			return ErrUnsupportedEffect
		}
		if !a.NPC && *a.HeldToolID == "" && *c.Assets.HeldToolID != "" {
			return ErrUnsupportedEffect
		}
	}
	return nil
}
