package casinotest

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/witchcraze/party2re/internal/casino"
)

const roomRosterTTL = casino.IdleRoomTimeout + time.Hour

type roomLockContextKey struct{}

// MemoryRoomRepository is a thread-safe in-memory room repository for unit and HTTP tests.
type MemoryRoomRepository struct {
	mu         sync.RWMutex
	rooms      map[string]casino.Room
	idleScores map[string]int64
	members    map[string]map[string]casino.RoomMember
	charRooms  map[string]string
	roomLocks  map[string]*sync.Mutex
	lockMu     sync.Mutex
}

var _ casino.RoomRepository = (*MemoryRoomRepository)(nil)

// NewMemoryRoomRepository creates a new in-memory room repository.
func NewMemoryRoomRepository() *MemoryRoomRepository {
	return &MemoryRoomRepository{
		rooms:      make(map[string]casino.Room),
		idleScores: make(map[string]int64),
		members:    make(map[string]map[string]casino.RoomMember),
		charRooms:  make(map[string]string),
		roomLocks:  make(map[string]*sync.Mutex),
	}
}

func (m *MemoryRoomRepository) isCharacterAdmittedInLiveRoomLocked(roomID, characterID string) bool {
	r, ok := m.rooms[roomID]
	if !ok || r.Status == casino.RoomStatusDisbanded || (!r.UpdatedAt.IsZero() && r.UpdatedAt.Before(time.Now().UTC().Add(-casino.DefaultLobbyTTL))) {
		return false
	}
	_, admitted := m.members[roomID][characterID]
	return admitted
}

func (m *MemoryRoomRepository) checkCharacterAdmissionAvailableLocked(roomID, characterID string) error {
	existing, ok := m.charRooms[characterID]
	if !ok {
		return nil
	}
	if strings.TrimSpace(existing) == "" {
		return casino.ErrInvalidRoomMapping
	}
	if existing != roomID && m.isCharacterAdmittedInLiveRoomLocked(existing, characterID) {
		return casino.ErrAlreadyInRoom
	}
	return nil
}

func (m *MemoryRoomRepository) CreateRoom(_ context.Context, room casino.Room, leader casino.RoomMember) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.checkCharacterAdmissionAvailableLocked(room.ID, leader.CharacterID); err != nil {
		return err
	}

	m.rooms[room.ID] = room
	m.syncIdleScoreLocked(room)
	if m.members[room.ID] == nil {
		m.members[room.ID] = make(map[string]casino.RoomMember)
	}
	m.members[room.ID][leader.CharacterID] = leader
	m.charRooms[leader.CharacterID] = room.ID
	return nil
}

func (m *MemoryRoomRepository) GetRoom(_ context.Context, roomID string) (*casino.Room, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	r, ok := m.rooms[roomID]
	if !ok || (!r.UpdatedAt.IsZero() && r.UpdatedAt.Before(time.Now().Add(-casino.IdleRoomTimeout))) {
		return nil, casino.ErrRoomNotFound
	}
	cpy := r
	return &cpy, nil
}

func (m *MemoryRoomRepository) GetRoomByName(_ context.Context, name string) (*casino.Room, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	cutoff := time.Now().Add(-casino.IdleRoomTimeout)
	for _, r := range m.rooms {
		if r.Name == name && r.Status != casino.RoomStatusDisbanded && !r.UpdatedAt.Before(cutoff) {
			cpy := r
			return &cpy, nil
		}
	}
	return nil, casino.ErrRoomNotFound
}

func (m *MemoryRoomRepository) GetRoomForUpdate(ctx context.Context, roomID string) (*casino.Room, error) {
	return m.GetRoom(ctx, roomID)
}

func (m *MemoryRoomRepository) ListActiveRooms(_ context.Context) ([]casino.RoomDetail, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var list []casino.RoomDetail
	cutoff := time.Now().Add(-casino.IdleRoomTimeout)
	for _, r := range m.rooms {
		if r.Status != casino.RoomStatusDisbanded && !r.UpdatedAt.Before(cutoff) {
			memsMap := m.members[r.ID]
			var mems []casino.RoomMember
			for _, mem := range memsMap {
				mems = append(mems, mem)
			}
			list = append(list, casino.RoomDetail{Room: r, Members: mems})
		}
	}
	return list, nil
}

func (m *MemoryRoomRepository) UpdateRoom(_ context.Context, room casino.Room) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.rooms[room.ID] = room
	m.syncIdleScoreLocked(room)
	if room.Status == casino.RoomStatusDisbanded {
		for charID, rID := range m.charRooms {
			if rID == room.ID {
				delete(m.charRooms, charID)
			}
		}
	}
	return nil
}

// UpdateRoomDetail applies the same complete-snapshot boundary as the Valkey adapter.
func (m *MemoryRoomRepository) UpdateRoomDetail(_ context.Context, detail casino.RoomDetail) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.rooms[detail.Room.ID]; !exists {
		return casino.ErrRoomNotFound
	}
	for charID := range m.members[detail.Room.ID] {
		if detail.Room.Status == casino.RoomStatusDisbanded || !slices.ContainsFunc(detail.Members, func(member casino.RoomMember) bool { return member.CharacterID == charID }) {
			if m.charRooms[charID] == detail.Room.ID {
				delete(m.charRooms, charID)
			}
		}
	}
	m.rooms[detail.Room.ID] = detail.Room
	m.syncIdleScoreLocked(detail.Room)
	m.members[detail.Room.ID] = make(map[string]casino.RoomMember, len(detail.Members))
	for _, member := range detail.Members {
		m.members[detail.Room.ID][member.CharacterID] = member
	}
	return nil
}

func (m *MemoryRoomRepository) PublishDeparture(ctx context.Context, d casino.Departure) error {
	d.Detail.Room.PasswordHash = d.PasswordHash
	d.Detail.Room.DepartureVersion = d.Version
	elapsed := time.Since(d.Detail.Room.UpdatedAt)
	live := elapsed <= casino.IdleRoomTimeout
	if elapsed >= roomRosterTTL || (!live && d.Detail.Room.Status == casino.RoomStatusDisbanded) {
		if err := m.DeleteRoom(ctx, d.Detail.Room.ID); err != nil {
			return err
		}
	} else {
		m.mu.Lock()
		// A pending snapshot can restore a lost room, just as the real adapter does.
		if _, exists := m.rooms[d.Detail.Room.ID]; !exists {
			m.rooms[d.Detail.Room.ID] = d.Detail.Room
		}
		m.mu.Unlock()
		if err := m.UpdateRoomDetail(ctx, d.Detail); err != nil {
			return err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var syncErr error
	for _, characterID := range d.ClaimedIDs {
		retained := live && d.Detail.Room.Status != casino.RoomStatusDisbanded && slices.ContainsFunc(d.Detail.Members, func(member casino.RoomMember) bool { return member.CharacterID == characterID })
		current := m.charRooms[characterID]
		if retained {
			if current != "" && current != d.Detail.Room.ID {
				syncErr = errors.Join(syncErr, &casino.SecondarySyncError{Err: casino.ErrAlreadyInRoom})
			} else {
				m.charRooms[characterID] = d.Detail.Room.ID
			}
		} else if current == d.Detail.Room.ID {
			delete(m.charRooms, characterID)
		}
	}
	return syncErr
}

func (m *MemoryRoomRepository) DeleteRoom(_ context.Context, roomID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if r, ok := m.rooms[roomID]; ok {
		r.Status = casino.RoomStatusDisbanded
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

func (m *MemoryRoomRepository) syncIdleScoreLocked(room casino.Room) {
	if m.idleScores == nil {
		m.idleScores = make(map[string]int64)
	}
	if room.Status == casino.RoomStatusDisbanded {
		delete(m.idleScores, room.ID)
		return
	}
	m.idleScores[room.ID] = room.UpdatedAt.Unix()
}

func (m *MemoryRoomRepository) ListIdleRoomIDs(ctx context.Context, cutoff time.Time, limit int) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		return nil, nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()

	cutoffUnix := cutoff.Unix()
	scoreOf := func(id string, r casino.Room) int64 {
		if s, ok := m.idleScores[id]; ok {
			return s
		}
		return r.UpdatedAt.Unix()
	}
	var ids []string
	for id, r := range m.rooms {
		if r.Status != casino.RoomStatusDisbanded && scoreOf(id, r) <= cutoffUnix {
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

func (m *MemoryRoomRepository) DeferIdleRoom(ctx context.Context, roomID string, cutoff time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.rooms[roomID]
	if !ok || r.Status == casino.RoomStatusDisbanded {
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

func (m *MemoryRoomRepository) GetRoomForPurge(_ context.Context, roomID string) (*casino.RoomDetail, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	room, ok := m.rooms[roomID]
	if !ok {
		return nil, casino.ErrRoomNotFound
	}
	detail := &casino.RoomDetail{Room: room}
	for _, member := range m.members[roomID] {
		detail.Members = append(detail.Members, member)
	}
	return detail, nil
}

func (m *MemoryRoomRepository) AddMember(_ context.Context, member casino.RoomMember) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.checkCharacterAdmissionAvailableLocked(member.RoomID, member.CharacterID); err != nil {
		return err
	}
	if m.members[member.RoomID] == nil {
		m.members[member.RoomID] = make(map[string]casino.RoomMember)
	}
	m.members[member.RoomID][member.CharacterID] = member
	m.charRooms[member.CharacterID] = member.RoomID
	return nil
}

func (m *MemoryRoomRepository) GetMember(_ context.Context, roomID string, characterID string) (*casino.RoomMember, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	mems, ok := m.members[roomID]
	if !ok {
		return nil, casino.ErrMemberNotFound
	}
	mem, ok := mems[characterID]
	if !ok {
		return nil, casino.ErrMemberNotFound
	}
	cpy := mem
	return &cpy, nil
}

func (m *MemoryRoomRepository) GetMemberForUpdate(ctx context.Context, roomID string, characterID string) (*casino.RoomMember, error) {
	return m.GetMember(ctx, roomID, characterID)
}

func (m *MemoryRoomRepository) ListMembers(_ context.Context, roomID string) ([]casino.RoomMember, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	mems, ok := m.members[roomID]
	if !ok {
		return nil, nil
	}
	var list []casino.RoomMember
	for _, v := range mems {
		list = append(list, v)
	}
	return list, nil
}

func (m *MemoryRoomRepository) ListMembersForUpdate(ctx context.Context, roomID string) ([]casino.RoomMember, error) {
	return m.ListMembers(ctx, roomID)
}

func (m *MemoryRoomRepository) UpdateMember(_ context.Context, member casino.RoomMember) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.members[member.RoomID] != nil {
		m.members[member.RoomID][member.CharacterID] = member
	}
	return nil
}

func (m *MemoryRoomRepository) RemoveMember(_ context.Context, roomID string, characterID string) error {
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

func (m *MemoryRoomRepository) GetCharacterRoom(_ context.Context, characterID string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	roomID, ok := m.charRooms[characterID]
	if !ok {
		return "", casino.ErrRoomNotFound
	}
	if strings.TrimSpace(roomID) == "" {
		return "", casino.ErrInvalidRoomMapping
	}
	return roomID, nil
}

// WithRoomLock executes fn inside an exclusive lock for roomID.
// It supports reentrant calls within the same context.
func (m *MemoryRoomRepository) WithRoomLock(ctx context.Context, roomID string, fn func(ctx context.Context) error) error {
	if roomID == "" {
		return fn(ctx)
	}

	if val, ok := ctx.Value(roomLockContextKey{}).(string); ok && val == roomID {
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

	lockedCtx := context.WithValue(ctx, roomLockContextKey{}, roomID)
	return fn(lockedCtx)
}
