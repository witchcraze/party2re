package gvg

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sort"
	"sync"
	"time"
)

// MemoryRoomRepository is an in-memory thread-safe implementation of RoomRepository
// and its package-internal optional repositories for internal/gvg tests.
type MemoryRoomRepository struct {
	mu         sync.RWMutex
	rooms      map[string]RoomDetail
	idleScores map[string]int64
	charRooms  map[string]string
	kicks      map[[2]string]kickReceipt
	roomLocks  map[string]*sync.Mutex
	lockMu     sync.Mutex
}

var (
	_ RoomRepository         = (*MemoryRoomRepository)(nil)
	_ rejectedJoinRepository = (*MemoryRoomRepository)(nil)
	_ idleRepository         = (*MemoryRoomRepository)(nil)
	_ kickReceiptRepository  = (*MemoryRoomRepository)(nil)
)

// NewMemoryRoomRepository creates a new in-memory room repository.
func NewMemoryRoomRepository() *MemoryRoomRepository {
	return &MemoryRoomRepository{
		rooms:      make(map[string]RoomDetail),
		idleScores: make(map[string]int64),
		charRooms:  make(map[string]string),
		kicks:      make(map[[2]string]kickReceipt),
		roomLocks:  make(map[string]*sync.Mutex),
	}
}

func (m *MemoryRoomRepository) SaveRoom(_ context.Context, room GvGRoom, members []GvGMember) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.saveRoom(room, members)
	m.mapMembers(room.ID, members)
	return nil
}

func (m *MemoryRoomRepository) mapMembers(roomID string, members []GvGMember) {
	for _, member := range members {
		if m.charRooms[member.CharacterID] == "" {
			m.charRooms[member.CharacterID] = roomID
		}
	}
}

func (m *MemoryRoomRepository) saveRoom(room GvGRoom, members []GvGMember) {
	membersCopy := make([]GvGMember, len(members))
	copy(membersCopy, members)

	roomCopy := room
	roomCopy.GuildColors = maps.Clone(room.GuildColors)
	roomCopy.pendingKicks = slices.Clone(room.pendingKicks)

	m.rooms[room.ID] = RoomDetail{
		Room:    roomCopy,
		Members: membersCopy,
	}
	if m.idleScores == nil {
		m.idleScores = make(map[string]int64)
	}
	m.idleScores[room.ID] = roomCopy.UpdatedAt.Unix()
}

func (m *MemoryRoomRepository) GetRoom(_ context.Context, id string) (RoomDetail, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	detail, ok := m.rooms[id]
	if !ok {
		return RoomDetail{}, ErrRoomNotFound
	}
	membersCopy := make([]GvGMember, len(detail.Members))
	copy(membersCopy, detail.Members)

	roomCopy := detail.Room
	roomCopy.GuildColors = maps.Clone(detail.Room.GuildColors)
	roomCopy.pendingKicks = slices.Clone(detail.Room.pendingKicks)

	return RoomDetail{Room: roomCopy, Members: membersCopy}, nil
}

func (m *MemoryRoomRepository) DeleteRoom(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	delete(m.rooms, id)
	delete(m.idleScores, id)
	return nil
}

func (m *MemoryRoomRepository) ListRooms(_ context.Context) ([]RoomSummary, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var summaries []RoomSummary
	for _, d := range m.rooms {
		if d.Room.Status != StatusRecruiting || !d.Room.sleepUntil.IsZero() {
			continue
		}
		summaries = append(summaries, newRoomSummary(d))
	}

	sort.Slice(summaries, func(i, j int) bool {
		return summaries[i].CreatedAt.After(summaries[j].CreatedAt)
	})

	return summaries, nil
}

func (m *MemoryRoomRepository) GetCharacterRoom(_ context.Context, characterID string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	roomID, ok := m.charRooms[characterID]
	if !ok || roomID == "" {
		return "", ErrRoomNotFound
	}
	return roomID, nil
}

// SetCharacterRoom injects an arbitrary character-to-room mapping for in-package tests.
func (m *MemoryRoomRepository) SetCharacterRoom(_ context.Context, characterID string, roomID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.charRooms[characterID] = roomID
	return nil
}

func (m *MemoryRoomRepository) DeleteCharacterRoom(_ context.Context, characterID string, roomID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.charRooms[characterID] == roomID {
		delete(m.charRooms, characterID)
	}
	return nil
}

// WithRoomLock executes fn inside an exclusive lock for roomID.
// It supports reentrant calls within the same context.
func (m *MemoryRoomRepository) WithRoomLock(ctx context.Context, roomID string, fn func(ctx context.Context) error) error {
	if roomID == "" {
		return fn(ctx)
	}

	if isRoomLocked(ctx, roomID) {
		return fn(ctx)
	}

	m.lockMu.Lock()
	l, ok := m.roomLocks[roomID]
	if !ok {
		l = &sync.Mutex{}
		m.roomLocks[roomID] = l
	}
	m.lockMu.Unlock()

	l.Lock()
	defer l.Unlock()

	lockedCtx := withRoomLockedContext(ctx, roomID, "")
	return fn(lockedCtx)
}

func (m *MemoryRoomRepository) publishRejectedJoin(_ context.Context, detail RoomDetail) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.rooms[detail.Room.ID]; !exists {
		return ErrRoomNotFound
	}
	m.saveRoom(detail.Room, detail.Members)
	return nil
}

func (m *MemoryRoomRepository) PublishAdmission(_ context.Context, detail RoomDetail, member GvGMember) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.charRooms[member.CharacterID] != "" {
		return ErrAlreadyInRoom
	}
	if _, exists := m.rooms[detail.Room.ID]; !member.IsLeader && !exists {
		return ErrRoomNotFound
	}
	m.saveRoom(detail.Room, detail.Members)
	m.mapMembers(detail.Room.ID, detail.Members)
	return nil
}

func (m *MemoryRoomRepository) dueRooms(ctx context.Context, now time.Time, limit int) ([]string, error) {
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

func (m *MemoryRoomRepository) deferRoom(ctx context.Context, roomID string, now time.Time) error {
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

func (m *MemoryRoomRepository) getKickReceipt(_ context.Context, roomID, targetID string) (kickReceipt, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	receipt := m.kicks[[2]string{roomID, targetID}]
	if !time.Now().Before(receipt.Until.Add(lobbyIdleTimeout - KickActionWait)) {
		return kickReceipt{}, nil
	}
	return receipt, nil
}

func (m *MemoryRoomRepository) saveKickReceipt(_ context.Context, roomID string, receipt kickReceipt) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.kicks[[2]string{roomID, receipt.TargetID}] = receipt
	return nil
}
