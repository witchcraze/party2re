package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

// ArithmeticAction shares the concrete executor's admission for discovery and
// submission. Register individual source-backed callbacks only; a selector also
// needs its discovered child registered. Random closures retain their own gate.
func (d BattleDefinitions) ArithmeticAction(s *corebattle.LifetimeState, c *corebattle.ArithmeticContext, id, targetID string, rng random.Generator) (corebattle.CallbackEntry, error) {
	if s == nil {
		return corebattle.CallbackEntry{}, corebattle.ErrInvalidRequest
	}
	if !d.ArithmeticSkills[id] {
		return corebattle.CallbackEntry{}, corebattle.ErrUnsupportedEffect
	}
	child, _, err := c.ArithmeticSelection(id)
	if err != nil {
		return corebattle.CallbackEntry{}, err
	}
	if child != "" && !d.ArithmeticSkills[child] {
		return corebattle.CallbackEntry{}, corebattle.ErrUnsupportedEffect
	}
	if err := s.ValidateArithmetic(c, id, targetID, rng); err != nil {
		return corebattle.CallbackEntry{}, err
	}
	return corebattle.MustJobEntry(id), nil
}
