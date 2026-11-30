package timer

import (
	"context"
	_ "embed"
	"strconv"
	"strings"
	"time"

	"github.com/valkey-io/valkey-go"
)

//go:embed lua/release_with_claim.lua
var releaseWithClaimLua string

//go:embed lua/set_with_claim.lua
var setWithClaimLua string

var (
	releaseWithClaimScript = valkey.NewLuaScript(releaseWithClaimLua)
	setWithClaimScript     = valkey.NewLuaScript(setWithClaimLua)
)

type claimContextKey struct{}

type claimSpec struct {
	category string
	token    string
}

// WithClaim binds a required claim category and token to ctx so SetLock
// atomically verifies claim ownership before writing the target lock.
func WithClaim(ctx context.Context, claimCategory, claimToken string) context.Context {
	return context.WithValue(ctx, claimContextKey{}, claimSpec{
		category: strings.TrimSpace(claimCategory),
		token:    strings.TrimSpace(claimToken),
	})
}

func (s *service) setLockWithClaim(ctx context.Context, claim claimSpec, key, targetID string, duration time.Duration, until time.Time) error {
	if claim.token == "" {
		return ErrEmptyToken
	}
	claimKey, err := timerKey(claim.category, targetID)
	if err != nil {
		return err
	}
	value := "1"
	if !until.IsZero() {
		value = strconv.FormatInt(until.Add(time.Millisecond-time.Nanosecond).UnixMilli(), 10)
	}
	if s.client != nil {
		var secs int64
		if duration > 0 {
			secs = max(1, int64(duration.Seconds()))
		}
		args := []string{claim.token, strconv.FormatInt(secs, 10)}
		if !until.IsZero() {
			args = append(args, value)
		}
		result := setWithClaimScript.Exec(ctx, s.client, []string{claimKey, key}, args)
		if valkey.IsValkeyNil(result.Error()) {
			return ErrClaimLost
		}
		written, err := result.AsInt64()
		if err != nil {
			return err
		}
		if written != 1 {
			return ErrClaimLost
		}
		return nil
	}

	s.memMu.Lock()
	defer s.memMu.Unlock()
	now := time.Now()
	if claimEntry := s.memory[claimKey]; !claimEntry.active(now) || claimEntry.value != claim.token {
		return ErrClaimLost
	}
	if current := s.memory[key]; !until.IsZero() && current.active(now) && wakeDeadline(current.value).After(until) {
		return nil
	}
	var expiresAt time.Time
	if duration > 0 {
		expiresAt = now.Add(duration)
	}
	s.memory[key] = memTimerEntry{expiresAt: expiresAt, value: value}
	return nil
}

func (s *service) ReleaseLockWithClaim(ctx context.Context, category, targetID, claimCategory, claimToken string) (bool, error) {
	claimToken = strings.TrimSpace(claimToken)
	if claimToken == "" {
		return false, ErrEmptyToken
	}
	claimK, err := timerKey(claimCategory, targetID)
	if err != nil {
		return false, err
	}
	targetK, err := timerKey(category, targetID)
	if err != nil {
		return false, err
	}

	if s.client != nil {
		res := releaseWithClaimScript.Exec(ctx, s.client, []string{claimK, targetK}, []string{claimToken})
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

	s.memMu.Lock()
	defer s.memMu.Unlock()
	exp, exists := s.memory[claimK]
	if !exists || (!exp.expiresAt.IsZero() && time.Now().After(exp.expiresAt)) || exp.value != claimToken {
		return false, nil
	}
	delete(s.memory, targetK)
	return true, nil
}

func (s *service) ExecuteWithClaim(ctx context.Context, category, targetID, token string, fn func() error) (bool, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return false, ErrEmptyToken
	}
	k, err := timerKey(category, targetID)
	if err != nil {
		return false, err
	}
	if s.client != nil {
		cmd := s.client.B().Get().Key(k).Build()
		resp := s.client.Do(ctx, cmd)
		if resp.Error() != nil {
			if valkey.IsValkeyNil(resp.Error()) {
				return false, nil
			}
			return false, resp.Error()
		}
		val, err := resp.ToString()
		if err != nil {
			return false, err
		}
		if val != token {
			return false, nil
		}
		if fn != nil {
			if err := fn(); err != nil {
				return false, err
			}
		}
		return true, nil
	}

	s.memMu.Lock()
	defer s.memMu.Unlock()
	exp, exists := s.memory[k]
	if !exists || (!exp.expiresAt.IsZero() && time.Now().After(exp.expiresAt)) || exp.value != token {
		return false, nil
	}
	if fn != nil {
		if err := fn(); err != nil {
			return false, err
		}
	}
	return true, nil
}
