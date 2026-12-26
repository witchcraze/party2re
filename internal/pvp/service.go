package pvp

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/validation"
)

// CharacterRepository defines persistence operations on Character.
type CharacterRepository interface {
	FindByID(ctx context.Context, id string) (corecharacter.Character, error)
	FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error)
	Update(ctx context.Context, character corecharacter.Character) error
}

// ParticipantBuilder captures a member's battle row on admission to the lobby.
type ParticipantBuilder interface {
	BuildLifetimeActorFromCharacter(context.Context, corecharacter.Character, string) (corebattle.LifetimeActor, error)
}

// PostBattleSettler persists post-exit character vitality, fatigue, item consumption, and accessory bonuses.
type PostBattleSettler interface {
	ApplyPostBattleResult(ctx context.Context, req battle.ApplyPostBattleRequest) (battle.ApplyPostBattleResponse, error)
}

// PostExitHook resets meal fullness and settles any standing Tavern delivery upon room exit.
// It returns nil when no delivery was standing.
type PostExitHook func(ctx context.Context, characterID string) (*DeliveryOutcome, error)

// ActionWaitWriter extends a kicked member's action wait until an absolute deadline.
type ActionWaitWriter interface {
	ImposeActionWaitUntil(ctx context.Context, characterID string, until time.Time) error
}

// Option configures Service dependencies.
type Option func(*Service)

// WithParticipantBuilder configures the ParticipantBuilder.
func WithParticipantBuilder(builder ParticipantBuilder) Option {
	return func(s *Service) {
		s.participantBuilder = builder
	}
}

// WithPostBattleSettler configures the PostBattleSettler for PvP exit side-effects.
func WithPostBattleSettler(settler PostBattleSettler) Option {
	return func(s *Service) {
		s.settler = settler
	}
}

// WithActionWait configures the kick wait writer.
func WithActionWait(writer ActionWaitWriter) Option {
	return func(s *Service) {
		s.actionWait = writer
	}
}

// WithKickWait overrides timer.DefaultKickWait for new kicks; a non-positive wait is ignored.
func WithKickWait(wait time.Duration) Option {
	return func(s *Service) {
		if wait > 0 {
			s.kickWait = wait
		}
	}
}

// WithKickLog configures the publisher of a kick's lobby and room rows.
func WithKickLog(publish placelog.KickPublisher) Option {
	return func(s *Service) {
		s.publishKick = publish
	}
}

// WithQuestNames configures the name rule shared by every quest kind.
func WithQuestNames(names *runhost.QuestNames) Option {
	return func(s *Service) { s.names = names }
}

type Service struct {
	repo               RoomRepository
	characters         CharacterRepository
	participantBuilder ParticipantBuilder
	settler            PostBattleSettler
	postExitHook       PostExitHook
	txProvider         TransactionProvider
	transitions        TransitionRepository
	timers             TimerService
	activity           ActivityReader
	actionWait         ActionWaitWriter
	kickWait           time.Duration
	idle               timer.RoomIdle
	publishKick        placelog.KickPublisher
	names              *runhost.QuestNames
	onRecoveredLeave   func(context.Context, RecoveredLeave)
	entryCheck         func(context.Context, string) error
	clock              func() time.Time
	sweepAfter         atomic.Pointer[OverdueCursor]
}

// SetPostExitHook configures the post-exit hook after service construction.
func (s *Service) SetPostExitHook(hook PostExitHook) {
	s.postExitHook = hook
}

// SetEntryCheck rejects a character enrolled in another activity, such as a
// run-host match, from paying a bet.
// The check returns runhost.ErrBusy when it confirms enrollment.
func (s *Service) SetEntryCheck(check func(context.Context, string) error) {
	s.entryCheck = check
}

// SetRecoveredLeaveHook registers a callback invoked once when recovery publishes
// a waiting-room leave that left members in the room.
func (s *Service) SetRecoveredLeaveHook(hook func(context.Context, RecoveredLeave)) {
	s.onRecoveredLeave = hook
}

func NewService(
	repo RoomRepository,
	characters CharacterRepository,
	opts ...Option,
) (*Service, error) {
	if repo == nil || characters == nil {
		return nil, ErrInvalidDependencies
	}

	svc := &Service{
		repo:       repo,
		characters: characters,
		kickWait:   timer.DefaultKickWait,
		idle:       timer.RoomIdle{}.OrDefault(),
	}

	for _, opt := range opts {
		opt(svc)
	}
	if svc.txProvider == nil || svc.transitions == nil || svc.settler == nil || svc.participantBuilder == nil ||
		svc.timers == nil || svc.activity == nil || svc.actionWait == nil || svc.publishKick == nil || svc.names == nil {
		return nil, ErrInvalidDependencies
	}

	return svc, nil
}

// CreateRoom creates a new colosseum room (quest.cgi:type=4).
func (s *Service) CreateRoom(ctx context.Context, characterID string, req CreateRoomRequest) (RoomDetail, error) {
	recovered, err := s.recoverCharacter(ctx, characterID)
	if err != nil {
		return RoomDetail{}, err
	}
	if recovered.Kind == TransitionTimeout && slices.Contains(recovered.RemovedIDs, characterID) {
		return RoomDetail{}, ErrCharacterSleeping
	}
	if recovered.Kind == TransitionCreate && recovered.ActorID == characterID && recovered.Detail.Room.Status != StatusDisbanded {
		recovered.Detail.Room.PasswordHash = recovered.PasswordHash
		return recovered.Detail, nil
	}
	if sleeping, err := s.isCharacterSleeping(ctx, characterID); err != nil {
		return RoomDetail{}, err
	} else if sleeping {
		return RoomDetail{}, ErrCharacterSleeping
	}
	char, err := s.characters.FindByID(ctx, characterID)
	if err != nil {
		return RoomDetail{}, err
	}
	if char.PendingWake {
		return RoomDetail{}, ErrCharacterSleeping
	}
	if char.Stats.HP <= 0 {
		return RoomDetail{}, ErrCharacterUnconscious
	}
	if char.Tired >= 100 {
		return RoomDetail{}, ErrCharacterExhausted
	}

	name, err := validation.ValidateQuestName(req.Name)
	if err != nil {
		return RoomDetail{}, ErrInvalidRoomName
	}
	if req.Bet < MinBet {
		return RoomDetail{}, ErrInvalidBet
	}
	if req.MaxMembers == 0 {
		req.MaxMembers = MaxMembers
	}
	if req.MaxMembers < MinMembers || req.MaxMembers > MaxMembers {
		return RoomDetail{}, ErrInvalidMaxMembers
	}
	if req.TargetWins == 0 {
		req.TargetWins = runhost.MinTargetWins
	}
	if req.TargetWins < runhost.MinTargetWins || req.TargetWins > runhost.MaxTargetWins {
		return RoomDetail{}, ErrInvalidTargetWins
	}
	if !validation.ValidMatchStage(req.Stage, char.JobLevel) {
		return RoomDetail{}, ErrInvalidStage
	}
	req.Speed = cmp.Or(req.Speed, DefaultSpeed)
	if !slices.Contains(runhost.SpeedOptions[:], req.Speed) {
		return RoomDetail{}, ErrInvalidSpeed // quest.cgi:551
	}
	req.NeedJoin = validation.StripLegacyText(req.NeedJoin)
	if corecharacter.ValidateNeedJoin(req.NeedJoin, char) != nil {
		return RoomDetail{}, ErrNeedJoinNotMet
	}
	passwordHash, err := runhost.HashPassword(req.Password)
	if err != nil {
		return RoomDetail{}, err
	}

	// Verify existing room
	if existingRoomID, err := s.repo.GetCharacterRoom(ctx, char.ID); err == nil && existingRoomID != "" {
		if existing, err := s.repo.GetRoom(ctx, existingRoomID); err == nil && existing.Room.Status != StatusDisbanded {
			return RoomDetail{}, ErrAlreadyInRoom
		}
	} else if err != nil && !errors.Is(err, ErrRoomNotFound) {
		return RoomDetail{}, err
	}

	now := s.now()
	roomID := id.New()
	room := ColosseumRoom{
		ID:                roomID,
		Name:              name,
		LeaderCharacterID: char.ID,
		LeaderName:        char.Name,
		Speed:             req.Speed,
		Stage:             req.Stage,
		MaxMembers:        req.MaxMembers,
		TargetWins:        req.TargetWins,
		Bet:               req.Bet,
		PrizePool:         req.Bet,
		PasswordHash:      passwordHash,
		AllowSpectators:   req.AllowSpectators,
		NeedJoin:          req.NeedJoin,
		Status:            StatusRecruiting,
		Round:             0,
		CreatedAt:         now,
		UpdatedAt:         now,
		LastActivityAt:    now,
	}

	leaderRow, err := s.participantBuilder.BuildLifetimeActorFromCharacter(ctx, char, "")
	if err != nil {
		return RoomDetail{}, err
	}
	leaderMember := RoomMember{
		RoomID:        roomID,
		CharacterID:   char.ID,
		CharacterName: char.Name,
		JobID:         char.JobID,
		Level:         char.Level,
		HP:            char.Stats.HP,
		MaxHP:         leaderRow.MaxHP,
		TeamColor:     "",
		IsLeader:      true,
		ReadyState:    false,
		JoinedAt:      now,
		BattleActor:   leaderRow,
	}

	members := []RoomMember{leaderMember}
	detail := RoomDetail{Room: room, Members: members}
	if err := s.names.Hold(ctx, name, func(ctx context.Context) error {
		if err := s.names.CheckFree(ctx, name); err != nil {
			return err
		}
		return s.repo.WithRoomLock(ctx, roomID, func(lockedCtx context.Context) error {
			return s.commitTransition(lockedCtx, Transition{Kind: TransitionCreate, ActorID: char.ID, Detail: detail, AddedID: char.ID, LastActivityAt: now}, func(txCtx context.Context) error {
				return s.deductBet(txCtx, char.ID, req.Bet)
			})
		})
	}); err != nil {
		return RoomDetail{}, err
	}

	detail.Room.FinancialVersion++
	return detail, nil
}

// JoinRoom adds a character to an active colosseum room (quest.cgi:type=4).
func (s *Service) JoinRoom(ctx context.Context, characterID string, roomID string, password string) (RoomDetail, error) {
	recovered, err := s.recoverCharacter(ctx, characterID)
	if err != nil {
		return RoomDetail{}, err
	}
	if recovered.Kind == TransitionTimeout && slices.Contains(recovered.RemovedIDs, characterID) {
		return RoomDetail{}, ErrCharacterSleeping
	}
	if sleeping, err := s.isCharacterSleeping(ctx, characterID); err != nil {
		return RoomDetail{}, err
	} else if sleeping {
		return RoomDetail{}, ErrCharacterSleeping
	}
	var result RoomDetail
	err = s.withRoomLock(ctx, roomID, func(lockedCtx context.Context) error {
		detail, err := s.checkInactiveLocked(lockedCtx, roomID)
		if err != nil {
			return err
		}
		char, err := s.characters.FindByID(lockedCtx, characterID)
		if err != nil {
			return err
		}
		if char.PendingWake {
			return ErrCharacterSleeping
		}
		if char.Stats.HP <= 0 {
			return ErrCharacterUnconscious
		}
		if char.Tired >= 100 {
			return ErrCharacterExhausted
		}
		if detail.Room.Status != StatusRecruiting {
			return ErrRoomNotRecruiting
		}
		for _, m := range detail.Members {
			if m.CharacterID == char.ID {
				result = detail
				return nil
			}
		}
		if len(detail.Members) >= detail.Room.MaxMembers {
			return ErrRoomFull
		}

		if existingRoomID, err := s.repo.GetCharacterRoom(lockedCtx, char.ID); err == nil && existingRoomID != "" && existingRoomID != roomID {
			if existing, err := s.repo.GetRoom(lockedCtx, existingRoomID); err == nil && existing.Room.Status != StatusDisbanded {
				return ErrAlreadyInRoom
			}
		} else if err != nil && !errors.Is(err, ErrRoomNotFound) {
			return err
		}

		if !runhost.PasswordMatches(detail.Room.PasswordHash, password) {
			return ErrInvalidPassword
		}
		if corecharacter.ValidateNeedJoin(detail.Room.NeedJoin, char) != nil {
			return ErrNeedJoinNotMet
		}

		now := s.now()
		last := lastTransitionFromContext(lockedCtx)
		lastActivity := last.LastActivityAt
		if lastActivity.IsZero() {
			lastActivity = detail.Room.LastActivityAt
		}
		if lastActivity.IsZero() {
			lastActivity = detail.Room.CreatedAt
		}
		detail.Room.PrizePool += detail.Room.Bet
		detail.Room.UpdatedAt = now
		// Legacy quest.cgi:add_member writes to quest.cgi, not the room's log.cgi.
		detail.Room.LastActivityAt = lastActivity

		row, err := s.participantBuilder.BuildLifetimeActorFromCharacter(lockedCtx, char, "")
		if err != nil {
			return err
		}
		newMember := RoomMember{
			RoomID:        roomID,
			CharacterID:   char.ID,
			CharacterName: char.Name,
			JobID:         char.JobID,
			Level:         char.Level,
			HP:            char.Stats.HP,
			MaxHP:         row.MaxHP,
			TeamColor:     "",
			IsLeader:      false,
			ReadyState:    false,
			JoinedAt:      now,
			BattleActor:   row,
		}

		detail.Members = append(detail.Members, newMember)
		if err := s.commitTransition(lockedCtx, Transition{Kind: TransitionJoin, ActorID: char.ID, Detail: detail, AddedID: char.ID, LastActivityAt: lastActivity}, func(txCtx context.Context) error {
			return s.deductBet(txCtx, char.ID, detail.Room.Bet)
		}); err != nil {
			return err
		}
		detail.Room.FinancialVersion++

		result = detail
		result.JoinBetPaid = detail.Room.Bet
		return nil
	})
	return result, err
}

// SelectTeam assigns a participant to one of the 9 team colors (@ぱーてぃー).
func (s *Service) SelectTeam(ctx context.Context, characterID string, roomID string, teamColor string) (RoomDetail, error) {
	normColor := strings.ToUpper(strings.TrimSpace(teamColor))
	if !IsValidTeamColor(normColor) {
		return RoomDetail{}, ErrInvalidTeamColor
	}

	var result RoomDetail
	err := s.withRoomLock(ctx, roomID, func(lockedCtx context.Context) error {
		last := lastTransitionFromContext(lockedCtx)
		if recoveredPendingFromContext(lockedCtx) && last.Kind == TransitionSelect && last.ActorID == characterID && last.Detail.Room.Status == StatusRecruiting && last.Detail.Room.Round == 0 && memberHasTeamColor(last.Detail.Members, characterID, normColor) {
			if err := s.checkRecoveredInactive(lockedCtx, roomID, last); err != nil {
				return err
			}
			result = last.Detail
			return nil
		}
		detail, err := s.checkInactiveLocked(lockedCtx, roomID)
		if err != nil {
			return err
		}
		if detail.Room.Round > 0 || detail.Room.Status != StatusRecruiting {
			return ErrMatchAlreadyStarted
		}

		found := false
		for i := range detail.Members {
			if detail.Members[i].CharacterID == characterID {
				detail.Members[i].TeamColor = normColor
				found = true
				break
			}
		}
		if !found {
			return ErrCharacterNotInRoom
		}

		now := s.now()
		detail.Room.UpdatedAt = now
		detail.Room.LastActivityAt = now
		if err := s.commitActivityTransition(lockedCtx, last, Transition{
			Kind:           TransitionSelect,
			ActorID:        characterID,
			Detail:         detail,
			LastActivityAt: now,
		}); err != nil {
			return err
		}
		detail.Room.FinancialVersion++
		result = detail
		return nil
	})
	return result, err
}

func memberHasTeamColor(members []RoomMember, characterID, teamColor string) bool {
	for _, m := range members {
		if m.CharacterID == characterID {
			return m.TeamColor == teamColor
		}
	}
	return false
}

func (s *Service) ListRooms(ctx context.Context) ([]RoomSummary, error) {
	return s.repo.ListRooms(ctx)
}

func (s *Service) GetCharacterRoom(ctx context.Context, characterID string) (RoomDetail, error) {
	roomID, err := s.repo.GetCharacterRoom(ctx, characterID)
	if err != nil {
		return RoomDetail{}, err
	}
	detail, err := s.repo.GetRoom(ctx, roomID)
	if err != nil {
		return RoomDetail{}, err
	}
	if !hasRoomMember(detail.Members, characterID) {
		return RoomDetail{}, ErrRoomNotFound
	}
	return detail, nil
}
