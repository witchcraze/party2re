package casino

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"
)

// MemoryRoomRepository is a thread-safe in-memory room repository for local development and unit tests.
type MemoryRoomRepository struct {
	mu         sync.RWMutex
	rooms      map[string]Room
	idleScores map[string]int64
	members    map[string]map[string]RoomMember
	charRooms  map[string]string
	roomLocks  map[string]*sync.Mutex
	lockMu     sync.Mutex
}

// NewMemoryRoomRepository creates a new in-memory room repository.
func NewMemoryRoomRepository() *MemoryRoomRepository { //lint:ignore production-deadcode tracked in #3409
	return &MemoryRoomRepository{
		rooms:      make(map[string]Room),
		idleScores: make(map[string]int64),
		members:    make(map[string]map[string]RoomMember),
		charRooms:  make(map[string]string),
		roomLocks:  make(map[string]*sync.Mutex),
	}
}

func (m *MemoryRoomRepository) isCharacterAdmittedInLiveRoomLocked(roomID, characterID string) bool { //lint:ignore production-deadcode tracked in #3409
	r, ok := m.rooms[roomID]
	if !ok || r.Status == RoomStatusDisbanded || (!r.UpdatedAt.IsZero() && r.UpdatedAt.Before(time.Now().UTC().Add(-DefaultLobbyTTL))) {
		return false
	}
	_, admitted := m.members[roomID][characterID]
	return admitted
}

func (m *MemoryRoomRepository) checkCharacterAdmissionAvailableLocked(roomID, characterID string) error { //lint:ignore production-deadcode tracked in #3409
	existing, ok := m.charRooms[characterID]
	if !ok {
		return nil
	}
	if strings.TrimSpace(existing) == "" {
		return ErrInvalidRoomMapping
	}
	if existing != roomID && m.isCharacterAdmittedInLiveRoomLocked(existing, characterID) {
		return ErrAlreadyInRoom
	}
	return nil
}

func (m *MemoryRoomRepository) CreateRoom(_ context.Context, room Room, leader RoomMember) error { //lint:ignore production-deadcode tracked in #3409
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.checkCharacterAdmissionAvailableLocked(room.ID, leader.CharacterID); err != nil {
		return err
	}

	m.rooms[room.ID] = room
	m.syncIdleScoreLocked(room)
	if m.members[room.ID] == nil {
		m.members[room.ID] = make(map[string]RoomMember)
	}
	m.members[room.ID][leader.CharacterID] = leader
	m.charRooms[leader.CharacterID] = room.ID
	return nil
}

func (m *MemoryRoomRepository) GetRoom(_ context.Context, roomID string) (*Room, error) { //lint:ignore production-deadcode tracked in #3409
	m.mu.RLock()
	defer m.mu.RUnlock()

	r, ok := m.rooms[roomID]
	if !ok || (!r.UpdatedAt.IsZero() && r.UpdatedAt.Before(time.Now().Add(-IdleRoomTimeout))) {
		return nil, ErrRoomNotFound
	}
	cpy := r
	return &cpy, nil
}

func (m *MemoryRoomRepository) GetRoomByName(_ context.Context, name string) (*Room, error) { //lint:ignore production-deadcode tracked in #3409
	m.mu.RLock()
	defer m.mu.RUnlock()

	cutoff := time.Now().Add(-IdleRoomTimeout)
	for _, r := range m.rooms {
		if r.Name == name && r.Status != RoomStatusDisbanded && !r.UpdatedAt.Before(cutoff) {
			cpy := r
			return &cpy, nil
		}
	}
	return nil, ErrRoomNotFound
}

func (m *MemoryRoomRepository) GetRoomForUpdate(ctx context.Context, roomID string) (*Room, error) { //lint:ignore production-deadcode tracked in #3409
	return m.GetRoom(ctx, roomID)
}

func (m *MemoryRoomRepository) ListActiveRooms(_ context.Context) ([]RoomDetail, error) { //lint:ignore production-deadcode tracked in #3409
	m.mu.RLock()
	defer m.mu.RUnlock()

	var list []RoomDetail
	cutoff := time.Now().Add(-IdleRoomTimeout)
	for _, r := range m.rooms {
		if r.Status != RoomStatusDisbanded && !r.UpdatedAt.Before(cutoff) {
			memsMap := m.members[r.ID]
			var mems []RoomMember
			for _, mem := range memsMap {
				mems = append(mems, mem)
			}
			list = append(list, RoomDetail{Room: r, Members: mems})
		}
	}
	return list, nil
}

func (m *MemoryRoomRepository) UpdateRoom(_ context.Context, room Room) error { //lint:ignore production-deadcode tracked in #3409
	m.mu.Lock()
	defer m.mu.Unlock()

	m.rooms[room.ID] = room
	m.syncIdleScoreLocked(room)
	if room.Status == RoomStatusDisbanded {
		for charID, rID := range m.charRooms {
			if rID == room.ID {
				delete(m.charRooms, charID)
			}
		}
	}
	return nil
}

func (m *MemoryRoomRepository) DeleteRoom(_ context.Context, roomID string) error { //lint:ignore production-deadcode tracked in #3409
	m.mu.Lock()
	defer m.mu.Unlock()

	if r, ok := m.rooms[roomID]; ok {
		r.Status = RoomStatusDisbanded
		m.rooms[roomID] = r
	}
	delete(m.idleScores, roomID)
	delete(m.members, roomID)
	for charID, rID := range m.charRooms {
		if rID == roomID {
			delete(m.charRooms, charID)
		}
	}
	return nil
}

func (m *MemoryRoomRepository) syncIdleScoreLocked(room Room) { //lint:ignore production-deadcode tracked in #3409
	if m.idleScores == nil {
		m.idleScores = make(map[string]int64)
	}
	if room.Status == RoomStatusDisbanded {
		delete(m.idleScores, room.ID)
		return
	}
	m.idleScores[room.ID] = room.UpdatedAt.Unix()
}

func (m *MemoryRoomRepository) ListIdleRoomIDs(ctx context.Context, cutoff time.Time, limit int) ([]string, error) { //lint:ignore production-deadcode tracked in #3409
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		return nil, nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()

	cutoffUnix := cutoff.Unix()
	scoreOf := func(id string, r Room) int64 {
		if s, ok := m.idleScores[id]; ok {
			return s
		}
		return r.UpdatedAt.Unix()
	}
	var ids []string
	for id, r := range m.rooms {
		if r.Status != RoomStatusDisbanded && scoreOf(id, r) <= cutoffUnix {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b string) int {
		if sa, sb := scoreOf(a, m.rooms[a]), scoreOf(b, m.rooms[b]); sa != sb {
			return cmp.Compare(sa, sb)
		}
		return cmp.Compare(a, b)
	})
	return ids[:min(limit, len(ids))], nil
}

func (m *MemoryRoomRepository) DeferIdleRoom(ctx context.Context, roomID string, cutoff time.Time) error { //lint:ignore production-deadcode tracked in #3409
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.rooms[roomID]
	if !ok || r.Status == RoomStatusDisbanded {
		return nil
	}
	if m.idleScores == nil {
		m.idleScores = make(map[string]int64)
	}
	cur, ok := m.idleScores[roomID]
	if !ok {
		cur = r.UpdatedAt.Unix()
	}
	if target := cutoff.Unix(); cur < target {
		m.idleScores[roomID] = target
	}
	return nil
}

func (m *MemoryRoomRepository) GetRoomForPurge(_ context.Context, roomID string) (*RoomDetail, error) { //lint:ignore production-deadcode tracked in #3409
	m.mu.RLock()
	defer m.mu.RUnlock()
	room, ok := m.rooms[roomID]
	if !ok {
		return nil, ErrRoomNotFound
	}
	detail := &RoomDetail{Room: room}
	for _, member := range m.members[roomID] {
		detail.Members = append(detail.Members, member)
	}
	return detail, nil
}

func (m *MemoryRoomRepository) AddMember(_ context.Context, member RoomMember) error { //lint:ignore production-deadcode tracked in #3409
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.checkCharacterAdmissionAvailableLocked(member.RoomID, member.CharacterID); err != nil {
		return err
	}
	if m.members[member.RoomID] == nil {
		m.members[member.RoomID] = make(map[string]RoomMember)
	}
	m.members[member.RoomID][member.CharacterID] = member
	m.charRooms[member.CharacterID] = member.RoomID
	return nil
}

func (m *MemoryRoomRepository) GetMember(_ context.Context, roomID string, characterID string) (*RoomMember, error) { //lint:ignore production-deadcode tracked in #3409
	m.mu.RLock()
	defer m.mu.RUnlock()

	mems, ok := m.members[roomID]
	if !ok {
		return nil, ErrMemberNotFound
	}
	mem, ok := mems[characterID]
	if !ok {
		return nil, ErrMemberNotFound
	}
	cpy := mem
	return &cpy, nil
}

func (m *MemoryRoomRepository) GetMemberForUpdate(ctx context.Context, roomID string, characterID string) (*RoomMember, error) { //lint:ignore production-deadcode tracked in #3409
	return m.GetMember(ctx, roomID, characterID)
}

func (m *MemoryRoomRepository) ListMembers(_ context.Context, roomID string) ([]RoomMember, error) { //lint:ignore production-deadcode tracked in #3409
	m.mu.RLock()
	defer m.mu.RUnlock()

	mems, ok := m.members[roomID]
	if !ok {
		return nil, nil
	}
	var list []RoomMember
	for _, v := range mems {
		list = append(list, v)
	}
	return list, nil
}

func (m *MemoryRoomRepository) ListMembersForUpdate(ctx context.Context, roomID string) ([]RoomMember, error) { //lint:ignore production-deadcode tracked in #3409
	return m.ListMembers(ctx, roomID)
}

func (m *MemoryRoomRepository) UpdateMember(_ context.Context, member RoomMember) error { //lint:ignore production-deadcode tracked in #3409
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.members[member.RoomID] != nil {
		m.members[member.RoomID][member.CharacterID] = member
	}
	return nil
}

func (m *MemoryRoomRepository) RemoveMember(_ context.Context, roomID string, characterID string) error { //lint:ignore production-deadcode tracked in #3409
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.members[roomID] != nil {
		delete(m.members[roomID], characterID)
	}
	if m.charRooms[characterID] == roomID {
		delete(m.charRooms, characterID)
	}
	return nil
}

func (m *MemoryRoomRepository) GetCharacterRoom(_ context.Context, characterID string) (string, error) { //lint:ignore production-deadcode tracked in #3409
	m.mu.RLock()
	defer m.mu.RUnlock()

	roomID, ok := m.charRooms[characterID]
	if !ok {
		return "", ErrRoomNotFound
	}
	if strings.TrimSpace(roomID) == "" {
		return "", ErrInvalidRoomMapping
	}
	return roomID, nil
}

// WithRoomLock executes fn inside an exclusive lock for roomID.
// It supports reentrant calls within the same context.
func (m *MemoryRoomRepository) WithRoomLock(ctx context.Context, roomID string, fn func(ctx context.Context) error) error { //lint:ignore production-deadcode tracked in #3409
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

	lockedCtx := withRoomLockedContext(ctx, roomID)
	return fn(lockedCtx)
}
