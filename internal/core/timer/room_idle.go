package timer

import "time"

const (
	// DefaultIdleTimeout is legacy $auto_delete_quest_time (lib/quest.cgi:86–90) and
	// $auto_delete_casino_time (lib/casino.cgi:38).
	DefaultIdleTimeout = 30 * time.Minute
	// DefaultIdleSleep is the sleep an idle cleanup imposes (lib/quest.cgi:172–184, lib/casino.cgi:178–190).
	DefaultIdleSleep = time.Hour
	// idleSafetyMargin is how long a missed idle cleanup can still find its room.
	idleSafetyMargin = 90 * time.Minute
)

// RoomIdle is how long a room or run survives without activity, and how long
// its members then sleep. A field below one second, the unit of stored expiries,
// means its default.
type RoomIdle struct {
	Timeout, Sleep time.Duration
}

// OrDefault replaces fields below one second.
func (r RoomIdle) OrDefault() RoomIdle {
	if r.Timeout < time.Second {
		r.Timeout = DefaultIdleTimeout
	}
	if r.Sleep < time.Second {
		r.Sleep = DefaultIdleSleep
	}
	return r
}

// SafetyTTL is the lifetime of stored state the idle cleanup must still find.
func (r RoomIdle) SafetyTTL() time.Duration {
	return r.OrDefault().Timeout + idleSafetyMargin
}

// Retention is how long an ended room's or run's records stay for a late retry
// (decision #2891): overnight, and never shorter than the stored state above,
// so a stale roster cannot repeat an exit whose record is gone.
func (r RoomIdle) Retention() time.Duration {
	return max(24*time.Hour, r.SafetyTTL())
}
