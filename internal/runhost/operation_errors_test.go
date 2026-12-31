package runhost

import (
	"errors"
	"slices"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/core/skill"
)

func TestDiscoverOperationsPropagatesNilPortErrors(t *testing.T) {
	t.Run("nil Damage port on attack returns ErrInternal", func(t *testing.T) {
		r, ctx := operationFixture()
		ctx.Callback.Damage = nil

		if _, err := r.DiscoverOperations(Command{ActorID: "a"}, ctx, nil); !errors.Is(err, corebattle.ErrInternal) {
			t.Fatalf("DiscoverOperations err = %v, want ErrInternal", err)
		}
		if _, err := r.parseOperation(Command{ActorID: "a", Action: "attack", TargetID: "c"}, ctx, nil); !errors.Is(err, corebattle.ErrInternal) {
			t.Fatalf("parseOperation err = %v, want ErrInternal", err)
		}
	})

	t.Run("nil Tools port on held tool returns ErrInternal", func(t *testing.T) {
		r, ctx := operationFixture()
		r.Actor("a").HeldToolID = new("item-001")
		var defs skill.BattleDefinitions
		defs.RegisterPlayerCallbacks(skill.PlayerCallbackContexts{
			BaseGuard:       &corebattle.BaseGuardContext{DamageContext: *ctx.Callback.Damage},
			BasicMagic:      &corebattle.BasicMagicContext{DamageContext: *ctx.Callback.Damage},
			ProtectiveMagic: &corebattle.ProtectiveMagicContext{DamageContext: *ctx.Callback.Damage},
			Transformations: &corebattle.TransformationContext{EffectContext: corebattle.EffectContext{RequesterGender: "m"}},
			Revival:         &corebattle.RevivalContext{},
		}, 2)
		ctx.Definitions = defs

		if _, err := r.DiscoverOperations(Command{ActorID: "a"}, ctx, nil); !errors.Is(err, corebattle.ErrInternal) {
			t.Fatalf("DiscoverOperations err = %v, want ErrInternal", err)
		}
	})

	t.Run("ToolInputs returning ErrInternal propagates", func(t *testing.T) {
		r, ctx := operationFixture()
		r.Actor("a").HeldToolID = new("item-150")
		ctx.Definitions.Invocations.Entries["tool-150"] = corebattle.CallbackDefinition{
			Validate: func(*corebattle.LifetimeState, *corebattle.CallbackContext) error { return nil },
			Execute:  func(*corebattle.LifetimeState, *corebattle.CallbackContext, random.Generator) error { return nil },
		}
		ctx.ToolInputs = func(string) ([]InputChoice, error) {
			return nil, corebattle.ErrInternal
		}

		if _, err := r.DiscoverOperations(Command{ActorID: "a"}, ctx, nil); !errors.Is(err, corebattle.ErrInternal) {
			t.Fatalf("DiscoverOperations err = %v, want ErrInternal", err)
		}
	})
}

// Regression test for #4542: between encounters (no opposing actors), a player
// with item-165 and a living calling-59 helper must be able to discover and
// parse job-59-dismiss without missing EnemyTeamID causing ErrInternal.
func TestBetweenEncounterCallingDismissAdmitted(t *testing.T) {
	r := &State{
		Round:    1,
		LeaderID: "a",
		Roster:   []string{"a"},
		Battle: corebattle.LifetimeState{Actors: []corebattle.LifetimeActor{
			{
				Participant: corebattle.Participant{
					ID: "a", Name: "Alice", TeamID: "party",
					HP: 100, MaxHP: 100, MP: 100, MaxMP: 100,
					ItemDefinitionIDs: []string{"item-165"},
					Gear:              &corebattle.BattleGearStats{},
				},
				Jobs: corebattle.BattleJobs{JobID: "job-59", OldJobID: "job-59", OldSP: 11},
			},
			{
				Participant: corebattle.Participant{
					ID: "helper", Name: "Slime", TeamID: "party",
					HP: 50, MaxHP: 50,
					Gear: &corebattle.BattleGearStats{},
				},
				RosterIdentity: "calling-59",
			},
		}},
	}
	state, frame, inspection, err := r.ProjectCombat("a")
	if err != nil {
		t.Fatal(err)
	}
	if len(frame.EnemyIDs) != 0 || len(frame.MemberOnlyIDs) != 0 {
		t.Fatalf("expected no opposing actors between encounters, got %+v", frame)
	}
	level := 20
	seals := corebattle.WeaponSealTable{}
	requester := &corecharacter.Character{ID: "a", Name: "Alice", JobID: "job-59", Level: level}
	ports := newRunPorts(frame, &level, &seals, state.Fields.Current(), nil, false, random.Default())
	contexts := ports.callbacks(RoomCombat{}, &state, requester, inspection, &ports.damage)
	var defs skill.BattleDefinitions
	defs.RegisterPlayerCallbacks(contexts, len(frame.PartyIDs))
	op := OperationContext{
		Definitions: defs,
		Callback:    corebattle.CallbackContext{TargetContext: frame, Damage: &ports.damage, Status: ports.status, Defeat: ports.defeat, Inspection: inspection},
		Requester:   requester,
	}

	choices, err := r.DiscoverOperations(Command{ActorID: "a"}, op, nil)
	if err != nil {
		t.Fatalf("DiscoverOperations err = %v", err)
	}
	idx := slices.IndexFunc(choices, func(c OperationChoice) bool { return c.Action == "job-59-dismiss" })
	if idx < 0 || choices[idx].Gated {
		t.Fatalf("expected ungated job-59-dismiss, got %+v", choices)
	}
	if _, err := r.parseOperation(Command{ActorID: "a", Action: "job-59-dismiss"}, op, nil); err != nil {
		t.Fatalf("parseOperation job-59-dismiss err = %v", err)
	}
}
