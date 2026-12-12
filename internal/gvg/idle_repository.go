package gvg

import (
	"context"
	"slices"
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

func idleCutoff(now time.Time) int64 { return now.Add(-lobbyIdleTimeout).Unix() }

func (v *ValkeyRoomRepository) dueRooms(ctx context.Context, now time.Time, limit int) ([]string, error) {
	return v.client.Do(ctx, v.client.B().Zrangebyscore().Key(DefaultRoomsActiveIndexKey).
		Min("-inf").Max(strconv.FormatInt(idleCutoff(now), 10)).Limit(0, int64(limit)).Build()).AsStrSlice()
}

func (v *ValkeyRoomRepository) deferRoom(ctx context.Context, roomID string, now time.Time) error {
	return v.client.Do(ctx, v.client.B().Zadd().Key(DefaultRoomsActiveIndexKey).Xx().Gt().ScoreMember().
		ScoreMember(float64(idleCutoff(now)), roomID).Build()).Error()
}

func (m *MemoryRoomRepository) dueRooms(_ context.Context, now time.Time, limit int) ([]string, error) { //lint:ignore production-deadcode tracked in #3408
	m.mu.RLock()
	defer m.mu.RUnlock()
	var ids []string
	for id, d := range m.rooms {
		if d.Room.UpdatedAt.Unix() <= idleCutoff(now) {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b string) int { return m.rooms[a].Room.UpdatedAt.Compare(m.rooms[b].Room.UpdatedAt) })
	return ids[:min(limit, len(ids))], nil
}

func (m *MemoryRoomRepository) deferRoom(context.Context, string, time.Time) error { return nil } //lint:ignore production-deadcode tracked in #3408
