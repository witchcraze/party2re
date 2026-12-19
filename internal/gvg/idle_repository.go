package gvg

import (
	"context"
	"strconv"
	"time"
)

// idleRepository finds waiting rooms whose last activity has timed out.
type idleRepository interface {
	// dueRooms returns the longest-idle rooms first.
	dueRooms(ctx context.Context, now time.Time, limit int) ([]string, error)
	// deferRoom puts a failed room behind the other due rooms without hiding it from the next sweep.
	deferRoom(ctx context.Context, roomID string, now time.Time) error
}

var _ idleRepository = (*ValkeyRoomRepository)(nil)

func idleCutoff(now time.Time) int64 { return now.Add(-lobbyIdleTimeout).Unix() }

func (v *ValkeyRoomRepository) dueRooms(ctx context.Context, now time.Time, limit int) ([]string, error) {
	return v.client.Do(ctx, v.client.B().Zrangebyscore().Key(DefaultRoomsActiveIndexKey).
		Min("-inf").Max(strconv.FormatInt(idleCutoff(now), 10)).Limit(0, int64(limit)).Build()).AsStrSlice()
}

func (v *ValkeyRoomRepository) deferRoom(ctx context.Context, roomID string, now time.Time) error {
	return v.client.Do(ctx, v.client.B().Zadd().Key(DefaultRoomsActiveIndexKey).Xx().Gt().ScoreMember().
		ScoreMember(float64(idleCutoff(now)), roomID).Build()).Error()
}
