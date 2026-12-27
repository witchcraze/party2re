package adventure

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/runhost"
)

// combatTravelInput is a destination, never a participant name or target ID.
type combatTravelInput struct {
	Floor              int
	DestinationStageID string
}

// selectableStages are the destinations item-184 chooses from.
var selectableStages = []string{"stage-23", "stage-25"}

// travelInputs lists the floors or stages tool admits as its input now.
func (s *NormalRunService) travelInputs(r *NormalRun, actor, tool string, reset *corebattle.EquipmentResetContext) ([]runhost.InputChoice, error) {
	var inputs []runhost.InputChoice
	switch tool {
	case "item-150":
		for floor := 1; floor <= BossFloor; floor++ {
			inputs = append(inputs, runhost.InputChoice{Value: strconv.Itoa(floor)})
		}
	case "item-184":
		for _, id := range selectableStages {
			stage, err := s.cfg.Stages.FindByID(id)
			if err != nil {
				return nil, fmt.Errorf("%w: %w", corebattle.ErrInternal, err)
			}
			inputs = append(inputs, runhost.InputChoice{Value: id, Name: stage.Name})
		}
	}
	kept := make([]runhost.InputChoice, 0, len(inputs))
	for _, choice := range inputs {
		input, ok := travelInput(tool, choice.Value)
		if !ok {
			continue
		}
		err := s.validateCombatTravel(r, actor, tool, input, reset)
		if err == nil {
			kept = append(kept, choice)
			continue
		}
		if errors.Is(err, corebattle.ErrChoiceUnavailable) ||
			errors.Is(err, ErrInvalidCrawlMode) ||
			errors.Is(err, ErrInvalidFloorAction) ||
			errors.Is(err, runhost.ErrConflict) ||
			errors.Is(err, ErrNotParticipant) ||
			errors.Is(err, ErrUnconsciousCharacter) {
			continue
		}
		return nil, err
	}
	return kept, nil
}

// combatTravelTransition is operation-local. The command consumer binds and
// consumes its owned instance and runs the player step before saving the run.
type combatTravelTransition struct {
	Consume bool
	Reload  bool
	// A genuine job-driven stage19 treasure creation, consumed once by Command.
	UnsealDemonKing bool
	narration       []corebattle.Narration
}

// validateCombatTravel is pure admission for these finite tool callbacks.
// Incapacitation, whole-action tails and instance ownership stay with the host executor.
func (s *NormalRunService) validateCombatTravel(r *NormalRun, actor, tool string, input combatTravelInput, reset *corebattle.EquipmentResetContext) error {
	if r == nil || !slices.Contains(r.Roster, actor) || r.Actor(actor) == nil {
		return ErrNotParticipant
	}
	if r.Actor(actor).HP <= 0 {
		return ErrUnconsciousCharacter
	}
	if _, err := ValidateCrawlMode(r.Mode); err != nil && tool != "item-083" {
		return fmt.Errorf("%w: %w", corebattle.ErrChoiceUnavailable, err)
	}
	stage := travelStage(tool, input)
	switch tool {
	case "item-071":
		gear := r.Actor(actor).Gear
		if gear == nil || gear.WeaponID != "weapon-35" || gear.ArmorID != "armor-37" {
			return runhost.ErrConflict
		}
	case "item-184":
		if !slices.Contains(selectableStages, stage) {
			return runhost.ErrConflict
		}
	case "item-150":
		if input.Floor < 1 || input.Floor > BossFloor {
			return ErrInvalidFloorAction
		}
		if reset == nil || reset.ActorID != actor {
			return corebattle.ErrInternal
		}
		if r.Stage.Ordinary == nil {
			return corebattle.ErrChoiceUnavailable
		}
		if !slices.Equal(reset.EnemyIDs, r.Enemies) {
			return corebattle.ErrInternal
		}
		for _, a := range r.Battle.Actors {
			// shortcut: a member dismissed earlier in the operation stays a gate; upgrade with an original-side projection.
			if a.RosterDetached {
				return corebattle.ErrChoiceUnavailable
			}
		}
		for _, id := range r.Enemies {
			if a := r.Actor(id); a == nil || !a.NPC || a.EncounterIdentity == "" {
				return corebattle.ErrInternal
			}
		}
		if err := battle.ValidateResetAll(&r.Battle, reset, s.cfg.RNG); err != nil {
			return err
		}
		if err := s.validateTravelEncounter(r.Stage); err != nil {
			return err
		}
	case "item-066", "item-067", "item-068", "item-069", "item-070", "item-104", "item-083", "item-107":
	default:
		return corebattle.ErrChoiceUnavailable
	}
	if stage != "" {
		if _, err := s.cfg.Stages.FindByID(stage); err != nil {
			return fmt.Errorf("%w: %w", corebattle.ErrInternal, err)
		}
	}
	return nil
}

func travelStage(tool string, input combatTravelInput) string {
	switch tool {
	case "item-066":
		return "stage-15"
	case "item-067":
		return "stage-16"
	case "item-068":
		return "stage-17"
	case "item-069":
		return "stage-18"
	case "item-070":
		return "stage-19"
	case "item-071":
		return "stage-20"
	case "item-104":
		return "stage-21"
	case "item-184":
		return input.DestinationStageID
	}
	return ""
}

// applyCombatTravel mutates the already locked run inside Command. It neither
// settles assets nor runs action tails; external failure rolls back that SQL
// transaction. Selection/support errors are rejected before mutation or draws.
func (s *NormalRunService) applyCombatTravel(ctx context.Context, r *NormalRun, actor, tool string, input combatTravelInput, reset *corebattle.EquipmentResetContext) (combatTravelTransition, error) {
	if err := s.validateCombatTravel(r, actor, tool, input, reset); err != nil {
		return combatTravelTransition{}, err
	}
	if err := ctx.Err(); err != nil {
		return combatTravelTransition{}, err
	}
	t := combatTravelTransition{Consume: true}
	narrate := func(n corebattle.Narration) {
		n.Actor = actor
		t.narration = append(t.narration, n)
	}
	if stage := travelStage(tool, input); stage != "" {
		destination, err := s.cfg.Stages.FindByID(stage)
		if err != nil {
			return combatTravelTransition{}, err
		}
		r.Stage = destination
		r.StageID = destination.ID
		r.Round = 1
		narrate(stageTravel(tool, destination.Name))
		return t, nil
	}
	switch tool {
	case "item-083":
		narrate(corebattle.Narration{Kind: corebattle.NarrateWingThrown, Item: tool})
		if _, err := ValidateCrawlMode(r.Mode); err == nil && r.Round < 9 {
			r.Round++
		} else {
			narrate(corebattle.Narration{Kind: corebattle.NarrateErased})
		}
	case "item-107":
		r.Round = BossFloor
		narrate(corebattle.Narration{Kind: corebattle.NarrateKeyRaised, Item: tool})
	case "item-150":
		frame := *reset
		if err := battle.ResetAll(&r.Battle, &frame, s.cfg.RNG); err != nil {
			return combatTravelTransition{}, err
		}
		reset.Cursor = frame.Cursor
		replacement, err := s.replaceCombatEncounter(ctx, r, actor, input.Floor, battle.BlessingNone)
		if err != nil {
			return combatTravelTransition{}, err
		}
		replacement.Consume = true
		replacement.narration = []corebattle.Narration{{Kind: corebattle.NarrateWarped, Name: r.Stage.Name, Amount: input.Floor}}
		return replacement, nil
	}
	return t, nil
}

// stageTravel is a stage tool's own text.
func stageTravel(tool, stage string) corebattle.Narration {
	switch tool {
	case "item-066", "item-069":
		return corebattle.Narration{Kind: corebattle.NarrateTravelInto, Item: tool}
	case "item-067":
		return corebattle.Narration{Kind: corebattle.NarrateTravelInvited, Name: stage}
	case "item-068", "item-070":
		return corebattle.Narration{Kind: corebattle.NarrateTravelReached, Name: stage}
	case "item-071":
		return corebattle.Narration{Kind: corebattle.NarrateTravelSky}
	}
	return corebattle.Narration{Kind: corebattle.NarrateTravelInto, Name: stage}
}

func (s *NormalRunService) validateTravelEncounter(stage Stage) error {
	table := stage.Ordinary
	if table.PartyCopy {
		return nil
	}
	if len(table.BossRosters) == 0 || len(table.MonsterIDs) == 0 {
		return corebattle.ErrInternal
	}
	for _, branch := range append([][]string{table.MonsterIDs}, table.BossRosters...) {
		if len(branch) == 0 {
			return corebattle.ErrInternal
		}
		for _, id := range branch {
			if _, err := s.cfg.Monsters.FindByID(id); err != nil {
				return fmt.Errorf("%w: %w", corebattle.ErrInternal, err)
			}
		}
	}
	for _, position := range table.Appears {
		if position < 0 || position >= len(table.MonsterIDs) {
			return corebattle.ErrInternal
		}
	}
	return nil
}

func (s *NormalRunService) replaceCombatEncounter(ctx context.Context, r *NormalRun, actor string, floor int, blessing battle.Blessing) (combatTravelTransition, error) {
	r.DiscardEncounter()
	r.Round = floor
	var err error
	switch floor {
	case TreasureRoomFloor:
		err = s.createTreasureEncounter(ctx, r, actor, blessing)
	case EXTreasureFloor:
		err = s.createEXTreasure(r, actor, blessing)
	default:
		err = s.createEncounter(ctx, r, actor)
	}
	if err != nil {
		return combatTravelTransition{}, err
	}
	return combatTravelTransition{Reload: true}, nil
}

// prepareStoredToolTravel adapts these tools for job50's stored invocation. The
// consumer registers the port on its JobAssetContext and finishes the returned
// transition's tail; the stored instance is consumed only through
// the host's asset-session outcome, so the transition never consumes a held tool.
// Transaction: enclosing Command; no independent commit.
func (s *NormalRunService) prepareStoredToolTravel(ctx context.Context, r *NormalRun, actor string, reset *corebattle.EquipmentResetContext) (*corebattle.StoredToolTravel, *combatTravelTransition) {
	transition := &combatTravelTransition{}
	input := travelInput
	return &corebattle.StoredToolTravel{
		Validate: func(tool, target string) (bool, error) {
			value, ok := input(tool, target)
			if !ok {
				return false, nil
			}
			return true, s.validateCombatTravel(r, actor, tool, value, reset)
		},
		Apply: func(state *corebattle.LifetimeState, tool, target string, frame corebattle.TargetContext) (corebattle.TargetContext, error) {
			value, ok := input(tool, target)
			if !ok {
				return frame, corebattle.ErrInternal
			}
			t, err := s.applyCombatTravel(ctx, r, actor, tool, value, reset)
			if err != nil {
				return frame, err
			}
			state.Narrate(t.narration...)
			t.Consume = false
			*transition = t
			frame.EnemyIDs, frame.MemberOnlyIDs = slices.Clone(r.Enemies), nil
			return frame, nil
		},
	}, transition
}

// travelTools are the finite travel callbacks, held or stored.
var travelTools = []string{"item-066", "item-067", "item-068", "item-069", "item-070", "item-071", "item-083", "item-104", "item-107", "item-150", "item-184"}

// travelInput reads tool's destination; the other travel tools ignore the text.
// It returns ok=false when tool is not a travel tool.
func travelInput(tool, target string) (combatTravelInput, bool) {
	var input combatTravelInput
	switch tool {
	case "item-150":
		input.Floor, _ = strconv.Atoi(target) // Text that is no number is no floor either.
	case "item-184":
		input.DestinationStageID = target
	default:
		if !slices.Contains(travelTools, tool) {
			return input, false
		}
	}
	return input, true
}
