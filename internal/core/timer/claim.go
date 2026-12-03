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

func deadlineValue(until time.Time) string {
	if until.IsZero() {
		return "1"
	}
	return strconv.FormatInt(until.Add(time.Millisecond-time.Nanosecond).UnixMilli(), 10)
}

func (s *service) setLockWithClaim(ctx context.Context, claim claimSpec, key, targetID string, duration time.Duration, until time.Time) error {
	claimKey, token, err := lockTokenKey(claim.category, targetID, claim.token)
	if err != nil {
		return err
	}
	value := deadlineValue(until)
	var secs int64
	if duration > 0 {
		secs = max(1, int64(duration.Seconds()))
	}
	args := []string{token, strconv.FormatInt(secs, 10)}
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

func (s *service) ReleaseLockWithClaim(ctx context.Context, category, targetID, claimCategory, claimToken string) (bool, error) {
	claimK, claimToken, err := lockTokenKey(claimCategory, targetID, claimToken)
	if err != nil {
		return false, err
	}
	targetK, err := timerKey(category, targetID)
	if err != nil {
		return false, err
	}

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

func (s *service) ExecuteWithClaim(ctx context.Context, category, targetID, token string, fn func() error) (bool, error) {
	k, token, err := lockTokenKey(category, targetID, token)
	if err != nil {
		return false, err
	}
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
