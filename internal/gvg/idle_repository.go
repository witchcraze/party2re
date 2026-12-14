package gvg

import (
	"cmp"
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

func (m *MemoryRoomRepository) dueRooms(ctx context.Context, now time.Time, limit int) ([]string, error) { //lint:ignore production-deadcode tracked in #3408
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	cutoff := idleCutoff(now)
	scoreOf := func(id string) int64 {
		if s, ok := m.idleScores[id]; ok {
			return s
		}
		return m.rooms[id].Room.UpdatedAt.Unix()
	}
	var ids []string
	for id := range m.rooms {
		if scoreOf(id) <= cutoff {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b string) int {
		if sa, sb := scoreOf(a), scoreOf(b); sa != sb {
			return cmp.Compare(sa, sb)
		}
		return cmp.Compare(a, b)
	})
	if limit <= 0 {
		return nil, nil
	}
	return ids[:min(limit, len(ids))], nil
}

func (m *MemoryRoomRepository) deferRoom(ctx context.Context, roomID string, now time.Time) error { //lint:ignore production-deadcode tracked in #3408
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.rooms[roomID]
	if !ok {
		return nil
	}
	if m.idleScores == nil {
		m.idleScores = make(map[string]int64)
	}
	cur, ok := m.idleScores[roomID]
	if !ok {
		cur = d.Room.UpdatedAt.Unix()
	}
	if target := idleCutoff(now); cur < target {
		m.idleScores[roomID] = target
	}
	return nil
}
