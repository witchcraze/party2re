package guild

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/notification"
	"github.com/witchcraze/party2re/internal/validation"
)

type Service struct {
	mutationCheck func(context.Context, string) error
	repo          Repository
	charReader    CharacterReader
	letterSender  LetterSender
	news          notification.Publisher
	memories      corecharacter.MemoryRecorder
	txProvider    TransactionProvider
	moveFounder   FounderMover
	nowFunc       func() time.Time
	decayMu       sync.Mutex
	lastDecayDate string
}

// ErrMissingDependency rejects a service built without one of its dependencies.
var ErrMissingDependency = errors.New("guild dependency is missing")

func NewService(repo Repository, opts ...ServiceOption) (*Service, error) {
	s := &Service{
		repo: repo,
		nowFunc: func() time.Time {
			return time.Now().UTC()
		},
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.repo == nil || s.txProvider == nil || s.charReader == nil || s.letterSender == nil || s.news == nil || s.memories == nil {
		return nil, ErrMissingDependency
	}
	return s, nil
}

// Create commits the founding alone; Found also moves the founder.
func (s *Service) Create(ctx context.Context, creatorCharID string, name string) (Guild, Member, corecharacter.Character, error) {
	creatorCharID = strings.TrimSpace(creatorCharID)
	if creatorCharID == "" {
		return Guild{}, Member{}, corecharacter.Character{}, ErrCharacterNotFound
	}
	validName, err := ValidateGuildName(name)
	if err != nil {
		return Guild{}, Member{}, corecharacter.Character{}, ErrInvalidGuildName
	}

	// Verify creator is not currently in any guild
	if _, _, err := s.repo.GetGuildByCharacter(ctx, creatorCharID); err == nil {
		return Guild{}, Member{}, corecharacter.Character{}, ErrCharacterAlreadyInGuild
	} else if !errors.Is(err, ErrCharacterNotInGuild) {
		return Guild{}, Member{}, corecharacter.Character{}, err
	}

	guildID := id.New()
	now := s.nowFunc().UTC()
	g := Guild{
		ID:                guildID,
		Name:              validName,
		LeaderCharacterID: creatorCharID,
		Points:            0,
		Notice:            "",
		Color:             DefaultColor,
		Mark:              DefaultMark,
		LastActiveAt:      now,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	m := Member{
		GuildID:     guildID,
		CharacterID: creatorCharID,
		Role:        RoleLeader,
		Title:       DefaultTitleLeader,
		IsPending:   false,
		JoinedAt:    now,
	}

	var (
		createdGuild  Guild
		createdMember Member
		updatedChar   corecharacter.Character
	)
	err = s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		if err := s.repo.LockCharacterForUpdate(txCtx, creatorCharID); err != nil {
			return err
		}
		if err := s.checkMutation(txCtx, creatorCharID); err != nil {
			return err
		}
		if _, _, err := s.repo.GetGuildByCharacter(txCtx, creatorCharID); err == nil {
			return ErrCharacterAlreadyInGuild
		} else if !errors.Is(err, ErrCharacterNotInGuild) {
			return err
		}
		var cErr error
		createdGuild, createdMember, updatedChar, cErr = s.repo.CreateGuild(txCtx, g, m, CreationFee)
		if cErr != nil {
			return cErr
		}
		if err := s.memories(txCtx, creatorCharID, corecharacter.MemoryGuildFound, "ギルド「"+validName+"」の初代マスターになりました。"); err != nil {
			return err
		}
		return s.news(txCtx, newsCategory, updatedChar.Name+"がギルド『"+validName+"』を立ち上げました")
	})
	if err != nil {
		return Guild{}, Member{}, corecharacter.Character{}, err
	}
	return createdGuild, createdMember, updatedChar, nil
}

// SetFounderMover configures the move Found makes after a founding commits.
func (s *Service) SetFounderMover(move FounderMover) { s.moveFounder = move }

// Found creates the guild, then moves the founder into its room (join_guild.cgi
// tsukuru). The founding and its fee stay committed when the move fails: the
// founder can still enter the room by navigation, so the move is never retried.
func (s *Service) Found(ctx context.Context, founderID, name string) (Founding, error) {
	g, _, founder, err := s.Create(ctx, founderID, name)
	if err != nil {
		return Founding{}, err
	}
	founding := Founding{Guild: g, Founder: founder, Moved: true}
	if err := s.moveFounder(ctx, founder.PlayerID, founder.ID); err != nil {
		slog.WarnContext(ctx, "guild founder not moved to room", slog.String("character_id", founder.ID), slog.String("error", err.Error()))
		founding.Moved = false
	}
	return founding, nil
}

func (s *Service) Get(ctx context.Context, guildID string) (Detail, error) {
	guildID = strings.TrimSpace(guildID)
	if guildID == "" {
		return Detail{}, ErrInvalidGuildID
	}
	g, members, err := s.repo.GetGuild(ctx, guildID)
	if err != nil {
		return Detail{}, err
	}
	decorations, err := s.repo.ListDecorations(ctx, guildID)
	if err != nil {
		return Detail{}, err
	}
	return Detail{Guild: g, Members: members, Decorations: decorations}, nil
}

func (s *Service) GetByCharacter(ctx context.Context, characterID string) (Guild, Member, error) {
	characterID = strings.TrimSpace(characterID)
	if characterID == "" {
		return Guild{}, Member{}, ErrCharacterNotFound
	}
	return s.repo.GetGuildByCharacter(ctx, characterID)
}

// FindByCharacter returns the character's active guild and membership, or
// (Guild{}, Member{}, false, nil) when the character is not in any guild.
func (s *Service) FindByCharacter(ctx context.Context, characterID string) (Guild, Member, bool, error) {
	g, m, err := s.GetByCharacter(ctx, characterID)
	if errors.Is(err, ErrCharacterNotInGuild) {
		return Guild{}, Member{}, false, nil
	}
	if err != nil {
		return Guild{}, Member{}, false, err
	}
	return g, m, true, nil
}

// HasGuild reports whether guildID exists.
func (s *Service) HasGuild(ctx context.Context, _, guildID string) (bool, error) {
	guildID = strings.TrimSpace(guildID)
	if guildID == "" {
		return false, nil
	}
	_, _, err := s.repo.GetGuild(ctx, guildID)
	if errors.Is(err, ErrGuildNotFound) {
		return false, nil
	}
	return err == nil, err
}

// IsMember reports whether c belongs to an active guild.
func (s *Service) IsMember(ctx context.Context, c corecharacter.Character) (bool, error) {
	_, _, ok, err := s.FindByCharacter(ctx, c.ID)
	return ok, err
}

// Status observes a character's guild affiliation, optional selected guild detail,
// and the guild commands offered to that character without mutating anything.
func (s *Service) Status(ctx context.Context, characterID, selectedGuildID string) (Status, error) {
	characterID = strings.TrimSpace(characterID)
	if characterID == "" {
		return Status{}, ErrCharacterNotFound
	}
	var status Status
	g, m, err := s.repo.GetGuildByCharacter(ctx, characterID)
	switch {
	case err == nil:
		status.Guild = &g
		status.Member = &m
		status.IsLeader = m.Role == RoleLeader && !m.IsPending && g.LeaderCharacterID == characterID
		status.CanLeave = !m.IsPending
		status.CanChangeMark = status.IsLeader
		status.CanChangeWallpaper = status.IsLeader
		status.CanDisband = status.IsLeader
		status.CanUpdateColor = status.IsLeader
		status.CanUpdateNotice = status.IsLeader
		status.CanAssign = status.IsLeader
	case errors.Is(err, ErrCharacterNotInGuild):
		status.CanCreate = true
		status.CanApply = true
	default:
		return Status{}, err
	}
	selectedGuildID = strings.TrimSpace(selectedGuildID)
	if selectedGuildID != "" {
		detail, err := s.Get(ctx, selectedGuildID)
		if err != nil {
			return Status{}, err
		}
		status.Selected = &detail
		if status.CanApply && slices.ContainsFunc(detail.Members, func(member Member) bool { return member.CharacterID == characterID }) {
			status.CanApply = false
		}
	}
	return status, nil
}

func (s *Service) List(ctx context.Context, offset, limit int) ([]Guild, error) {
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	return s.repo.ListGuilds(ctx, offset, limit)
}

// RecordRoomPresence keeps the guild active while members stay in its room, as
// legacy refreshed log_member.cgi, whose age decides inactivity (join_guild.cgi:423-433).
func (s *Service) RecordRoomPresence(ctx context.Context, guildID string) error {
	return s.repo.TouchActive(ctx, guildID)
}

// UpdateColor changes the guild's hex color (guild.cgi:color).
// Only the guild leader can change color.
// Validates hex format, NPC color prohibition, and server-wide uniqueness.
// Transaction: RunInTx (authorization under Rank-7 lock and color uniqueness/update).
// Lock Order: guilds(7) -> guild_members(7).
func (s *Service) UpdateColor(ctx context.Context, guildID string, requesterCharID string, color string) error {
	guildID = strings.TrimSpace(guildID)
	if guildID == "" {
		return ErrInvalidGuildID
	}
	requesterCharID = strings.TrimSpace(requesterCharID)
	if requesterCharID == "" {
		return ErrCharacterNotFound
	}

	normalizedColor, err := ValidateColorFormat(color)
	if err != nil {
		return err
	}

	// Legacy rule: White (#FFFFFF) is allowed and can be shared, but non-white colors must be unique.
	// NPC color (#FF69B4) is reserved and cannot be selected.
	if normalizedColor == NPCColor {
		return ErrColorTaken
	}

	return s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		lockedGuild, members, err := s.repo.GetGuildForUpdate(txCtx, guildID)
		if err != nil {
			return err
		}

		if err := authorizeCurrentLeader(lockedGuild, members, requesterCharID); err != nil {
			return err
		}

		if normalizedColor != DefaultColor {
			taken, err := s.repo.IsColorTaken(txCtx, normalizedColor, lockedGuild.ID)
			if err != nil {
				return err
			}
			if taken {
				return ErrColorTaken
			}
		}

		return s.repo.UpdateColor(txCtx, guildID, normalizedColor)
	})
}

// UpdateNotice changes the guild's notice message (guild.cgi:message).
// Only the guild leader can update notice.
// Transaction: RunInTx (authorization under Rank-7 lock and notice update).
// Lock Order: guilds(7) -> guild_members(7).
func (s *Service) UpdateNotice(ctx context.Context, guildID string, requesterCharID string, notice string) error {
	guildID = strings.TrimSpace(guildID)
	if guildID == "" {
		return ErrInvalidGuildID
	}
	requesterCharID = strings.TrimSpace(requesterCharID)
	if requesterCharID == "" {
		return ErrCharacterNotFound
	}
	notice, err := validation.ValidatePlainLine(notice, MaxNoticeLength)
	if errors.Is(err, validation.ErrTooLong) {
		return ErrNoticeTooLong
	} else if err != nil {
		return ErrInvalidNotice
	}

	return s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		lockedGuild, members, err := s.repo.GetGuildForUpdate(txCtx, guildID)
		if err != nil {
			return err
		}

		if err := authorizeCurrentLeader(lockedGuild, members, requesterCharID); err != nil {
			return err
		}

		return s.repo.UpdateNotice(txCtx, guildID, notice)
	})
}
