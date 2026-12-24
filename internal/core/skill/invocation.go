package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

// InvocationAction shares discovery/submission admission for explicit callback
// commands. Call before any outer cost, item consumption or durable mutation.
// Passing primitive job/gem definitions never enables an indirect closure.
func (d BattleDefinitions) InvocationAction(s *corebattle.LifetimeState, c *corebattle.CallbackContext, ids []string, rng random.Generator) ([]corebattle.CallbackInvocation, error) {
	ops := make([]corebattle.CallbackInvocation, 0, len(ids))
	for _, id := range ids {
		ops = append(ops, corebattle.CallbackInvocation{Kind: "entry", EntryID: id})
	}
	if err := s.ValidateInvocations(c, d.Invocations, ops, rng); err != nil {
		return nil, err
	}
	return ops, nil
}

type frameContext[T any] interface {
	*T
	FrameTarget() *corebattle.TargetContext
	FrameArguments() *corebattle.Arguments
}

type frameMethod[P any] func(*corebattle.LifetimeState, P, string, random.Generator) error

// frameInvocation binds a context's frame-driven entry: admission runs validate
// on a copy, or nothing when the entry has no start rule of its own (nil);
// execution snapshots c (and each extra rollback) before binding the
// frame's targets/arguments and copies them back after Apply.
func frameInvocation[T any, P frameContext[T]](c P, id string, validate, apply frameMethod[P], extra ...func(*corebattle.CallbackContext)) corebattle.CallbackDefinition {
	bind := func(c P, f *corebattle.CallbackContext) {
		*c.FrameTarget(), *c.FrameArguments() = f.TargetContext, append([]string(nil), f.Arguments...)
	}
	return corebattle.CallbackDefinition{
		Validate: func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) error {
			if c == nil {
				return corebattle.ErrUnsupportedEffect
			}
			if validate == nil {
				return nil
			}
			child := *c
			bind(&child, f)
			return validate(s, &child, id, random.Default())
		},
		Execute: func(s *corebattle.LifetimeState, f *corebattle.CallbackContext, rng random.Generator) error {
			if c == nil {
				return corebattle.ErrUnsupportedEffect
			}
			rollbackContext[T](f, c)
			for _, rollback := range extra {
				rollback(f)
			}
			bind(c, f)
			err := apply(s, c, id, rng)
			f.TargetContext, f.Arguments = *c.FrameTarget(), *c.FrameArguments()
			return err
		},
	}
}

func rollbackContext[T any](f *corebattle.CallbackContext, c *T) {
	if c != nil {
		snapshotOwner(f, c)
		f.BindCounters(c)
	}
}

// Owners that copy the whole damage frame back must not also add recoil deltas.
func snapshotOwner[T any](f *corebattle.CallbackContext, c *T) {
	saved := *c
	f.OnRollback(func() { *c = saved })
}

func rollbackStageLoaded(f *corebattle.CallbackContext, loaded *bool) {
	if loaded == nil {
		return
	}
	saved := *loaded
	f.OnRollback(func() { *loaded = saved })
}

func frameTarget(f *corebattle.CallbackContext) string {
	if len(f.Arguments) > 0 {
		return f.Arguments[0]
	}
	return ""
}

func consumeFrameTarget(f *corebattle.CallbackContext) {
	if len(f.Arguments) > 0 {
		f.Arguments = f.Arguments[1:]
	}
}
