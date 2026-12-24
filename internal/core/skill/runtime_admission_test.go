package skill

import (
	"encoding/json"
	"errors"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

type constantDraws float64

func (r constantDraws) Float64() float64 { return float64(r) }
func (r constantDraws) Intn(n int) int   { return int(float64(r) * float64(n)) }

// registerUnsupported adds a registered body that rejects when reached.
func registerUnsupported(d *BattleDefinitions) {
	d.Invocations.Entries["unsupported"] = corebattle.CallbackDefinition{
		Validate: func(*corebattle.LifetimeState, *corebattle.CallbackContext) error { return nil },
		Execute: func(*corebattle.LifetimeState, *corebattle.CallbackContext, random.Generator) error {
			return corebattle.ErrUnsupportedEffect
		},
	}
}

// assertAtomicAfterUnknown is the contract for slots after an unknown
// predecessor: admission checks registration only, and execution either
// completes or rejects with the caller's state and context restored.
func assertAtomicAfterUnknown(t *testing.T, s *corebattle.LifetimeState, f *corebattle.CallbackContext, d BattleDefinitions, ids ...string) error {
	t.Helper()
	ops, err := d.InvocationAction(s, f, ids, noArithmeticDraws{t})
	if err != nil {
		t.Fatal("unknown predecessor rejected at admission", ids, err)
	}
	err = applyAtomically(t, s, f, d, ops, constantDraws(.5))
	if err != nil && !errors.Is(err, corebattle.ErrUnsupportedEffect) && !errors.Is(err, corebattle.ErrInvalidParticipant) {
		t.Fatal(ids, err)
	}
	return err
}

// rejectedAction submits ids and runs them with every chance succeeding. The
// action may fail before or during its effects; either way nothing may change.
func rejectedAction(t *testing.T, s *corebattle.LifetimeState, f *corebattle.CallbackContext, d BattleDefinitions, ids ...string) error {
	t.Helper()
	before := actionSnapshot(t, s, f)
	ops, err := d.InvocationAction(s, f, ids, noArithmeticDraws{t})
	if err == nil {
		return applyAtomically(t, s, f, d, ops, constantDraws(0))
	}
	if after := actionSnapshot(t, s, f); after != before {
		t.Fatal("admission changed the caller", ids, after)
	}
	return err
}

func applyAtomically(t *testing.T, s *corebattle.LifetimeState, f *corebattle.CallbackContext, d BattleDefinitions, ops []corebattle.CallbackInvocation, rng random.Generator) error {
	t.Helper()
	before := actionSnapshot(t, s, f)
	err := s.ApplyInvocations(f, d.Invocations, ops, rng)
	if err != nil {
		if after := actionSnapshot(t, s, f); after != before {
			t.Fatal("rejected execution was not restored", ops, after)
		}
	}
	return err
}

func actionSnapshot(t *testing.T, s *corebattle.LifetimeState, f *corebattle.CallbackContext) string {
	t.Helper()
	var damage any
	if f.Damage != nil {
		damage = struct {
			Target                                  corebattle.TargetContext
			DamageCalls, AreaDamageCalls            int
			HealCalls, PartyHealCalls, TensionCalls int
			Item185, Bow, Additional, ActorNPC      bool
			RequesterLevel                          *int
			End                                     corebattle.EndProcessing
			GuaranteedHit, Ordered                  bool
			Cursor                                  corebattle.TargetCursor
			ToolCategory                            corebattle.ToolCategoryContext
		}{
			f.Damage.TargetContext, f.Damage.DamageCalls, f.Damage.AreaDamageCalls,
			f.Damage.HealCalls, f.Damage.PartyHealCalls, f.Damage.TensionCalls,
			f.Damage.Item185Activated, f.Damage.BowEffect, f.Damage.AdditionalEffect, f.Damage.ActorNPC,
			f.Damage.RequesterLevel, f.Damage.End, f.Damage.GuaranteedHit, f.Damage.Ordered,
			f.Damage.Cursor, f.Damage.ToolCategory,
		}
	}
	var defeat any
	if f.Defeat != nil {
		defeat = struct {
			Target      corebattle.TargetContext
			Reset       corebattle.EquipmentResetContext
			FieldAtLoad string
		}{f.Defeat.TargetContext, f.Defeat.EquipmentResetContext, f.Defeat.FieldAtLoad}
	}
	raw, err := json.Marshal([]any{s, f.TargetContext, f.Arguments, f.ArithmeticDivisor, damage, f.Status, defeat, f.Assets})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
