package party

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/validation"
)

// CreateParty creates a new party with the creator as leader.
func (s *Service) CreateParty(ctx context.Context, leaderCharID string, req CreatePartyRequest) (PartyDetail, error) {
	name, err := validation.ValidateQuestName(req.Name)
	if err != nil {
		return PartyDetail{}, ErrInvalidPartyName
	}
	var stage LobbyStage
	mode, maxMembers := "", req.MaxMembers
	switch req.Kind {
	case "":
		var err error
		if stage, err = s.stages.FindLobbyStage(req.StageID); err != nil {
			return PartyDetail{}, ErrStageNotFound
		}
	case KindChallenge:
		// The stage file fixes the cap and join condition (quest.cgi:719–722).
		cs, err := s.challengeStages.FindChallengeStage(req.StageID)
		if err != nil {
			return PartyDetail{}, err
		}
		stage = LobbyStage{ID: req.StageID, Name: cs.Name}
		maxMembers, req.NeedJoin = cs.MaxMembers, cs.NeedJoin
	case KindDungeon:
		// The form chooses the map, cap and join condition (quest.cgi:532–541).
		st, err := s.dungeonStages.FindDungeonStage(req.StageID)
		if err != nil {
			return PartyDetail{}, err
		}
		stage = LobbyStage{ID: req.StageID, Name: st.Name}
	default:
		return PartyDetail{}, ErrStageNotFound
	}

	speed := req.Speed
	if !slices.Contains(runhost.SpeedOptions[:], speed) {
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
	var releaseQuota func(context.Context) error
	var published bool
	var committed bool

	defer func() {
		if committed || releaseQuota == nil {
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
		_ = releaseQuota(cleanupCtx)
	}()

	create := func(txCtx context.Context) error {
		leaderChar, err := s.charRepo.FindByIDForUpdate(txCtx, leaderCharID)
		if err != nil {
			return err
		}
		// Membership is read under the character row lock (see joinWaitingLobby).
		if err := s.ensureCharacterNotInParty(txCtx, leaderCharID); err != nil {
			return err
		}
		if err := s.checkMemberActivity(txCtx, leaderCharID); err != nil {
			return err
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
			if mode, err = s.stages.AdmitMode(txCtx, leaderChar.ID, req.Mode); err != nil {
				return err
			}
		}
		once := stage.DailyOnce
		if req.Kind == KindDungeon {
			if once, err = s.dungeonStages.AdmitDungeonLeader(stage.ID, leaderChar); err != nil {
				return err
			}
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
		if err := s.names.CheckFree(txCtx, name); err != nil {
			return err
		}
		if once {
			releaseQuota, err = s.onceQuota.Acquire(txCtx, leaderChar.ID, id.New())
			if err != nil {
				return err
			}
		}

		battleActor, err := s.lifetimeActorBuilder.BuildLifetimeActor(txCtx, leaderChar.ID, "")
		if err != nil {
			return err
		}

		now := s.now()
		partyID := id.New()

		chosenSeason := ""
		if stage.SelectSeason != nil {
			chosenSeason = stage.SelectSeason(s.rng)
		}

		createdParty = Party{
			ID:                partyID,
			LeaderCharacterID: leaderChar.ID,
			Name:              name,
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
			MaxHP:         battleActor.MaxHP,
			IsLeader:      true,
			JoinedAt:      now,
			BattleActor:   battleActor,
		}
		if err := s.repo.SaveParty(txCtx, createdParty, createdMember); err != nil {
			return err
		}
		published = true
		return nil
	}
	err = s.names.Hold(ctx, name, func(ctx context.Context) error { return s.txProvider.RunInTx(ctx, create) })
	if err != nil {
		return PartyDetail{}, err
	}
	committed = true

	return PartyDetail{
		Party:     createdParty,
		Members:   []Member{createdMember},
		StageName: stage.Name,
	}, nil
}
