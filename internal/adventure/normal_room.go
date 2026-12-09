package adventure

import (
	"context"
	"fmt"
	"strings"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/validation"
)

// stageRoom is the Adventure stage room library (vs_monster.cgi) the run host
// consults inside its command transaction.
type stageRoom struct{ s *NormalRunService }

func (stageRoom) Prepare(a *runhost.Admission) error {
	name, err := validation.ValidateQuestName(a.Name)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidQuestName, err)
	}
	mode, err := ValidateCrawlMode(a.Mode)
	if err != nil {
		return err
	}
	a.Name, a.Mode, a.StageID = name, mode, strings.TrimSpace(a.StageID)
	return nil
}

func (room stageRoom) AdmitMember(ctx context.Context, r *NormalRun, id string) error {
	// Only the room creator passes the stage gate (quest.cgi:518–524): a Party
	// lobby checked its creator when created, and neither add_member nor the
	// first すすむ re-checks members (vs_monster.cgi:56–82).
	if r.Admission.PartyID != "" {
		return nil
	}
	c, err := room.s.cfg.Characters.FindByID(ctx, id)
	if err != nil {
		return err
	}
	return room.s.cfg.Stages.CanAccessStageAt(c, r.Admission.StageID, r.StartedAt)
}

// Open fixes the stage, season and room-creation EX draw. A solo daily-once
// stage claims the entry lock with the run identity as its token.
func (room stageRoom) Open(ctx context.Context, r *NormalRun) (func(context.Context) error, error) {
	s, a := room.s, r.Admission
	stage, err := s.cfg.Stages.FindByID(a.StageID)
	if err != nil {
		return nil, err
	}
	leader, err := s.cfg.Characters.FindByID(ctx, a.ActorID)
	if err != nil {
		return nil, err
	}
	var release func(context.Context) error
	if stage.DailyOnce && a.PartyID == "" {
		if s.cfg.OnceQuota == nil {
			return nil, runhost.ErrUnavailable
		}
		// A failed earlier attempt may own this token but no committed receipt.
		// The admission lock and receipt check make only that token releasable.
		if release, err = s.cfg.OnceQuota.Reacquire(ctx, a.ActorID, r.ID); err != nil {
			return nil, err
		}
	}
	season := a.Season
	if a.PartyID == "" && season == "" {
		// Solo room creation selects its season here; Party selected it at lobby creation.
		season = stage.SelectSeason(s.cfg.RNG.Intn).Season
	}
	r.Mode, r.Color = a.Mode, leader.Color
	r.Stage = stage.OrdinarySeason(season)
	r.RecordSeason = r.Stage.Season
	// quest.cgi:596–600: one EX draw after season selection, never repeated by travel.
	r.EXUnlocked = r.Stage.exMarker() == markerRoomCreation && s.cfg.RNG.Intn(3) == 0
	return release, nil
}

func (stageRoom) Actions() []string { return []string{"advance"} }

func (room stageRoom) Act(ctx context.Context, r *NormalRun, cmd runhost.Command) (runhost.Effects, error) {
	if err := room.s.advance(ctx, r, cmd.ActorID); err != nil {
		return runhost.Effects{}, err
	}
	return runhost.Effects{NPCComment: true, ResponseDisabled: true, UnsealDemonKing: r.Stage.UnsealsOnTreasure && r.Round == TreasureRoomFloor}, nil
}

func (room stageRoom) Exit(r *NormalRun, actor string) (runhost.Earnings, int, error) {
	bonus, _, err := r.DefaultExit(actor, room.s.cfg.RNG)
	if err != nil {
		return runhost.Earnings{}, 0, err
	}
	return bonus, CalculateExitFatigue(r.Round, r.Mode), nil
}

func (room stageRoom) Record(ctx context.Context, r *NormalRun, actor, disposition string) error {
	p := r.Recipients[actor]
	outcome := corebattle.OutcomeDraw
	winner := ""
	if disposition == "timeout" {
		outcome = corebattle.Outcome("timeout")
	} else if a := r.Actor(actor); a != nil && a.HP <= 0 {
		outcome = corebattle.OutcomeDefeat
	} else if r.StageCleared {
		outcome, winner = corebattle.OutcomeWin, actor
	}
	return room.s.cfg.History.Save(ctx, Adventure{ID: room.s.ID(r.ID + ":" + actor), CharacterID: actor, Type: r.Admission.StageID, StageID: r.Admission.StageID, Season: r.RecordSeason, SeasonalSubID: SeasonToSubID(r.RecordSeason), StartedAt: r.StartedAt, FloorsCleared: r.FloorsCleared, IsCleared: r.StageCleared, PartySize: len(r.Admission.CharacterIDs), ExperienceReward: p.Applied.EXP, Resolved: true, BattleResult: corebattle.Result{Outcome: outcome, WinnerID: winner, Reward: runhost.Reward(p.Applied)}})
}

// sceneView is get_header_data (vs_monster.cgi:19–33).
func sceneView(r *NormalRun) runhost.SceneView {
	background := r.Stage.ID
	if r.Stage.Season != "" {
		background += "-" + r.Stage.Season
	}
	return runhost.SceneView{Title: r.Stage.Name, Floor: r.Round, Background: background, Color: r.Color}
}

func (stageRoom) Conditional(r *NormalRun) bool { return r.Mode == CrawlModeTry }
