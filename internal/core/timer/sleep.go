package timer

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/valkey-io/valkey-go"
)

func wakeDeadline(value string) time.Time {
	if millis, err := strconv.ParseInt(value, 10, 64); err == nil && millis > 1 {
		return time.UnixMilli(millis)
	}
	return time.Time{}
}

func (s *service) sleepLockState(ctx context.Context, sleepKey, targetID string) (time.Duration, bool, error) {
	asleepKey := PrefixTimer + CategoryAsleep + ":" + strings.TrimSpace(targetID)
	res := s.client.DoMulti(ctx, s.client.B().Pttl().Key(sleepKey).Build(), s.client.B().Get().Key(asleepKey).Build())
	ttl, err := res[0].AsInt64()
	if err != nil {
		return 0, false, err
	}
	value, err := res[1].ToString()
	if err != nil && !valkey.IsValkeyNil(err) {
		return 0, false, err
	}
	remaining := max(0, time.Until(wakeDeadline(value)))
	if ttl >= 0 {
		remaining = max(remaining, time.Duration(max(1, ttl))*time.Millisecond)
	}
	return remaining, ttl >= -1 || remaining > 0, nil
}
