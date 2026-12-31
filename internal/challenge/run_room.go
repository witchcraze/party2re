package challenge

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/progression"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/validation"
)

// stageRoom is the Challenge room library (vs_challenge.cgi) the run host
// consults inside its command transaction.
type stageRoom struct{ s *RunService }

// StageObservation identifies the catalog stage of an enrolled Challenge room.
type StageObservation struct {
	StageName  string
	Background string // asset ID
}

func (room stageRoom) observe(r *Run, _ string) any {
	tier := room.s.cfg.Tiers[r.Admission.StageID]
	return StageObservation{StageName: tier.Name, Background: tier.Background()}
}

// Prepare checks the room name and fixes the stage; Challenge has no season
// or mode selection.
func (room stageRoom) Prepare(a *runhost.Admission) error {
	name, err := validation.ValidateQuestName(a.Name)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidName, err)
	}
	a.Name, a.StageID, a.Season, a.Mode = name, strings.TrimSpace(a.StageID), "", ""
	tier, ok := room.s.cfg.Tiers[a.StageID]
	if !ok {
		return ErrTierNotFound
	}
	if len(a.CharacterIDs) > tier.MaxParticipants {
		return ErrTooManyPartyMembers
	}
	return nil
}

// AdmitMember applies the creator's room gates to a solo room. A Challenge
// lobby gated its creator and joiners already, and the first すすむ re-checks
// no one (vs_challenge.cgi:36–55).
func (room stageRoom) AdmitMember(ctx context.Context, r *Run, id string) error {
	if r.Admission.PartyID != "" {
		return nil
	}
	c, err := room.s.cfg.Characters.FindByID(ctx, id)
	if err != nil {
		return err
	}
	return room.s.cfg.Tiers[r.Admission.StageID].Admit(c, id == r.Admission.ActorID)
}

// Admit applies the creator's stage gates (quest.cgi:539–540,712) and every
// member's join condition and stocked level-up (quest.cgi:928–972).
func (tier ChallengeTier) Admit(c corecharacter.Character, creator bool) error {
	if creator {
		stage, err := strconv.Atoi(tier.ID)
		if err != nil {
			return ErrTierNotFound
		}
		if stage*2 > c.JobLevel+1 {
			return ErrJobLevelTooLow
		}
		if tier.NeedOverLv && c.Level <= progression.MaxLevel {
			return ErrNeedOverLvNotMet
		}
		if !tier.NeedOverLv && c.Level > progression.MaxLevel {
			return ErrLevelTooHigh
		}
	}
	if next, err := progression.ExperienceForNextLevel(c.Level); err == nil && c.Experience >= next {
		return ErrPendingLevelUp
	}
	if err := corecharacter.ValidateNeedJoin(tier.NeedJoin, c); err != nil {
		return fmt.Errorf("%w: %v", ErrNeedJoinNotMet, err)
	}
	return nil
}

// Open starts with the record captured at room creation (quest.cgi:732–740).
func (room stageRoom) Open(ctx context.Context, r *Run) (func(context.Context) error, error) {
	if record := r.Admission.ChallengeRecord; record != nil {
		r.Record = *record
		return nil, nil
	}
	// Solo rooms capture the record at enrollment.
	r.Admission.StageName = room.s.cfg.Tiers[r.Admission.StageID].Name
	var err error
	r.Record, err = ReadStageRecord(ctx, room.s.cfg.HallOfFame, r.Admission.StageID)
	return nil, err
}

func (stageRoom) Actions() []string { return []string{"advance"} }

func (room stageRoom) Act(ctx context.Context, r *Run, cmd runhost.Command) (runhost.Effects, error) {
	return room.s.advance(ctx, r, cmd.ActorID)
}

// Exit is nigeru's Challenge part; Challenge has no calm mode.
func (room stageRoom) Exit(r *Run, actor string) (runhost.Earnings, int, error) {
	return r.DefaultExit(actor, room.s.cfg.RNG)
}

func (stageRoom) Conditional(*Run) bool { return false }

// Choices are add_battle_action's しらべる while a box remains and すすむ once
// no enemy or box remains (vs_challenge.cgi:21–30).
func (stageRoom) Choices(r *Run, _ string) []runhost.Choice {
	var choices []runhost.Choice
	if hasBoxes(r) {
		choices = append(choices, runhost.ChestChoice)
	}
	if !r.LivingEnemies() {
		choices = append(choices, runhost.Choice{Action: "advance", Source: "すすむ"})
	}
	return choices
}

// Responds is false while a box leads the enemies (vs_challenge.cgi:22–23).
func (stageRoom) Responds(r *Run) bool { return !hasBoxes(r) }

func hasBoxes(r *Run) bool { return slices.ContainsFunc(r.Boxes, runhost.TreasureBox.IsUnopened) }

// treasureRetry is job 78's トレハンのいじ. Only set_monster loads the stage's
// @treasures (vs_challenge.cgi:58–60), so a retried chest holds the weekday orb.
func (room stageRoom) treasureRetry(ctx context.Context, r *Run, actorID string) runhost.JobRoom {
	validate := func(id string) error {
		if id != "job-78-entry-6" {
			return corebattle.ErrChoiceUnavailable
		}
		if r.Actor(actorID) == nil {
			return corebattle.ErrInternal
		}
		return nil
	}
	return runhost.JobRoom{Validate: validate, Apply: func(id string) error {
		if err := validate(id); err != nil {
			return err
		}
		return room.s.addTreasure(ctx, r, actorID, r.Actor(actorID).TeamID, nil)
	}}
}

// Combat binds summons only while the room's saved $win is zero.
func (room stageRoom) Combat(ctx context.Context, r *Run, actor string, _ *corebattle.EquipmentResetContext, _ bool) (runhost.RoomCombat, error) {
	combat := runhost.RoomCombat{JobRoom: room.treasureRetry(ctx, r, actor), Win: r.Record > 0}
	if !combat.Win {
		pool := room.s.summons[r.Admission.StageID]
		combat.Summons = func() runhost.Summons { return pool }
	}
	return combat, nil
}
