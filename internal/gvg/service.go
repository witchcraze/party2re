package gvg

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/guild"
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

// GuildRepository defines persistence operations on Guilds.
type GuildRepository interface {
	GetGuild(ctx context.Context, guildID string) (guild.Guild, []guild.Member, error)
	GetGuildByCharacter(ctx context.Context, characterID string) (guild.Guild, guild.Member, error)
}

// ParticipantBuilder captures a member's battle row on admission to the lobby.
type ParticipantBuilder interface {
	BuildLifetimeActorFromCharacter(context.Context, corecharacter.Character, string) (corebattle.LifetimeActor, error)
}

// PostBattleSettler persists post-exit character vitality, fatigue, item consumption, and accessory bonuses.
type PostBattleSettler interface {
	ApplyPostBattleResult(ctx context.Context, req battle.ApplyPostBattleRequest) (battle.ApplyPostBattleResponse, error)
}

// TransactionProvider executes a callback within a database transaction.
type TransactionProvider interface {
	RunInTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// ExitClaimRepository records durable per-join GvG exit claims for retry safety.
type ExitClaimRepository interface {
	HasRoomExitClaim(ctx context.Context, roomID, characterID, joinID string) (bool, error)
	// ClaimRoomExit reports whether this call claimed the exit; false means it already committed.
	ClaimRoomExit(ctx context.Context, roomID, characterID, joinID string) (bool, error)
	RetireExitClaims(ctx context.Context, retention time.Duration, limit int) error
}

// PostExitHook resets meal fullness and settles any standing Tavern delivery upon room exit.
// It returns nil when no delivery was standing.
type PostExitHook func(ctx context.Context, characterID string) (*DeliveryOutcome, error)

// Option configures Service dependencies.
type Option func(*Service)

// WithParticipantBuilder configures the ParticipantBuilder.
func WithParticipantBuilder(builder ParticipantBuilder) Option {
	return func(s *Service) {
		s.participantBuilder = builder
	}
}

// WithPostBattleSettler configures the PostBattleSettler for GvG exit side-effects.
func WithPostBattleSettler(settler PostBattleSettler) Option {
	return func(s *Service) {
		s.settler = settler
	}
}

// WithTransactionProvider configures the TransactionProvider for exit claim atomicity.
func WithTransactionProvider(provider TransactionProvider) Option {
	return func(s *Service) {
		s.txProvider = provider
	}
}

// WithExitClaimRepository configures the ExitClaimRepository for idempotent exit side-effects.
func WithExitClaimRepository(repo ExitClaimRepository) Option {
	return func(s *Service) {
		s.exitClaims = repo
	}
}

// WithQuestNames configures the name rule shared by every quest kind.
func WithQuestNames(names *runhost.QuestNames) Option {
	return func(s *Service) { s.names = names }
}

// Service manages the round-0 GvG lobby; RunService runs the match.
type Service struct {
	repo               RoomRepository
	guilds             GuildRepository
	characters         CharacterRepository
	participantBuilder ParticipantBuilder
	settler            PostBattleSettler
	txProvider         TransactionProvider
	exitClaims         ExitClaimRepository
	postExitHook       PostExitHook
	entryCheck         func(context.Context, string) error
	actionWait         ActionWaitWriter
	kickWait           time.Duration
	idle               timer.RoomIdle
	publishKick        placelog.KickPublisher
	publishLeave       placelog.LeavePublisher
	names              *runhost.QuestNames
	sleep              SleepTimer
	activity           ActivityReader
	clock              func() time.Time
	// handoff is the run host's waiting-admission boundary for roster writes.
	handoff func(context.Context, string, func(context.Context) error) error
}

// SetPostExitHook configures the post-exit hook after service construction.
func (s *Service) SetPostExitHook(hook PostExitHook) {
	s.postExitHook = hook
}

// SetEntryCheck rejects a character enrolled in another activity, such as a run-host match.
// The check returns runhost.ErrBusy when it confirms enrollment.
func (s *Service) SetEntryCheck(check func(context.Context, string) error) { s.entryCheck = check }

// SetHandoff binds roster writes to the run host's waiting-admission boundary,
// which opens their transaction.
func (s *Service) SetHandoff(handoff func(context.Context, string, func(context.Context) error) error) {
	s.handoff = handoff
}

// NewService constructs a new GvG service. The Set hooks are due before the
// first request.
func NewService(
	repo RoomRepository,
	guilds GuildRepository,
	characters CharacterRepository,
	opts ...Option,
) (*Service, error) {
	if repo == nil || guilds == nil || characters == nil {
		return nil, ErrInvalidDependencies
	}
	s := &Service{
		repo:       repo,
		guilds:     guilds,
		characters: characters,
		kickWait:   timer.DefaultKickWait,
		idle:       timer.RoomIdle{}.OrDefault(),
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.txProvider == nil || s.settler == nil || s.exitClaims == nil || s.participantBuilder == nil ||
		s.sleep == nil || s.activity == nil || s.actionWait == nil || s.publishKick == nil || s.publishLeave == nil || s.names == nil {
		return nil, ErrInvalidDependencies
	}
	return s, nil
}

func (s *Service) roomActor(ctx context.Context, charID string) (corecharacter.Character, error) {
	char, err := s.characters.FindByID(ctx, charID)
	if errors.Is(err, corecharacter.ErrNotFound) {
		return char, ErrCharacterNotFound
	}
	if err != nil {
		return char, err
	}
	if char.Stats.HP <= 0 {
		return char, ErrCharacterUnconscious
	}
	if char.Tired >= 100 {
		return char, ErrCharacterExhausted
	}
	err = s.entryCheck(ctx, charID)
	if errors.Is(err, runhost.ErrBusy) {
		return char, errors.Join(ErrAlreadyInRoom, err)
	}
	return char, err
}

func (s *Service) battleGuild(ctx context.Context, charID string) (guild.Guild, error) {
	g, _, err := s.guilds.GetGuildByCharacter(ctx, charID)
	if errors.Is(err, guild.ErrCharacterNotInGuild) {
		return g, ErrActorNotInGuild
	}
	if err != nil {
		return g, err
	}
	if strings.EqualFold(g.Color, DefaultColor) || g.Color == "" {
		return g, ErrFriendlyGuildCannotBattle
	}
	return g, nil
}

func (s *Service) checkRoomMembership(ctx context.Context, charID, duplicateInRoom string) error {
	roomID, err := s.repo.GetCharacterRoom(ctx, charID)
	if err == nil {
		if duplicateInRoom != "" && roomID == duplicateInRoom {
			return nil
		}
		return ErrAlreadyInRoom
	}
	if errors.Is(err, ErrRoomNotFound) {
		return nil
	}
	return err
}

// CreateRoom creates a new live GvG room (quest.cgi:839 girudobatoru).
func (s *Service) CreateRoom(ctx context.Context, creatorCharID string, req CreateRoomRequest) (RoomDetail, error) {
	creatorCharID = strings.TrimSpace(creatorCharID)
	if creatorCharID == "" {
		return RoomDetail{}, ErrCharacterNotFound
	}

	char, err := s.roomActor(ctx, creatorCharID)
	if err != nil {
		return RoomDetail{}, err
	}
	g, err := s.battleGuild(ctx, creatorCharID)
	if err != nil {
		return RoomDetail{}, err
	}
	if err := s.checkRoomMembership(ctx, creatorCharID, ""); err != nil {
		return RoomDetail{}, err
	}

	name, err := validation.ValidateQuestName(req.Name)
	if err != nil {
		return RoomDetail{}, ErrInvalidRoomName
	}

	maxMembers := req.MaxMembers
	if maxMembers == 0 {
		maxMembers = MaxMembers
	}
	if maxMembers < MinMembers || maxMembers > MaxMembers {
		return RoomDetail{}, ErrInvalidMaxMembers
	}

	targetWins := req.TargetWins
	if targetWins == 0 {
		targetWins = runhost.MinTargetWins
	}
	if targetWins < runhost.MinTargetWins || targetWins > runhost.MaxTargetWins {
		return RoomDetail{}, ErrInvalidTargetWins
	}
	if !validation.ValidMatchStage(req.Stage, char.JobLevel) {
		return RoomDetail{}, ErrInvalidStage
	}

	speed := cmp.Or(req.Speed, DefaultSpeed)
	if !slices.Contains(runhost.SpeedOptions[:], speed) {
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

	roomID := id.New()
	now := time.Now().UTC()

	room := GvGRoom{
		ID:                roomID,
		Name:              name,
		LeaderCharacterID: char.ID,
		LeaderName:        char.Name,
		Speed:             speed,
		Stage:             req.Stage,
		MaxMembers:        maxMembers,
		TargetWins:        targetWins,
		PrizePool:         InitialPrizeGP, // Leader seeds initial 2 GP
		PasswordHash:      passwordHash,
		AllowSpectators:   req.AllowSpectators,
		NeedJoin:          req.NeedJoin,
		Status:            StatusRecruiting,
		Round:             0,
		GuildColors:       map[string]MatchGuild{g.Color: {ID: g.ID, Name: g.Name}},
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	leaderRow, err := s.participantBuilder.BuildLifetimeActorFromCharacter(ctx, char, "")
	if err != nil {
		return RoomDetail{}, err
	}
	member := GvGMember{
		RoomID:         roomID,
		CharacterID:    char.ID,
		JoinID:         id.New(),
		CharacterName:  char.Name,
		JobID:          char.JobID,
		Level:          char.Level,
		GuildID:        g.ID,
		GuildName:      g.Name,
		GuildColor:     g.Color,
		IsLeader:       true,
		JoinedAt:       now,
		characterColor: char.Color,
		BattleActor:    leaderRow,
	}

	detail := RoomDetail{Room: room, Members: []GvGMember{member}}
	if err := s.names.Hold(ctx, name, func(ctx context.Context) error {
		if err := s.names.CheckFree(ctx, name); err != nil {
			return err
		}
		return s.repo.PublishAdmission(ctx, detail, member)
	}); err != nil {
		return RoomDetail{}, fmt.Errorf("publish gvg room creation: %w", err)
	}

	return detail, nil
}

// JoinRoom joins an existing GvG room (quest.cgi:1066 type=5).
func (s *Service) JoinRoom(ctx context.Context, charID string, roomID string, password string) (RoomDetail, error) {
	charID = strings.TrimSpace(charID)
	roomID = strings.TrimSpace(roomID)
	if charID == "" {
		return RoomDetail{}, ErrCharacterNotFound
	}
	if roomID == "" {
		return RoomDetail{}, ErrRoomNotFound
	}

	var result RoomDetail
	err := s.withRoomLock(ctx, roomID, func(ctx context.Context) error {
		return s.withWaitingLobby(ctx, roomID, func(lockedCtx context.Context) error {
			char, err := s.roomActor(lockedCtx, charID)
			if err != nil {
				return err
			}

			detail, err := s.repo.GetRoom(lockedCtx, roomID)
			if err != nil {
				return err
			}

			if detail.Room.Status != StatusRecruiting || detail.Room.Round > 0 {
				return ErrRoomNotRecruiting
			}
			if !runhost.PasswordMatches(detail.Room.PasswordHash, password) {
				return ErrInvalidPassword
			}
			if corecharacter.ValidateNeedJoin(detail.Room.NeedJoin, char) != nil {
				return ErrNeedJoinNotMet
			}
			g, err := s.battleGuild(lockedCtx, charID)
			if err != nil {
				return err
			}
			if _, err := s.recoverCommittedDepartures(lockedCtx, &detail, ""); err != nil {
				return err
			}
			if len(detail.Members) == 0 {
				return ErrRoomNotFound
			}

			duplicateInRoom := ""
			if _, joined := findMember(detail.Members, charID); joined {
				duplicateInRoom = roomID
			}
			if err := s.checkRoomMembership(lockedCtx, charID, duplicateInRoom); err != nil {
				return err
			}

			if detail.Room.GuildColors == nil {
				return fmt.Errorf("gvg room %s has no guild color record", roomID)
			}
			detail.Room.recordGuild(g)
			if rejection := joinRosterRejection(detail, char, g.Color); rejection != nil {
				if err := s.publishRejectedJoin(lockedCtx, detail); err != nil {
					return fmt.Errorf("record guild after rejected gvg join: %w", err)
				}
				return rejection
			}
			now := time.Now().UTC()
			row, err := s.participantBuilder.BuildLifetimeActorFromCharacter(lockedCtx, char, "")
			if err != nil {
				return err
			}
			newMember := GvGMember{
				RoomID:         roomID,
				CharacterID:    char.ID,
				JoinID:         id.New(),
				CharacterName:  char.Name,
				JobID:          char.JobID,
				Level:          char.Level,
				GuildID:        g.ID,
				GuildName:      g.Name,
				GuildColor:     g.Color,
				IsLeader:       false,
				JoinedAt:       now,
				characterColor: char.Color,
				BattleActor:    row,
			}

			detail.Members = append(detail.Members, newMember)
			detail.Room.PrizePool += JoinPrizeGP // Joiner adds 1 GP

			if err := s.repo.PublishAdmission(lockedCtx, detail, newMember); err != nil {
				return fmt.Errorf("publish gvg join: %w", err)
			}

			result = detail
			return nil
		})
	})
	if errors.Is(err, errHandedOff) {
		return RoomDetail{}, ErrRoomNotRecruiting
	}
	return result, err
}

func joinRosterRejection(detail RoomDetail, char corecharacter.Character, color string) error {
	sameColor := 0
	for _, member := range detail.Members {
		if member.CharacterID == char.ID || member.CharacterName == char.Name {
			return ErrAlreadyInRoom
		}
		if member.GuildColor == color {
			sameColor++
		}
	}
	if len(detail.Members) >= detail.Room.MaxMembers {
		return ErrRoomFull
	}
	if sameColor >= maxColorMembers {
		return ErrGuildMemberLimitExceeded
	}
	return nil
}

// ListRooms lists all active recruiting GvG rooms.
func (s *Service) ListRooms(ctx context.Context) ([]RoomSummary, error) {
	return s.repo.ListRooms(ctx)
}

// GetCharacterRoom retrieves the active GvG room for a character.
func (s *Service) GetCharacterRoom(ctx context.Context, characterID string) (RoomDetail, error) {
	roomID, err := s.repo.GetCharacterRoom(ctx, characterID)
	if err != nil {
		return RoomDetail{}, err
	}
	detail, err := s.repo.GetRoom(ctx, roomID)
	if err != nil {
		return RoomDetail{}, err
	}
	// A mapping left by an interrupted departure is not membership; see PendingDepartureRoom.
	if _, ok := findMember(detail.Members, characterID); !ok {
		return RoomDetail{}, ErrRoomNotFound
	}
	return detail, nil
}

// PendingDepartureRoom returns the room of a reverse mapping whose room is gone or no
// longer lists the character, left when LeaveRoom committed the departure but failed to
// delete the mapping; "" when none. LeaveRoom on that room completes the cleanup.
func (s *Service) PendingDepartureRoom(ctx context.Context, characterID string) (string, error) {
	roomID, err := s.repo.GetCharacterRoom(ctx, characterID)
	if errors.Is(err, ErrRoomNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	detail, err := s.repo.GetRoom(ctx, roomID)
	if errors.Is(err, ErrRoomNotFound) {
		return roomID, nil
	}
	if err != nil {
		return "", err
	}
	if _, ok := findMember(detail.Members, characterID); ok {
		return "", nil
	}
	return roomID, nil
}
