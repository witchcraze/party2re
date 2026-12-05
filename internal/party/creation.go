package party

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
)

// CreateParty creates a new party with the creator as leader.
func (s *Service) CreateParty(ctx context.Context, leaderCharID string, req CreatePartyRequest) (PartyDetail, error) {
	if err := ValidatePartyName(req.Name); err != nil {
		return PartyDetail{}, err
	}
	var stage adventure.Stage
	mode, maxMembers := "", req.MaxMembers
	switch req.Kind {
	case "":
		var err error
		if mode, err = ValidatePartyMode(req.Mode); err != nil {
			return PartyDetail{}, err
		}
		if stage, err = s.stages.FindByID(req.StageID); err != nil {
			return PartyDetail{}, ErrStageNotFound
		}
	case KindChallenge:
		// The stage file fixes the cap and join condition (quest.cgi:719–722).
		cs, err := s.findChallengeStage(req.StageID)
		if err != nil {
			return PartyDetail{}, err
		}
		stage = adventure.Stage{ID: req.StageID, Name: cs.Name}
		maxMembers, req.NeedJoin = cs.MaxMembers, cs.NeedJoin
	case KindDungeon:
		// The form chooses the map, cap and join condition (quest.cgi:532–541).
		name, err := s.dungeonStageName(req.StageID)
		if err != nil {
			return PartyDetail{}, err
		}
		stage = adventure.Stage{ID: req.StageID, Name: name}
	default:
		return PartyDetail{}, ErrStageNotFound
	}

	speed := req.Speed
	if speed != 3 && speed != 18 && speed != 25 {
		return PartyDetail{}, ErrInvalidSpeed // quest.cgi:551–552
	}

	if maxMembers <= 0 {
		maxMembers = MaxPartyMembers
	}
	if maxMembers < MinPartyMembers || maxMembers > MaxPartyMembers {
		return PartyDetail{}, ErrInvalidMaxMembers
	}
	passHash, err := runhost.HashPassword(req.Password)
	if err != nil {
		return PartyDetail{}, err
	}

	var createdParty Party
	var createdMember Member
	var lockToken string
	var lockAcquired bool
	var published bool
	var committed bool

	defer func() {
		if committed || !lockAcquired || s.timer == nil {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		// A rollback can follow lobby publication, and legacy consumes the quota at
		// creation (quest.cgi:596-600). A published lobby keeps it even if it is gone
		// by now; after an unknown publication outcome, an existing or unreadable lobby keeps it.
		if published {
			return
		}
		if createdParty.ID != "" {
			p, _, err := s.repo.GetActivePartyByCharacter(cleanupCtx, leaderCharID)
			if err == nil && p.ID == createdParty.ID || err != nil && !errors.Is(err, ErrNotFound) {
				return
			}
		}
		//lint:ignore error-swallow compensatory unlock on aborted transaction
		_, _ = s.timer.ReleaseLockWithToken(cleanupCtx, timer.CategoryDungeonOnce, leaderCharID, lockToken)
	}()

	err = s.runInTx(ctx, func(txCtx context.Context) error {
		leaderChar, err := s.charRepo.FindByIDForUpdate(txCtx, leaderCharID)
		if err != nil {
			return err
		}
		// Membership is read under the character row lock (see joinWaitingLobby).
		if err := s.ensureCharacterNotInParty(txCtx, leaderCharID); err != nil {
			return err
		}
		if s.activityCheck != nil {
			if err := s.activityCheck(txCtx, leaderCharID); err != nil {
				return err
			}
		}
		if leaderChar.Stats.HP <= 0 {
			return ErrCharacterUnconscious
		}
		if leaderChar.Tired >= 100 {
			return ErrCharacterExhausted
		}
		if req.Kind == "" {
			if err := s.stages.CanAccessStage(leaderChar, stage.ID); err != nil {
				return err
			}
		}
		once := stage.DailyOnce
		if req.Kind == KindDungeon {
			if once, err = s.dungeonStages.AdmitDungeonLeader(stage.ID, leaderChar); err != nil {
				return err
			}
		}
		if once && s.timer != nil {
			lockToken = id.New()
			acquired, err := s.timer.TryLockWithToken(txCtx, timer.CategoryDungeonOnce, leaderChar.ID, lockToken, 0)
			if err != nil {
				return err
			}
			if !acquired {
				return fmt.Errorf("%w: %sはすでに本日の限定ダンジョン探索を終えています。自宅で睡眠をとると再度挑戦できます", ErrDailyOnceAlreadyUsed, leaderChar.Name)
			}
			lockAcquired = true
		}
		if req.NeedJoin != "" {
			if err := ValidateNeedJoin(req.NeedJoin, leaderChar); err != nil {
				return err
			}
		}
		var challengeRecord *int
		if req.Kind == KindChallenge {
			if err := s.challengeStages.AdmitChallengeMember(stage.ID, leaderChar, true); err != nil {
				return err
			}
			record, err := s.challengeStages.ChallengeRecord(txCtx, stage.ID)
			if err != nil {
				return err
			}
			challengeRecord = &record
		}

		battleActor, err := s.buildBattleActor(txCtx, leaderChar.ID)
		if err != nil {
			return err
		}
		maxHP := leaderChar.Stats.MaxHP
		if battleActor != nil {
			maxHP = battleActor.MaxHP
		}

		now := s.now()
		partyID := id.New()

		chosenSeason := ""
		if len(stage.Seasons) > 0 {
			chosenSeason = stage.SelectSeason(s.rng).Season
		}

		createdParty = Party{
			ID:                partyID,
			LeaderCharacterID: leaderChar.ID,
			Name:              strings.TrimSpace(req.Name),
			PasswordHash:      passHash,
			Kind:              req.Kind,
			StageID:           stage.ID,
			Season:            chosenSeason,
			Mode:              mode,
			Speed:             speed,
			MaxMembers:        maxMembers,
			NeedJoin:          strings.TrimSpace(req.NeedJoin),
			AllowSpectators:   req.AllowSpectators,
			Status:            StatusRecruiting,
			CreatedAt:         now,
			UpdatedAt:         now,
			challengeRecord:   challengeRecord,
		}
		createdMember = Member{
			PartyID:       partyID,
			CharacterID:   leaderChar.ID,
			CharacterName: leaderChar.Name,
			JobID:         leaderChar.JobID,
			Level:         leaderChar.Level,
			HP:            leaderChar.Stats.HP,
			MaxHP:         maxHP,
			IsLeader:      true,
			JoinedAt:      now,
			BattleActor:   battleActor,
		}
		if err := s.repo.SaveParty(txCtx, createdParty, createdMember); err != nil {
			return err
		}
		published = true
		return nil
	})
	if err != nil {
		return PartyDetail{}, err
	}
	committed = true

	if s.news != nil {
		//lint:ignore error-swallow best-effort informational news after party creation commits
		_ = s.news.PublishNews(
			ctx,
			"party",
			fmt.Sprintf("パーティー『%s』が結成されました！", createdParty.Name),
			fmt.Sprintf("冒険場所：%s、募集人数：%d人", stage.Name, createdParty.MaxMembers),
			createdMember.CharacterName,
			time.Now().UTC(),
		)
	}

	return PartyDetail{
		Party:   createdParty,
		Members: []Member{createdMember},
	}, nil
}
