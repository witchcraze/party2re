package timer_test

import (
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
)

func TestRoomIdle(t *testing.T) {
	for _, tc := range []struct {
		set, want timer.RoomIdle
		ttl       time.Duration
	}{
		{want: timer.RoomIdle{Timeout: 30 * time.Minute, Sleep: time.Hour}, ttl: 2 * time.Hour},
		{set: timer.RoomIdle{Timeout: 5 * time.Hour}, want: timer.RoomIdle{Timeout: 5 * time.Hour, Sleep: time.Hour}, ttl: 6*time.Hour + 30*time.Minute},
		{set: timer.RoomIdle{Timeout: time.Second - 1, Sleep: time.Second - 1}, want: timer.RoomIdle{Timeout: 30 * time.Minute, Sleep: time.Hour}, ttl: 2 * time.Hour},
		{set: timer.RoomIdle{Timeout: -1, Sleep: time.Second}, want: timer.RoomIdle{Timeout: 30 * time.Minute, Sleep: time.Second}, ttl: 2 * time.Hour},
	} {
		if got := tc.set.OrDefault(); got != tc.want || tc.set.SafetyTTL() != tc.ttl {
			t.Errorf("%+v: %+v, safety TTL %v; want %+v, %v", tc.set, got, tc.set.SafetyTTL(), tc.want, tc.ttl)
		}
	}
}
