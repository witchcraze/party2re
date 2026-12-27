package timer

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/valkey-io/valkey-go"
)

const (
	PrefixTimer = "party2:timer:"

	CategorySleep  = "sleep"
	CategoryAsleep = "asleep"
	// CategoryWaking is a short-lived claim held while one Wake or Sleep cycle runs.
	CategoryWaking      = "waking"
	CategoryHouse       = "house"
	CategoryStore       = "store"
	CategoryDungeonOnce = "dungeon_once"
	// CategoryActionWait is the legacy per-action wait ($m{wt}, lib/system.cgi:637-655).
	CategoryActionWait = "action_wait"
	// CategoryQuestName serializes quest creations under one name.
	CategoryQuestName = "quest_name"
	// DefaultKickWait is the action wait a kick imposes (lib/_skill.cgi:815, lib/_casino.cgi:167).
	DefaultKickWait = time.Minute
)

var (
	ErrInvalidCategory = errors.New("invalid timer category")
	ErrInvalidAction   = errors.New("invalid timer action")
	ErrEmptyID         = errors.New("target id cannot be empty")
	ErrEmptyToken      = errors.New("lock token cannot be empty")
	ErrClaimLost       = errors.New("lock claim ownership lost")
)

// JST is Japan Standard Time (UTC+9), used for canonical daily resets in Party2.
var JST = time.FixedZone("JST", 9*60*60)

// NextMidnightJST calculates the next 00:00:00 JST after the provided time.
func NextMidnightJST(now time.Time) time.Time {
	inJST := now.In(JST)
	nextDay := inJST.AddDate(0, 0, 1)
	return time.Date(nextDay.Year(), nextDay.Month(), nextDay.Day(), 0, 0, 0, 0, JST)
}

// LockService defines ephemeral timer lock operations.
type LockService interface {
	SetLock(ctx context.Context, category, targetID string, duration time.Duration) error
	TryLock(ctx context.Context, category, targetID string, duration time.Duration) (bool, error)
	TryLockWithToken(ctx context.Context, category, targetID, token string, duration time.Duration) (bool, error)
	RenewLock(ctx context.Context, category, targetID, token string, duration time.Duration) (bool, error)
	IsLocked(ctx context.Context, category, targetID string) (bool, error)
	GetRemainingLock(ctx context.Context, category, targetID string) (time.Duration, error)
	ReleaseLock(ctx context.Context, category, targetID string) error
	ReleaseLockWithToken(ctx context.Context, category, targetID, token string) (bool, error)
	ReleaseLockWithClaim(ctx context.Context, category, targetID, claimCategory, claimToken string) (bool, error)
	ExecuteWithClaim(ctx context.Context, category, targetID, token string, fn func() error) (bool, error)
}

// Service defines ephemeral timer lock and deadline operations.
type Service interface {
	LockService
	DeadlineLockService
}

type service struct {
	client valkey.Client
}

// NewService creates a Valkey-backed timer.Service. It panics if client is nil.
func NewService(client valkey.Client) Service {
	if client == nil {
		panic("timer: Valkey client is required")
	}
	return &service{client: client}
}

func lockTokenKey(category, targetID, token string) (string, string, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return "", "", ErrEmptyToken
	}
	k, err := timerKey(category, targetID)
	if err != nil {
		return "", "", err
	}
	return k, token, nil
}

func timerKey(category, targetID string) (string, error) {
	category = strings.TrimSpace(category)
	targetID = strings.TrimSpace(targetID)
	if category == "" {
		return "", ErrInvalidCategory
	}
	if targetID == "" {
		return "", ErrEmptyID
	}
	return PrefixTimer + category + ":" + targetID, nil
}

func (s *service) SetLock(ctx context.Context, category, targetID string, duration time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	k, err := timerKey(category, targetID)
	if err != nil {
		return err
	}
	if claimCategory, claimToken, ok := ClaimFromContext(ctx); ok {
		return s.setLockWithClaim(ctx, claimSpec{category: claimCategory, token: claimToken}, k, targetID, duration)
	}
	if duration <= 0 {
		cmd := s.client.B().Set().Key(k).Value("1").Build()
		return s.client.Do(ctx, cmd).Error()
	}
	secs := int64(duration.Seconds())
	if secs < 1 {
		secs = 1
	}
	cmd := s.client.B().Set().Key(k).Value("1").ExSeconds(secs).Build()
	return s.client.Do(ctx, cmd).Error()
}

func (s *service) TryLock(ctx context.Context, category, targetID string, duration time.Duration) (bool, error) {
	return s.TryLockWithToken(ctx, category, targetID, "1", duration)
}

func (s *service) TryLockWithToken(ctx context.Context, category, targetID, token string, duration time.Duration) (bool, error) {
	k, token, err := lockTokenKey(category, targetID, token)
	if err != nil {
		return false, err
	}
	return takeKey(ctx, s.client, k, token, duration)
}

func (s *service) RenewLock(ctx context.Context, category, targetID, token string, duration time.Duration) (bool, error) {
	k, token, err := lockTokenKey(category, targetID, token)
	if err != nil {
		return false, err
	}
	return renewKey(ctx, s.client, k, token, duration)
}

func takeKey(ctx context.Context, client valkey.Client, key, token string, duration time.Duration) (bool, error) {
	cmd := client.B().Set().Key(key).Value(token).Nx()
	if duration <= 0 {
		return applied(client.Do(ctx, cmd.Build()))
	}
	return applied(client.Do(ctx, cmd.ExSeconds(wholeSeconds(duration)).Build()))
}

func renewKey(ctx context.Context, client valkey.Client, key, token string, duration time.Duration) (bool, error) {
	cmd := client.B().Set().Key(key).Value(token).Ifeq(token)
	if duration <= 0 {
		return applied(client.Do(ctx, cmd.Build()))
	}
	return applied(client.Do(ctx, cmd.ExSeconds(wholeSeconds(duration)).Build()))
}

func releaseKey(ctx context.Context, client valkey.Client, key, token string) (bool, error) {
	n, err := client.Do(ctx, client.B().Delifeq().Key(key).Value(token).Build()).AsInt64()
	if valkey.IsValkeyNil(err) {
		return false, nil
	}
	return n == 1, err
}

// applied reports whether a conditional SET took effect.
func applied(res valkey.ValkeyResult) (bool, error) {
	err := res.Error()
	if valkey.IsValkeyNil(err) {
		return false, nil
	}
	return err == nil, err
}

func wholeSeconds(d time.Duration) int64 { return max(1, int64(d.Seconds())) }

func (s *service) IsLocked(ctx context.Context, category, targetID string) (bool, error) {
	k, err := timerKey(category, targetID)
	if err != nil {
		return false, err
	}
	cmd := s.client.B().Exists().Key(k).Build()
	count, err := s.client.Do(ctx, cmd).AsInt64()
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func (s *service) GetRemainingLock(ctx context.Context, category, targetID string) (time.Duration, error) {
	k, err := timerKey(category, targetID)
	if err != nil {
		return 0, err
	}
	if strings.TrimSpace(category) == CategorySleep {
		ttlMs, err := s.client.Do(ctx, s.client.B().Pttl().Key(k).Build()).AsInt64()
		if err != nil {
			return 0, err
		}
		if ttlMs < 0 {
			return 0, nil
		}
		return time.Duration(max(1, ttlMs)) * time.Millisecond, nil
	}
	cmd := s.client.B().Ttl().Key(k).Build()
	ttlSec, err := s.client.Do(ctx, cmd).AsInt64()
	if err != nil {
		return 0, err
	}
	if ttlSec <= 0 {
		return 0, nil
	}
	return time.Duration(ttlSec) * time.Second, nil
}

func (s *service) ReleaseLock(ctx context.Context, category, targetID string) error {
	k, err := timerKey(category, targetID)
	if err != nil {
		return err
	}
	cmd := s.client.B().Del().Key(k).Build()
	return s.client.Do(ctx, cmd).Error()
}

func (s *service) ReleaseLockWithToken(ctx context.Context, category, targetID, token string) (bool, error) {
	k, token, err := lockTokenKey(category, targetID, token)
	if err != nil {
		return false, err
	}
	return releaseKey(ctx, s.client, k, token)
}
