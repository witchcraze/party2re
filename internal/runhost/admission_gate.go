package runhost

import (
	"context"
	"slices"
)

// BusySource reports whether an actor is occupied by a named activity kind.
type BusySource struct {
	Kind string
	Busy func(ctx context.Context, actor string) (bool, error)
}

// AdmissionGate composes named feature busy checks into a combat entry gate.
// Any source reporting busy rejects with ErrBusy.
type AdmissionGate struct {
	sources []BusySource
}

// NewAdmissionGate constructs an AdmissionGate from the given busy sources.
func NewAdmissionGate(sources ...BusySource) *AdmissionGate {
	return &AdmissionGate{sources: slices.Clone(sources)}
}

// Check rejects with ErrBusy if any registered source reports actor as busy.
func (g *AdmissionGate) Check(ctx context.Context, actor string) error {
	return g.check(ctx, actor, nil)
}

// CheckExcept returns a check function that skips sources matching any skipped kind.
func (g *AdmissionGate) CheckExcept(skip ...string) func(context.Context, string) error {
	skipped := slices.Clone(skip)
	return func(ctx context.Context, actor string) error {
		return g.check(ctx, actor, skipped)
	}
}

func (g *AdmissionGate) check(ctx context.Context, actor string, skip []string) error {
	for _, src := range g.sources {
		if src.Busy == nil || slices.Contains(skip, src.Kind) {
			continue
		}
		busy, err := src.Busy(ctx, actor)
		if err != nil {
			return err
		}
		if busy {
			return ErrBusy
		}
	}
	return nil
}
