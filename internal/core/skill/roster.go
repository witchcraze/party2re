package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

// rosterInvocation connects the indirect executor to the roster callbacks.
// The operation owner supplies requester/gear/reset/defeat prerequisites.
func rosterInvocation(c *corebattle.RosterContext, id string) corebattle.CallbackDefinition {
	var delegates func(*corebattle.LifetimeState, *corebattle.CallbackContext) []corebattle.CallbackInvocation
	if id == "job-80-special" {
		delegates = func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext) []corebattle.CallbackInvocation {
			if s.CallingRandomReachable(frame.TargetContext) {
				return []corebattle.CallbackInvocation{{Kind: "random"}}
			}
			return nil
		}
	}
	return corebattle.CallbackDefinition{
		Delegates: delegates,
		Validate: func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext) error {
			if c == nil {
				return corebattle.ErrUnsupportedEffect
			}
			child := *c
			child.TargetContext = frame.TargetContext
			return s.ValidateRoster(&child, id, frameTarget(frame), random.Default())
		},
		Execute: func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext, rng random.Generator) error {
			if c == nil {
				return corebattle.ErrUnsupportedEffect
			}
			rollbackContext(frame, c)
			rollbackContext(frame, c.Death)
			rollbackStageLoaded(frame, c.StageLoaded)
			c.TargetContext = frame.TargetContext
			target := frameTarget(frame)
			result, err := s.ApplyRoster(c, id, target, rng)
			if result.TargetConsumed {
				consumeFrameTarget(frame)
			}
			frame.TargetContext = c.TargetContext
			if err == nil && result.Delegation.Kind != "" {
				if frame.Invoke == nil {
					return corebattle.ErrUnsupportedEffect
				}
				return frame.Invoke(result.Delegation)
			}
			return err
		},
	}
}
