package player

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

const (
	// SystemPlayerID is the reserved non-playable principal row seeded by migrations.
	SystemPlayerID = "system"

	bcryptCost = 12
	// minPasswordRunes is the registration minimum in Unicode code points.
	minPasswordRunes = 15
)

// IsReservedPlayerID reports whether id refers to the reserved system principal.
func IsReservedPlayerID(id string) bool {
	return strings.EqualFold(strings.TrimSpace(id), SystemPlayerID)
}

var (
	ErrInvalidPlayer            = errors.New("player is invalid")
	ErrInvalidPassword          = errors.New("password is invalid")
	ErrPasswordTooLong          = errors.New("password exceeds maximum length")
	ErrInvalidSession           = errors.New("session is invalid")
	ErrAuthentication           = errors.New("authentication failed")
	ErrPlayerBanned             = errors.New("player account is banned")
	ErrPlayerNotFound           = errors.New("player not found")
	ErrRegistrationLimitReached = errors.New("registration limit reached")
)

type Player struct {
	ID           string
	Username     string
	PasswordHash string
	CreatedAt    time.Time
	UpdatedAt    time.Time
	LastSavedAt  *time.Time
	LastIP       string
	BannedAt     *time.Time
}

type Session struct {
	ID        string
	PlayerID  string
	CreatedAt time.Time
	ExpiresAt time.Time
	RevokedAt *time.Time
}

func New(username, password string, now time.Time) (Player, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return Player{}, ErrInvalidPlayer
	}
	if password == "" {
		return Player{}, ErrInvalidPassword
	}
	hash, err := HashPassword(password)
	if err != nil {
		return Player{}, err
	}
	id, err := randomID()
	if err != nil {
		return Player{}, err
	}
	utcNow := now.UTC()
	return Player{
		ID:           id,
		Username:     username,
		PasswordHash: hash,
		CreatedAt:    utcNow,
		UpdatedAt:    utcNow,
	}, nil
}

func (p Player) IsBanned() bool {
	return p.BannedAt != nil
}

func (p *Player) Ban(at time.Time) {
	t := at.UTC()
	p.BannedAt = &t
	p.UpdatedAt = t
}

func (p Player) Authenticate(password string) bool {
	if password == "" || p.PasswordHash == "" {
		return false
	}
	ok, err := VerifyPassword(password, p.PasswordHash)
	return err == nil && ok
}

// CheckNewPassword applies the registration rules to a chosen password; HashPassword enforces bcrypt's byte limit.
func CheckNewPassword(username, password string) error {
	if password == username || utf8.RuneCountInString(password) < minPasswordRunes {
		return ErrInvalidPassword
	}
	return nil
}

// ChangePassword replaces the password after verifying the current one.
func (p *Player) ChangePassword(current, next string, now time.Time) error {
	if !p.Authenticate(current) {
		return ErrAuthentication
	}
	if err := CheckNewPassword(p.Username, next); err != nil {
		return err
	}
	hash, err := HashPassword(next)
	if err != nil {
		return err
	}
	p.PasswordHash = hash
	p.UpdatedAt = now.UTC()
	return nil
}

func NewSession(playerID string, now time.Time, duration time.Duration) (Session, error) {
	if playerID == "" || duration <= 0 {
		return Session{}, ErrInvalidSession
	}
	id, err := randomID()
	if err != nil {
		return Session{}, err
	}
	now = now.UTC()
	return Session{ID: id, PlayerID: playerID, CreatedAt: now, ExpiresAt: now.Add(duration)}, nil
}

func (s Session) Active(now time.Time) bool {
	return s.ID != "" && s.PlayerID != "" && s.RevokedAt == nil && now.Before(s.ExpiresAt)
}

// HashPassword hashes a non-empty password using bcrypt at production cost.
func HashPassword(password string) (string, error) {
	if password == "" {
		return "", ErrInvalidPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if errors.Is(err, bcrypt.ErrPasswordTooLong) {
		return "", ErrPasswordTooLong
	}
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hash), nil
}

// VerifyPassword reports whether password matches the bcrypt hash in encoded.
// Over-length passwords return (false, nil); malformed or legacy hashes return (false, ErrAuthentication).
func VerifyPassword(password, encoded string) (bool, error) {
	if password == "" || encoded == "" || len(password) > 72 {
		return false, nil
	}
	err := bcrypt.CompareHashAndPassword([]byte(encoded), []byte(password))
	if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		return false, nil
	}
	if err != nil {
		return false, ErrAuthentication
	}
	return true, nil
}

func randomID() (string, error) {
	value := make([]byte, 16)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return hex.EncodeToString(value), nil
}
