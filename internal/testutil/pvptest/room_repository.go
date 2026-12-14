package pvptest

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/witchcraze/party2re/internal/pvp"
)

type roomLockContextKey struct{}

// MemoryRoomRepository is an in-memory thread-safe implementation of pvp.RoomRepository for tests.
type MemoryRoomRepository struct {
	mu        sync.RWMutex
	rooms     map[string]pvp.RoomDetail
	charRooms map[string]string
	roomLocks map[string]*sync.Mutex
	lockMu    sync.Mutex
}

var _ pvp.RoomRepository = (*MemoryRoomRepository)(nil)

// NewMemoryRoomRepository creates a new in-memory room repository.
func NewMemoryRoomRepository() *MemoryRoomRepository {
	return &MemoryRoomRepository{
		rooms:     make(map[string]pvp.RoomDetail),
		charRooms: make(map[string]string),
		roomLocks: make(map[string]*sync.Mutex),
	}
}

func (m *MemoryRoomRepository) SaveRoom(_ context.Context, room pvp.ColosseumRoom, members []pvp.RoomMember) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	membersCopy := make([]pvp.RoomMember, len(members))
	copy(membersCopy, members)

	m.rooms[room.ID] = pvp.RoomDetail{
		Room:    room,
		Members: membersCopy,
	}
	return nil
}

func (m *MemoryRoomRepository) GetRoom(_ context.Context, id string) (pvp.RoomDetail, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	detail, ok := m.rooms[id]
	if !ok {
		return pvp.RoomDetail{}, pvp.ErrRoomNotFound
	}
	membersCopy := make([]pvp.RoomMember, len(detail.Members))
	copy(membersCopy, detail.Members)

	return pvp.RoomDetail{Room: detail.Room, Members: membersCopy}, nil
}

func (m *MemoryRoomRepository) DeleteRoom(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if detail, ok := m.rooms[id]; ok {
		for _, mem := range detail.Members {
			if m.charRooms[mem.CharacterID] == id {
				delete(m.charRooms, mem.CharacterID)
			}
		}
	}
	delete(m.rooms, id)
	return nil
}

func (m *MemoryRoomRepository) ListRooms(_ context.Context) ([]pvp.RoomSummary, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var summaries []pvp.RoomSummary
	for _, d := range m.rooms {
		if d.Room.Status != pvp.StatusRecruiting {
			continue
		}
		summaries = append(summaries, roomSummary(d))
	}
	sort.Slice(summaries, func(i, j int) bool {
		return summaries[i].CreatedAt.After(summaries[j].CreatedAt)
	})
	return summaries, nil
}

// PruneIndex is a no-op: the in-memory repository lists its rooms without an index.
func (m *MemoryRoomRepository) PruneIndex(context.Context, time.Time) error { return nil }

func roomSummary(d pvp.RoomDetail) pvp.RoomSummary {
	names := []string{d.Room.LeaderName}
	for _, m := range d.Members {
		if m.CharacterID != d.Room.LeaderCharacterID {
			names = append(names, m.CharacterName)
		}
	}
	return pvp.RoomSummary{
		ID:                d.Room.ID,
		Name:              d.Room.Name,
		LeaderCharacterID: d.Room.LeaderCharacterID,
		LeaderName:        d.Room.LeaderName,
		MemberNames:       names,
		Speed:             d.Room.Speed,
		Stage:             d.Room.Stage,
		CurrentMembers:    len(d.Members),
		MaxMembers:        d.Room.MaxMembers,
		Bet:               d.Room.Bet,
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
		return "", pvp.ErrRoomNotFound
	}
	return roomID, nil
}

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
