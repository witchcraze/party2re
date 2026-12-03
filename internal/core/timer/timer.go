package timer

import (
	"context"
	_ "embed"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/valkey-io/valkey-go"
)

//go:embed lua/renew_lock.lua
var renewLockLua string

//go:embed lua/release_lock.lua
var releaseLockLua string

var (
	renewLockScript   = valkey.NewLuaScript(renewLockLua)
	releaseLockScript = valkey.NewLuaScript(releaseLockLua)
)

const (
	PrefixTimer = "party2:timer:"
	PrefixDaily = "party2:daily:"

	CategorySleep  = "sleep"
	CategoryAsleep = "asleep"
	// CategoryWaking is a short-lived claim held while one Wake or Sleep cycle runs.
	CategoryWaking      = "waking"
	CategoryHouse       = "house"
	CategoryStore       = "store"
	CategoryDungeonOnce = "dungeon_once"
	// CategoryActionWait is the legacy per-action wait ($m{wt}, lib/system.cgi:637-655).
	CategoryActionWait = "action_wait"
)

var (
	ErrInvalidCategory = errors.New("invalid timer category")
	ErrInvalidAction   = errors.New("invalid daily action")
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

// DailyQuotaService defines daily quota tracking and reset operations.
type DailyQuotaService interface {
	ConsumeDailyQuota(ctx context.Context, action, targetID string, now time.Time) (bool, error)
	HasUsedDailyQuota(ctx context.Context, action, targetID string) (bool, error)
	ResetDailyQuota(ctx context.Context, action, targetID string) error
	ResetDailyQuotaWithClaim(ctx context.Context, action, targetID, claimCategory, claimToken string) (bool, error)
	ResetDungeonOnceWithClaim(ctx context.Context, targetID, claimCategory, claimToken string) (bool, error)
}

// Service defines ephemeral timer locks and daily quota operations.
type Service interface {
	LockService
	DailyQuotaService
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
	if claim, ok := ctx.Value(claimContextKey{}).(claimSpec); ok {
		return s.setLockWithClaim(ctx, claim, k, targetID, duration, time.Time{})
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
	var cmd valkey.Completed
	if duration <= 0 {
		cmd = s.client.B().Set().Key(k).Value(token).Nx().Build()
	} else {
		secs := int64(duration.Seconds())
		if secs < 1 {
			secs = 1
		}
		cmd = s.client.B().Set().Key(k).Value(token).Nx().ExSeconds(secs).Build()
	}
	err = s.client.Do(ctx, cmd).Error()
	if valkey.IsValkeyNil(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *service) RenewLock(ctx context.Context, category, targetID, token string, duration time.Duration) (bool, error) {
	k, token, err := lockTokenKey(category, targetID, token)
	if err != nil {
		return false, err
	}
	var secs int64
	if duration > 0 {
		secs = int64(duration.Seconds())
		if secs < 1 {
			secs = 1
		}
	}
	res := renewLockScript.Exec(ctx, s.client, []string{k}, []string{token, strconv.FormatInt(secs, 10)})
	if res.Error() != nil {
		if valkey.IsValkeyNil(res.Error()) {
			return false, nil
		}
		return false, res.Error()
	}
	n, err := res.AsInt64()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

func (s *service) IsLocked(ctx context.Context, category, targetID string) (bool, error) {
	k, err := timerKey(category, targetID)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(category) == CategorySleep {
		_, locked, err := s.sleepLockState(ctx, k, targetID)
		return locked, err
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
		remaining, _, err := s.sleepLockState(ctx, k, targetID)
		return remaining, err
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
	res := releaseLockScript.Exec(ctx, s.client, []string{k}, []string{token})
	if res.Error() != nil {
		if valkey.IsValkeyNil(res.Error()) {
			return false, nil
		}
		return false, res.Error()
	}
	n, err := res.AsInt64()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}
