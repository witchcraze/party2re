package player

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/unicode/norm"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/validation"
)

var ErrRegistrationLimitReached = coreplayer.ErrRegistrationLimitReached

const SessionDuration = 7 * 24 * time.Hour

// RegistrationCapacity serializes registrations against the population limit.
type RegistrationCapacity interface {
	CountActive(ctx context.Context) (int, error)
	LockRegistrationForUpdate(ctx context.Context) error
}

type PlayerRepository interface {
	RegistrationCapacity
	Save(context.Context, coreplayer.Player) error
	FindByUsername(context.Context, string) (coreplayer.Player, error)
	FindByID(context.Context, string) (coreplayer.Player, error)
	FindByIDForUpdate(context.Context, string) (coreplayer.Player, error)
	Delete(context.Context, string) error
	List(ctx context.Context, sort string) ([]coreplayer.Player, error)
	UpdateBannedAt(ctx context.Context, id string, bannedAt *time.Time) error
	UpdateLastLogin(ctx context.Context, id string, ip string, at time.Time) error
	UpdatePasswordHash(ctx context.Context, id, hash string) error
}

type SessionRepository interface {
	Save(context.Context, coreplayer.Session) error
	FindByID(context.Context, string) (coreplayer.Session, error)
	Revoke(context.Context, string, time.Time) error
	DeleteByPlayerID(context.Context, string) error
	// RevokeOthers deletes every session of the player except keepID.
	RevokeOthers(ctx context.Context, playerID, keepID string) error
}

type APITokenRepository interface {
	Save(context.Context, coreplayer.APIToken) error
	FindByTokenHash(context.Context, string) (coreplayer.APIToken, error)
	FindByPlayerID(context.Context, string) ([]coreplayer.APIToken, error)
	TouchLastUsed(context.Context, string, time.Time) error
	Revoke(context.Context, string, string) error
	DeleteByPlayerID(context.Context, string) error
}

type CharacterService interface {
	CreateWithOptions(ctx context.Context, playerID, name string, options corecharacter.CreationOptions) (corecharacter.Character, error)
	GetForPlayer(ctx context.Context, playerID string) (corecharacter.Character, error)
	DeleteByPlayerID(ctx context.Context, playerID string, confirm func(context.Context, string) error) (string, error)
}

type GuildMembershipCleaner interface {
	RemoveFromGuilds(ctx context.Context, characterIDs ...string) error
}

type TransactionProvider interface {
	RunInTx(ctx context.Context, fn func(ctx context.Context) error) error
}

type Option func(*Service)

// WithGuildCleaner sets the guild membership cleaner used on player bans.
func WithGuildCleaner(cleaner GuildMembershipCleaner) Option {
	return func(s *Service) {
		s.guildCleaner = cleaner
	}
}

// WithLogger configures a logger for the player service.
func WithLogger(logger logging.Logger) Option {
	return func(s *Service) {
		if logger != nil {
			s.logger = logger
		}
	}
}

// WithTransactionProvider sets the transaction provider.
func WithTransactionProvider(txProvider TransactionProvider) Option {
	return func(s *Service) {
		s.txProvider = txProvider
	}
}

// WithCharacterService sets the character service for registration and account lifecycle.
func WithCharacterService(charService CharacterService) Option {
	return func(s *Service) {
		s.characters = charService
	}
}

// WithAPITokenRepository sets the API token repository for Personal Access Tokens.
func WithAPITokenRepository(tokenRepo APITokenRepository) Option {
	return func(s *Service) {
		s.apiTokens = tokenRepo
	}
}

// WithMaxPlayers sets the registration population limit.
// 0 or negative values mean unlimited registration.
func WithMaxPlayers(limit int) Option {
	return func(s *Service) {
		s.maxPlayers = limit
	}
}

type Service struct {
	players      PlayerRepository
	sessions     SessionRepository
	apiTokens    APITokenRepository
	characters   CharacterService
	txProvider   TransactionProvider
	guildCleaner GuildMembershipCleaner
	leavePlace   func(context.Context, string) error
	logger       logging.Logger
	now          func() time.Time
	maxPlayers   int
	regMu        sync.Mutex
}

func NewService(players PlayerRepository, sessions SessionRepository, opts ...Option) (*Service, error) {
	if players == nil || sessions == nil {
		return nil, errors.New("player dependencies are nil")
	}
	s := &Service{
		players:  players,
		sessions: sessions,
		logger:   logging.Nop(),
		now:      time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s, nil
}

func (s *Service) runInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if s.txProvider != nil {
		return s.txProvider.RunInTx(ctx, fn)
	}
	return fn(ctx)
}

func (s *Service) Register(ctx context.Context, username, password string, options corecharacter.CreationOptions) (coreplayer.Player, error) {
	name, err := validation.ValidateCharacterName(username)
	if err != nil || name == "0" {
		return coreplayer.Player{}, corecharacter.ErrInvalidName
	}
	if err := coreplayer.CheckNewPassword(username, password); err != nil {
		return coreplayer.Player{}, err
	}
	if err := options.Validate(); err != nil {
		s.logger.Warn(ctx, "player.register", slog.String("username", name), slog.String("reason", "invalid_request"))
		return coreplayer.Player{}, err
	}
	if s.characters == nil || s.txProvider == nil {
		return coreplayer.Player{}, errors.New("registration requires transactional character creation")
	}
	value, err := coreplayer.New(name, password, s.now())
	if err != nil {
		s.logger.Warn(ctx, "player.register", slog.String("username", name), slog.String("reason", "invalid_request"))
		return coreplayer.Player{}, err
	}

	if s.maxPlayers > 0 {
		s.regMu.Lock()
		defer s.regMu.Unlock()
	}

	err = s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		if s.maxPlayers > 0 {
			if err := s.players.LockRegistrationForUpdate(txCtx); err != nil {
				return err
			}
			count, err := s.players.CountActive(txCtx)
			if err != nil {
				return err
			}
			if count >= s.maxPlayers {
				return coreplayer.ErrRegistrationLimitReached
			}
		}
		if err := s.players.Save(txCtx, value); err != nil {
			return err
		}
		_, err := s.characters.CreateWithOptions(txCtx, value.ID, value.Username, options)
		return err
	})
	if err != nil {
		if errors.Is(err, coreplayer.ErrRegistrationLimitReached) {
			s.logger.Warn(ctx, "player.register", slog.String("username", name), slog.String("reason", "registration_limit_reached"))
			return coreplayer.Player{}, err
		}
		s.logger.Error(ctx, "player.register", err, slog.String("username", name))
		return coreplayer.Player{}, err
	}
	s.logger.Info(ctx, "player.register", slog.String("username", name), slog.String("player_id", value.ID))
	return value, nil
}

func (s *Service) Login(ctx context.Context, username, password string, clientIP ...string) (coreplayer.Session, error) {
	value, err := s.players.FindByUsername(ctx, norm.NFC.String(validation.StripLegacyText(username)))
	if err != nil && !errors.Is(err, coreplayer.ErrPlayerNotFound) {
		return coreplayer.Session{}, err
	}
	if err != nil || !value.Authenticate(password) {
		s.logger.Warn(ctx, "player.login", slog.String("username", username), slog.String("reason", "authentication_failed"))
		return coreplayer.Session{}, coreplayer.ErrAuthentication
	}
	if value.IsBanned() {
		s.logger.Warn(ctx, "player.login", slog.String("username", username), slog.String("reason", "player_banned"))
		return coreplayer.Session{}, coreplayer.ErrPlayerBanned
	}
	now := s.now()
	if len(clientIP) > 0 && clientIP[0] != "" {
		_ = s.players.UpdateLastLogin(ctx, value.ID, clientIP[0], now)
	}
	session, err := coreplayer.NewSession(value.ID, now, SessionDuration)
	if err != nil {
		s.logger.Error(ctx, "player.login", err, slog.String("username", username))
		return coreplayer.Session{}, err
	}
	if err := s.sessions.Save(ctx, session); err != nil {
		s.logger.Error(ctx, "player.login", err, slog.String("username", username))
		return coreplayer.Session{}, err
	}
	s.logger.Info(ctx, "player.login", slog.String("username", username), slog.String("player_id", value.ID))
	return session, nil
}

func (s *Service) Logout(ctx context.Context, sessionID string) error {
	if strings.HasPrefix(strings.TrimSpace(sessionID), coreplayer.APITokenPrefix) {
		return coreplayer.ErrInvalidSession
	}
	if err := s.sessions.Revoke(ctx, sessionID, s.now()); err != nil {
		return err
	}
	s.logger.Info(ctx, "player.logout")
	return nil
}

func (s *Service) Authenticate(ctx context.Context, token string) (coreplayer.Player, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return coreplayer.Player{}, coreplayer.ErrAuthentication
	}

	var playerID, apiTokenID string
	if strings.HasPrefix(token, coreplayer.APITokenPrefix) {
		if s.apiTokens == nil {
			s.logger.Warn(ctx, "player.authenticate", slog.String("reason", "api_tokens_unsupported"))
			return coreplayer.Player{}, coreplayer.ErrAuthentication
		}
		apiToken, err := s.apiTokens.FindByTokenHash(ctx, coreplayer.HashAPIToken(token))
		if err != nil && !errors.Is(err, coreplayer.ErrAPITokenNotFound) {
			return coreplayer.Player{}, err
		}
		if err != nil || !apiToken.Active(s.now()) {
			s.logger.Warn(ctx, "player.authenticate", slog.String("reason", "api_token_invalid_or_expired"))
			return coreplayer.Player{}, coreplayer.ErrAuthentication
		}
		playerID, apiTokenID = apiToken.PlayerID, apiToken.ID
	} else {
		session, err := s.sessions.FindByID(ctx, token)
		if err != nil && !errors.Is(err, coreplayer.ErrInvalidSession) {
			return coreplayer.Player{}, err
		}
		if err != nil || !session.Active(s.now()) {
			s.logger.Warn(ctx, "player.authenticate", slog.String("reason", "authentication_failed"))
			return coreplayer.Player{}, coreplayer.ErrAuthentication
		}
		playerID = session.PlayerID
	}

	value, err := s.players.FindByID(ctx, playerID)
	if errors.Is(err, coreplayer.ErrPlayerNotFound) {
		return coreplayer.Player{}, coreplayer.ErrAuthentication
	}
	if err != nil {
		return coreplayer.Player{}, err
	}
	if value.IsBanned() {
		s.logger.Warn(ctx, "player.authenticate", slog.String("player_id", value.ID), slog.String("reason", "player_banned"))
		return coreplayer.Player{}, coreplayer.ErrPlayerBanned
	}
	if apiTokenID != "" {
		//lint:ignore error-swallow usage metadata is best-effort after authentication succeeds
		_ = s.apiTokens.TouchLastUsed(ctx, apiTokenID, s.now())
	}
	return value, nil
}

// CreateAPIToken creates a new Personal Access Token for the specified player.
func (s *Service) CreateAPIToken(ctx context.Context, playerID string, name string, expiresAt *time.Time) (coreplayer.APIToken, string, error) {
	if s.apiTokens == nil {
		return coreplayer.APIToken{}, "", errors.New("api token repository not configured")
	}
	// REST names skip the gateway's text checks, so they are applied here.
	clean, err := validation.ValidateSingleLine(name, coreplayer.MaxAPITokenNameLen)
	if err != nil {
		err = fmt.Errorf("%w: %w", coreplayer.ErrInvalidAPITokenName, err)
		s.logger.Warn(ctx, "player.create_token", slog.String("player_id", playerID), slog.String("reason", err.Error()))
		return coreplayer.APIToken{}, "", err
	}
	token, plaintext, err := coreplayer.NewAPIToken(playerID, clean, expiresAt, s.now())
	if err != nil {
		s.logger.Warn(ctx, "player.create_token", slog.String("player_id", playerID), slog.String("reason", err.Error()))
		return coreplayer.APIToken{}, "", err
	}
	if err := s.apiTokens.Save(ctx, token); err != nil {
		s.logger.Error(ctx, "player.create_token", err, slog.String("player_id", playerID))
		return coreplayer.APIToken{}, "", err
	}
	s.logger.Info(ctx, "player.create_token", slog.String("player_id", playerID), slog.String("pat_id", token.ID))
	return token, plaintext, nil
}

// ListAPITokens returns all API tokens belonging to the specified player.
func (s *Service) ListAPITokens(ctx context.Context, playerID string) ([]coreplayer.APIToken, error) {
	if s.apiTokens == nil {
		return nil, errors.New("api token repository not configured")
	}
	return s.apiTokens.FindByPlayerID(ctx, playerID)
}

// RevokeAPIToken revokes (deletes) a specific API token belonging to the player.
func (s *Service) RevokeAPIToken(ctx context.Context, playerID, tokenID string) error {
	if s.apiTokens == nil {
		return errors.New("api token repository not configured")
	}
	if err := s.apiTokens.Revoke(ctx, playerID, tokenID); err != nil {
		s.logger.Warn(ctx, "player.revoke_token", slog.String("player_id", playerID), slog.String("pat_id", tokenID), slog.String("reason", "revoke_failed"))
		return err
	}
	s.logger.Info(ctx, "player.revoke_token", slog.String("player_id", playerID), slog.String("pat_id", tokenID))
	return nil
}

// ChangePassword replaces the password and ends the login sessions opened with
// the old one, except keepSessionID. API tokens are separate credentials and survive.
func (s *Service) ChangePassword(ctx context.Context, playerID, keepSessionID, current, next string) error {
	p, err := s.players.FindByID(ctx, playerID)
	if err != nil {
		return err
	}
	if err := p.ChangePassword(current, next, s.now()); err != nil {
		s.logger.Warn(ctx, "player.change_password", slog.String("player_id", playerID), slog.String("reason", err.Error()))
		return err
	}
	if err := s.players.UpdatePasswordHash(ctx, playerID, p.PasswordHash); err != nil {
		s.logger.Error(ctx, "player.change_password", err, slog.String("player_id", playerID))
		return err
	}
	// The password is already changed; a failure here leaves old sessions active, so it is reported.
	if err := s.sessions.RevokeOthers(ctx, playerID, keepSessionID); err != nil {
		s.logger.Error(ctx, "player.change_password.sessions", err, slog.String("player_id", playerID))
		return err
	}
	s.logger.Info(ctx, "player.change_password", slog.String("player_id", playerID))
	return nil
}

// DeleteAccount deletes the authenticated player and their character.
func (s *Service) DeleteAccount(ctx context.Context, playerID, password string) error {
	playerID = strings.TrimSpace(playerID)
	if playerID == "" {
		return errors.New("player ID is required")
	}
	if strings.EqualFold(playerID, "system") {
		return coreplayer.ErrPlayerNotFound
	}

	p, err := s.players.FindByID(ctx, playerID)
	if err != nil {
		return err
	}

	if password != "" && !p.Authenticate(password) {
		s.logger.Warn(ctx, "player.delete", slog.String("player_id", playerID), slog.String("reason", "authentication_failed"))
		return coreplayer.ErrAuthentication
	}

	return s.deleteAccount(ctx, playerID, nil)
}

// ExpireAccount requires the worker to confirm eligibility for the locked character.
func (s *Service) ExpireAccount(ctx context.Context, playerID string, confirm func(context.Context, string) error) error {
	if s.txProvider == nil || s.characters == nil || confirm == nil {
		return errors.New("account expiry requires transactional character deletion and confirmation")
	}
	return s.deleteAccount(ctx, playerID, confirm)
}

func (s *Service) deleteAccount(ctx context.Context, playerID string, confirm func(context.Context, string) error) error {
	if strings.EqualFold(strings.TrimSpace(playerID), "system") {
		return coreplayer.ErrPlayerNotFound
	}
	var characterID string
	err := s.runInTx(ctx, func(txCtx context.Context) error {
		// Rank 1 before characters, as BanPlayer does, so a concurrent ban serializes instead of deadlocking.
		// Character deletion's Rank 0 rows follow; no Rank 0 holder waits on a player row.
		if _, err := s.players.FindByIDForUpdate(txCtx, playerID); err != nil {
			return err
		}
		if s.characters != nil {
			var err error
			characterID, err = s.characters.DeleteByPlayerID(txCtx, playerID, confirm)
			if err != nil {
				return err
			}
		}
		return s.players.Delete(txCtx, playerID)
	})
	if err != nil {
		if confirm == nil {
			s.logger.Error(ctx, "player.delete", err, slog.String("player_id", playerID))
		}
		return err
	}

	s.cleanupAfterCommit(ctx, "player.delete", playerID, characterID)
	return nil
}

// ListPlayers returns all players ordered by the specified sort criteria (name, updated_at, addr).
func (s *Service) ListPlayers(ctx context.Context, sort string) ([]coreplayer.Player, error) {
	return s.players.List(ctx, sort)
}

// BanPlayer sets the banned_at timestamp on the player and terminates active sessions and tokens.
func (s *Service) BanPlayer(ctx context.Context, playerID string) error {
	playerID = strings.TrimSpace(playerID)
	if playerID == "" {
		return errors.New("player ID is required")
	}
	if strings.EqualFold(playerID, "system") {
		return coreplayer.ErrPlayerNotFound
	}

	p, err := s.players.FindByID(ctx, playerID)
	if err != nil {
		return err
	}

	now := s.now()
	p.Ban(now)

	// The ban, token removal and guild departure (admin.cgi:109) commit together.
	var characterID string
	err = s.runInTx(ctx, func(txCtx context.Context) error {
		if err := s.players.UpdateBannedAt(txCtx, playerID, &now); err != nil {
			return err
		}
		if s.apiTokens != nil {
			if err := s.apiTokens.DeleteByPlayerID(txCtx, playerID); err != nil {
				return err
			}
		}
		if s.characters == nil || (s.guildCleaner == nil && s.leavePlace == nil) {
			return nil
		}
		char, err := s.characters.GetForPlayer(txCtx, playerID)
		if errors.Is(err, corecharacter.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		characterID = char.ID
		if s.guildCleaner == nil {
			return nil
		}
		return s.guildCleaner.RemoveFromGuilds(txCtx, char.ID)
	})
	if err != nil {
		s.logger.Error(ctx, "player.ban", err, slog.String("player_id", playerID))
		return err
	}

	s.cleanupAfterCommit(ctx, "player.ban", playerID, characterID)
	return nil
}
