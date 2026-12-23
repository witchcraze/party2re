package skill

import (
	"strings"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

// RegisterArithmetic binds the eleven intrinsic bodies and full ordered table
// contributions. Unbound job31 positions still prevent a partial random pool.
func (d *BattleDefinitions) RegisterArithmetic(c *corebattle.ArithmeticContext) {
	if d.ArithmeticSkills == nil {
		d.ArithmeticSkills = make(map[string]bool)
	}
	inv := d.invocations()
	for _, job := range []int{31, 72} {
		entries := corebattle.JobEntries(job)
		for _, entry := range entries {
			if arithmeticEntry(entry.ID) {
				d.ArithmeticSkills[entry.ID] = true
				inv.Entries[entry.ID] = d.ArithmeticInvocation(c, entry.ID)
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

// ArithmeticInvocation retains positional identity and the live argument frame.
// Only selectors use the submitted-text/last-discovered-name lookup.
func (d BattleDefinitions) ArithmeticInvocation(c *corebattle.ArithmeticContext, id string) corebattle.CallbackDefinition {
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
			child, target, err := context(frame)
			if err != nil {
				return err
			}
			selected, _, err := child.ArithmeticSelection(id)
			if err != nil {
				return err
			}
			if selected != "" && selected != id {
				def := d.Invocations.Entries[selected]
				if def.Validate == nil || def.Execute == nil {
					return corebattle.ErrUnsupportedEffect
				}
			}
			_, err = d.ArithmeticAction(s, &child, id, target, random.Default())
			return err
		},
		Execute: func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext, rng random.Generator) error {
			child, target, err := context(frame)
			if err != nil {
				return err
			}
			if _, err := d.ArithmeticAction(s, &child, id, target, rng); err != nil {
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
