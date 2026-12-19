package gvgtest

import (
	"context"
	"maps"
	"sort"
	"sync"

	"github.com/witchcraze/party2re/internal/gvg"
)

type roomLockContextKey struct{}

// MemoryRoomRepository is an in-memory thread-safe implementation of gvg.RoomRepository for tests.
type MemoryRoomRepository struct {
	mu        sync.RWMutex
	rooms     map[string]gvg.RoomDetail
	charRooms map[string]string
	roomLocks map[string]*sync.Mutex
	lockMu    sync.Mutex
}

var _ gvg.RoomRepository = (*MemoryRoomRepository)(nil)

// NewMemoryRoomRepository creates a new in-memory room repository.
func NewMemoryRoomRepository() *MemoryRoomRepository {
	return &MemoryRoomRepository{
		rooms:     make(map[string]gvg.RoomDetail),
		charRooms: make(map[string]string),
		roomLocks: make(map[string]*sync.Mutex),
	}
}

func (m *MemoryRoomRepository) SaveRoom(_ context.Context, room gvg.GvGRoom, members []gvg.GvGMember) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.saveRoom(room, members)
	m.mapMembers(room.ID, members)
	return nil
}

func (m *MemoryRoomRepository) mapMembers(roomID string, members []gvg.GvGMember) {
	for _, member := range members {
		if m.charRooms[member.CharacterID] == "" {
			m.charRooms[member.CharacterID] = roomID
		}
	}
}

func (m *MemoryRoomRepository) saveRoom(room gvg.GvGRoom, members []gvg.GvGMember) {
	membersCopy := make([]gvg.GvGMember, len(members))
	copy(membersCopy, members)

	roomCopy := room
	roomCopy.GuildColors = maps.Clone(room.GuildColors)

	m.rooms[room.ID] = gvg.RoomDetail{
		Room:    roomCopy,
		Members: membersCopy,
	}
}

func (m *MemoryRoomRepository) GetRoom(_ context.Context, id string) (gvg.RoomDetail, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	detail, ok := m.rooms[id]
	if !ok {
		return gvg.RoomDetail{}, gvg.ErrRoomNotFound
	}
	membersCopy := make([]gvg.GvGMember, len(detail.Members))
	copy(membersCopy, detail.Members)

	roomCopy := detail.Room
	roomCopy.GuildColors = maps.Clone(detail.Room.GuildColors)

	return gvg.RoomDetail{Room: roomCopy, Members: membersCopy}, nil
}

func (m *MemoryRoomRepository) DeleteRoom(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	delete(m.rooms, id)
	return nil
}

func (m *MemoryRoomRepository) ListRooms(_ context.Context) ([]gvg.RoomSummary, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var summaries []gvg.RoomSummary
	for _, d := range m.rooms {
		if d.Room.Status != gvg.StatusRecruiting {
			continue
		}
		summaries = append(summaries, roomSummary(d))
	}

	sort.Slice(summaries, func(i, j int) bool {
		return summaries[i].CreatedAt.After(summaries[j].CreatedAt)
	})

	return summaries, nil
}

func roomSummary(d gvg.RoomDetail) gvg.RoomSummary {
	names := []string{d.Room.LeaderName}
	for _, m := range d.Members {
		if m.CharacterID != d.Room.LeaderCharacterID {
			names = append(names, m.CharacterName)
		}
	}
	return gvg.RoomSummary{
		ID:                d.Room.ID,
		Name:              d.Room.Name,
		LeaderCharacterID: d.Room.LeaderCharacterID,
		LeaderName:        d.Room.LeaderName,
		MemberNames:       names,
		Speed:             d.Room.Speed,
		Stage:             d.Room.Stage,
		CurrentMembers:    len(d.Members),
		MaxMembers:        d.Room.MaxMembers,
		PrizePool:         d.Room.PrizePool,
		TargetWins:        d.Room.TargetWins,
		HasPassword:       d.Room.PasswordHash != "",
		AllowSpectators:   d.Room.AllowSpectators,
		NeedJoin:          d.Room.NeedJoin,
		Status:            d.Room.Status,
		Round:             d.Room.Round,
		CreatedAt:         d.Room.CreatedAt,
	}
}

func (m *MemoryRoomRepository) GetCharacterRoom(_ context.Context, characterID string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	roomID, ok := m.charRooms[characterID]
	if !ok || roomID == "" {
		return "", gvg.ErrRoomNotFound
	}
	return roomID, nil
}

func (m *MemoryRoomRepository) DeleteCharacterRoom(_ context.Context, characterID string, roomID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.charRooms[characterID] == roomID {
		delete(m.charRooms, characterID)
	}
	return nil
}

func (m *MemoryRoomRepository) PublishAdmission(_ context.Context, detail gvg.RoomDetail, member gvg.GvGMember) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.charRooms[member.CharacterID] != "" {
		return gvg.ErrAlreadyInRoom
	}
	if _, exists := m.rooms[detail.Room.ID]; !member.IsLeader && !exists {
		return gvg.ErrRoomNotFound
	}
	m.saveRoom(detail.Room, detail.Members)
	m.mapMembers(detail.Room.ID, detail.Members)
	return nil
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
	if err := ctx.Err(); err != nil {
		return err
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
