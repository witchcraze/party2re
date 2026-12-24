package skill

import (
	"strings"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

// RegisterArithmetic binds the eleven intrinsic bodies and full ordered table
// contributions.
func (d *BattleDefinitions) RegisterArithmetic(c *corebattle.ArithmeticContext) {
	inv := d.invocations()
	for _, job := range []int{31, 72} {
		entries := corebattle.JobEntries(job)
		for _, entry := range entries {
			if arithmeticEntry(entry.ID) {
				inv.Entries[entry.ID] = arithmeticInvocation(c, entry.ID)
			}
		}
		inv.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
	}
}

// arithmeticEntry reports the bodies this owner binds; job31's numbered
// positions belong to RegisterTimeMixedMagic.
func arithmeticEntry(id string) bool {
	return id == "job-31-gravity" || id == "job-31-death" || id == "job-31-reverse" || strings.HasPrefix(id, "job-72-")
}

// arithmeticInvocation retains positional identity and the live argument frame.
func arithmeticInvocation(c *corebattle.ArithmeticContext, id string) corebattle.CallbackDefinition {
	context := func(frame *corebattle.CallbackContext) (corebattle.ArithmeticContext, string, error) {
		if c == nil {
			return corebattle.ArithmeticContext{}, "", corebattle.ErrUnsupportedEffect
		}
		child := *c
		child.TargetContext, child.Divisor = frame.TargetContext, frame.ArithmeticDivisor
		return child, frameTarget(frame), nil
	}
	return corebattle.CallbackDefinition{
		Validate: func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext) error {
			child, _, err := context(frame)
			if err != nil {
				return err
			}
			return s.ValidateArithmetic(&child, id, random.Default())
		},
		Execute: func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext, rng random.Generator) error {
			child, target, err := context(frame)
			if err != nil {
				return err
			}
			result, err := s.ApplyArithmetic(&child, id, target, rng)
			frame.ArithmeticDivisor = child.Divisor
			if result.TargetConsumed {
				consumeFrameTarget(frame)
			}
			return err
		},
	}
}
