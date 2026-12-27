package party

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/pagination"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/runhost"
)

type Service struct {
	lobbyBoundaries      map[string]LobbyBoundary
	activityCheck        func(context.Context, string) error
	repo                 Repository
	charRepo             CharacterRepository
	stages               StageProvider
	exitFatigue          func(round int, mode string) int
	txProvider           TransactionProvider
	lifetimeActorBuilder LifetimeActorBuilder
	onceQuota            *timer.OnceQuota
	idleStore            LobbyTimeoutRepository
	sleep                SleepTimer
	activity             ActivityReader
	actionWait           ActionWaitWriter
	kickWait             time.Duration
	idle                 timer.RoomIdle
	publishKick          placelog.KickPublisher
	publishLeave         placelog.LeavePublisher
	names                *runhost.QuestNames
	tavernExit           TavernExitSettler
	challengeStages      ChallengeStages
	dungeonStages        DungeonStages
	clock                func() time.Time
	rng                  func(n int) int
	onLobbyDispose       func(context.Context, string) error
	lobbyReplay          LobbyReplayCopier
}

// LobbyReplayCopier stages and publishes pre-run Replay scenes on waiting Adventure party leave.
type LobbyReplayCopier interface {
	PrepareLobbyExitCopy(ctx context.Context, partyID string) (func(ctx context.Context, recipientID string) (string, error), error)
	Publish(ctx context.Context, recipientID string) error
}

// SetLobbyDisposeHook registers cleanup run when a waiting lobby is disposed without handoff.
func (s *Service) SetLobbyDisposeHook(fn func(context.Context, string) error) {
	s.onLobbyDispose = fn
}

// SetLobbyReplayCopier connects Replay copy staging and publication for waiting Adventure party leaves.
func (s *Service) SetLobbyReplayCopier(copier LobbyReplayCopier) {
	s.lobbyReplay = copier
}

func (s *Service) disposeLobby(ctx context.Context, partyID string) {
	if s.onLobbyDispose == nil {
		return
	}
	if err := s.onLobbyDispose(ctx, partyID); err != nil {
		slog.WarnContext(ctx, "waiting lobby staging cleanup failed", slog.String("party_id", partyID), slog.String("error", err.Error()))
	}
}

func NewService(
	repo Repository,
	charRepo CharacterRepository,
	stages StageProvider,
	exitFatigue func(round int, mode string) int,
	opts ...Option,
) (*Service, error) {
	if repo == nil {
		return nil, errors.New("party repository is nil")
	}
	if charRepo == nil {
		return nil, errors.New("character repository is nil")
	}
	if stages == nil {
		return nil, errors.New("stage provider is nil")
	}
	if exitFatigue == nil {
		return nil, errors.New("exit fatigue function is nil")
	}

	s := &Service{repo: repo, charRepo: charRepo, stages: stages, exitFatigue: exitFatigue, kickWait: timer.DefaultKickWait, idle: timer.RoomIdle{}.OrDefault()}

	for _, opt := range opts {
		opt(s)
	}
	switch {
	case s.txProvider == nil:
		return nil, errors.New("transaction provider is nil")
	case s.lifetimeActorBuilder == nil:
		return nil, errors.New("lifetime actor builder is nil")
	case s.onceQuota == nil:
		return nil, errors.New("once quota is nil")
	case s.idleStore == nil:
		return nil, errors.New("lobby timeout repository is nil")
	case s.sleep == nil:
		return nil, errors.New("sleep timer is nil")
	case s.activity == nil:
		return nil, errors.New("activity reader is nil")
	case s.challengeStages == nil:
		return nil, errors.New("challenge stages are nil")
	case s.dungeonStages == nil:
		return nil, errors.New("dungeon stages are nil")
	case s.actionWait == nil:
		return nil, errors.New("action wait writer is nil")
	case s.publishKick == nil:
		return nil, errors.New("kick log publisher is nil")
	case s.publishLeave == nil:
		return nil, errors.New("leave log publisher is nil")
	case s.names == nil:
		return nil, errors.New("quest names are nil")
	}

	return s, nil
}

// HasParty reports whether partyID exists.
func (s *Service) HasParty(ctx context.Context, _, partyID string) (bool, error) {
	_, err := s.repo.GetParty(ctx, partyID)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// GetParty retrieves detailed party information including all members.
func (s *Service) GetParty(ctx context.Context, partyID string) (PartyDetail, error) {
	p, err := s.repo.GetParty(ctx, partyID)
	if err != nil {
		return PartyDetail{}, err
	}
	members, err := s.repo.GetMembers(ctx, partyID)
	if err != nil {
		return PartyDetail{}, err
	}
	return PartyDetail{
		Party:   p,
		Members: members,
	}, nil
}

// ListParties lists recruiting or active parties.
func (s *Service) ListParties(ctx context.Context, status string, limit, offset int) (pagination.Page[PartySummary], error) {
	limit, offset = pagination.NormalizeWithDefaults(limit, offset, 50, 100)
	if status == "" {
		status = StatusRecruiting
	}
	items, total, err := s.repo.ListParties(ctx, status, limit, offset)
	if err != nil {
		return pagination.Page[PartySummary]{}, err
	}
	for i := range items {
		items[i].StageName = s.stageName(items[i].Kind, items[i].StageID)
	}
	return pagination.NewPage(items, total, limit, offset), nil
}

// GetPartySummary returns one lobby's public list row.
func (s *Service) GetPartySummary(ctx context.Context, partyID string) (PartySummary, error) {
	detail, err := s.GetParty(ctx, partyID)
	if err != nil {
		return PartySummary{}, err
	}
	summary := newSummary(detail.Party, detail.Members)
	summary.StageName = s.stageName(summary.Kind, summary.StageID)
	return summary, nil
}

// JoinParty joins a character into an existing recruiting party.
func (s *Service) JoinParty(ctx context.Context, partyID, characterID, password string) (PartyDetail, error) {
	var detail PartyDetail

	err := s.withLobbyMutation(ctx, partyID, func(txCtx context.Context) error {
		p, err := s.repo.GetPartyForUpdate(txCtx, partyID)
		if err != nil {
			return err
		}
		members, err := s.joinWaitingLobby(txCtx, p, characterID, password)
		if err != nil {
			return err
		}
		detail = PartyDetail{
			Party:   p,
			Members: members,
		}
		return nil
	})
	if err != nil {
		return PartyDetail{}, err
	}

	return detail, nil
}

func (s *Service) joinWaitingLobby(txCtx context.Context, p Party, characterID, password string) ([]Member, error) {
	if p.Status != StatusRecruiting {
		return nil, ErrPartyNotRecruiting
	}

	members, err := s.repo.GetMembers(txCtx, p.ID)
	if err != nil {
		return nil, err
	}
	if len(members) >= p.MaxMembers {
		return nil, ErrPartyFull
	}

	if !runhost.PasswordMatches(p.PasswordHash, password) {
		return nil, ErrInvalidPassword
	}

	char, err := s.charRepo.FindByIDForUpdate(txCtx, characterID)
	if err != nil {
		return nil, err
	}
	// Joins to different lobbies hold different lobby locks; the character row
	// lock serializes them, so membership is read only after taking it.
	if err := s.ensureCharacterNotInParty(txCtx, characterID); err != nil {
		return nil, err
	}
	if err := s.checkMemberActivity(txCtx, characterID); err != nil {
		return nil, err
	}
	if char.Stats.HP <= 0 {
		return nil, ErrCharacterUnconscious
	}
	if char.Tired >= 100 {
		return nil, ErrCharacterExhausted
	}
	// Only the creator passes the stage gate (quest.cgi:518–524 vs add_member).
	if p.NeedJoin != "" {
		if err := ValidateNeedJoin(p.NeedJoin, char); err != nil {
			return nil, err
		}
	}
	if p.Kind == KindChallenge {
		if err := s.challengeStages.AdmitChallengeMember(p.StageID, char, false); err != nil {
			return nil, err
		}
	}

	battleActor, err := s.lifetimeActorBuilder.BuildLifetimeActor(txCtx, char.ID, "")
	if err != nil {
		return nil, err
	}

	// Build the reply from the locked pre-write roster and accepted member so a
	// post-write read failure never disguises an applied join as an unknown outcome.
	joined := Member{
		PartyID:       p.ID,
		CharacterID:   char.ID,
		CharacterName: char.Name,
		JobID:         char.JobID,
		Level:         char.Level,
		IsLeader:      false,
		JoinedAt:      s.now(),
		BattleActor:   battleActor,
	}
	if err := s.repo.AddMember(txCtx, joined); err != nil {
		return nil, err
	}
	return mergeJoinedMember(members, joined), nil
}

func (s *Service) ensureCharacterNotInParty(ctx context.Context, characterID string) error {
	_, _, err := s.repo.GetActivePartyByCharacter(ctx, characterID)
	if err == nil {
		return ErrAlreadyInParty
	}
	if !errors.Is(err, ErrNotFound) {
		return err
	}
	return nil
}

func mergeJoinedMember(existing []Member, joined Member) []Member {
	merged := make([]Member, 0, len(existing)+1)
	replaced := false
	for _, m := range existing {
		if m.CharacterID == joined.CharacterID {
			merged = append(merged, joined)
			replaced = true
			continue
		}
		merged = append(merged, m)
	}
	if !replaced {
		merged = append(merged, joined)
	}
	slices.SortStableFunc(merged, func(a, b Member) int {
		if a.IsLeader != b.IsLeader {
			if a.IsLeader {
				return -1
			}
			return 1
		}
		return a.JoinedAt.Compare(b.JoinedAt)
	})
	return merged
}

// LeaveParty removes the character from the lobby and applies the legacy
// round-0 にげる effects (_battle.cgi:1184–1222, 1330–1375). When the leader
// leaves, the earliest remaining member leads; the last leave deletes the lobby.
// Transaction: withWaitingLobbyTx (RunInTx); Lock Order: party(0) -> characters(2) -> tavern(8).
func (s *Service) LeaveParty(ctx context.Context, partyID, characterID string) (LeaveResult, error) {
	var result LeaveResult
	var leave placelog.Leave
	var publishReplay bool
	err := s.repo.WithPartyAdventureLock(ctx, partyID, func(lockCtx context.Context) error {
		var stageCopy func(context.Context, string) (string, error)
		if s.lobbyReplay != nil {
			p, err := s.repo.GetParty(lockCtx, partyID)
			if err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
			if err == nil && p.Kind == "" && p.sleepUntil == 0 {
				members, mErr := s.repo.GetMembers(lockCtx, partyID)
				if mErr != nil && !errors.Is(mErr, ErrNotFound) {
					return mErr
				}
				if mErr == nil && slices.ContainsFunc(members, func(m Member) bool { return m.CharacterID == characterID }) {
					stageCopy, err = s.lobbyReplay.PrepareLobbyExitCopy(lockCtx, partyID)
					if err != nil {
						return err
					}
				}
			}
		}

		var isAdventure bool
		var disposed bool
		if err := s.withWaitingLobbyTx(lockCtx, partyID, func(txCtx context.Context) error {
			p, err := s.repo.GetPartyForUpdate(txCtx, partyID)
			if err != nil {
				return err
			}
			members, err := s.repo.GetMembers(txCtx, partyID)
			if err != nil {
				return err
			}
			idx := slices.IndexFunc(members, func(m Member) bool { return m.CharacterID == characterID })
			if idx < 0 {
				return ErrCharacterNotInParty
			}
			leaving := members[idx]

			char, err := s.charRepo.FindByIDForUpdate(txCtx, characterID)
			if err != nil {
				return err
			}
			hp := leaving.BattleActor.HP
			char.ApplyCombatSurvival(hp, leaving.BattleActor.MP, hp <= 0)
			char.AddTired(s.exitFatigue(0, p.Mode))
			if err := s.charRepo.Update(txCtx, char); err != nil {
				return err
			}

			if s.tavernExit != nil {
				if err := s.tavernExit.ResetFullness(txCtx, characterID); err != nil {
					return err
				}
				delivery, err := s.tavernExit.SettleDelivery(txCtx, characterID)
				if err != nil {
					return err
				}
				result.Delivery = delivery
			}

			if p.Kind == "" {
				isAdventure = true
				if stageCopy != nil {
					if _, err := stageCopy(txCtx, characterID); err != nil {
						return err
					}
				}
			}

			if len(members) == 1 {
				if err := s.repo.DeleteParty(txCtx, partyID); err != nil {
					return err
				}
				disposed = true
				return nil
			}
			if err := s.repo.RemoveMember(txCtx, partyID, characterID); err != nil {
				return err
			}
			result.RoomKept = true
			leave = placelog.Leave{
				Room:     placelog.Place{Kind: placelog.KindQuestRoom, ID: partyID},
				RoomName: p.Name, ActorID: char.ID, ActorName: char.Name, ActorColor: char.Color, OccurredAt: s.now(),
			}
			if p.LeaderCharacterID == characterID {
				// GetMembers lists the remaining members in join order.
				leave.NewLeader = slices.Delete(members, idx, idx+1)[0].CharacterName
			}
			return nil
		}); err != nil {
			return err
		}
		if disposed {
			s.disposeLobby(lockCtx, partyID)
		}
		if isAdventure && s.lobbyReplay != nil {
			publishReplay = true
		}
		return nil
	})
	if err != nil {
		return LeaveResult{}, err
	}
	if result.RoomKept {
		s.publishLeave(ctx, leave)
	}
	if publishReplay {
		pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := s.lobbyReplay.Publish(pctx, characterID); err != nil {
			slog.WarnContext(ctx, "waiting lobby replay publication pending",
				slog.String("party_id", partyID), slog.String("character_id", characterID), slog.String("error", err.Error()))
		}
	}
	return result, nil
}

func (s *Service) now() time.Time {
	if s.clock != nil {
		return s.clock().UTC()
	}
	return time.Now().UTC()
}

// KickMember removes a member from the recruiting lobby (leader only) and
// imposes the kick wait (_skill.cgi:796-837).
func (s *Service) KickMember(ctx context.Context, partyID, leaderCharID, targetCharID string) (KickResult, error) {
	if leaderCharID == targetCharID {
		return KickResult{}, ErrCannotKickSelf
	}

	var kick placelog.Kick
	err := s.withLobbyMutation(ctx, partyID, func(txCtx context.Context) error {
		p, err := s.repo.GetPartyForUpdate(txCtx, partyID)
		if err != nil {
			return err
		}
		if p.LeaderCharacterID != leaderCharID {
			return ErrNotPartyLeader
		}
		if p.Status != StatusRecruiting {
			return ErrPartyNotRecruiting
		}

		// Absent targets are ErrCharacterNotInParty; storage failures propagate.
		target, err := s.repo.GetMember(txCtx, partyID, targetCharID)
		if err != nil {
			return err
		}
		leader, err := s.repo.GetMember(txCtx, partyID, leaderCharID)
		if err != nil && !errors.Is(err, ErrCharacterNotInParty) {
			return err
		}

		// Impose the wait before removing the member (lib/_skill.cgi:815-817),
		// so a wait write failure never removes the target without a wait or
		// requires a compensatory AddMember that could overwrite another lobby.
		now := s.now()
		if err := s.actionWait.ImposeActionWaitUntil(txCtx, targetCharID, now.Add(s.kickWait)); err != nil {
			return err
		}
		if err := s.repo.RemoveMember(txCtx, partyID, targetCharID); err != nil {
			return err
		}
		kick = placelog.Kick{
			Lobby:      placelog.QuestLobbyPlace,
			Room:       placelog.Place{Kind: placelog.KindQuestRoom, ID: partyID},
			RoomName:   p.Name,
			LeaderID:   leaderCharID,
			LeaderName: leader.CharacterName,
			TargetID:   targetCharID,
			TargetName: target.CharacterName,
			OccurredAt: now,
		}
		return nil
	})
	if err != nil {
		return KickResult{}, err
	}
	s.publishKick(ctx, kick)
	return KickResult{TargetName: kick.TargetName}, nil
}
