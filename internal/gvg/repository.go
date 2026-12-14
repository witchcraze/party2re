package gvg

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/valkey-io/valkey-go"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

const (
	DefaultRoomKeyPrefix       = "party2:gvg:room:"
	DefaultCharacterKeyPrefix  = "party2:gvg:character:"
	DefaultRoomsActiveIndexKey = "party2:gvg:rooms:active"
)

// RoomRepository manages ephemeral guild battle room state.
type RoomRepository interface {
	// SaveRoom publishes the roster and gives its members' mappings the room's lifetime.
	// A mapping to another room is kept.
	SaveRoom(ctx context.Context, room GvGRoom, members []GvGMember) error
	GetRoom(ctx context.Context, id string) (RoomDetail, error)
	DeleteRoom(ctx context.Context, id string) error
	ListRooms(ctx context.Context) ([]RoomSummary, error)
	GetCharacterRoom(ctx context.Context, characterID string) (string, error)
	DeleteCharacterRoom(ctx context.Context, characterID string, roomID string) error
	getKickReceipt(ctx context.Context, roomID, targetID string) (kickReceipt, error)
	saveKickReceipt(ctx context.Context, roomID string, receipt kickReceipt) error
	admissionRepository
	idleRepository
	RoomLockRepository
}

// MemoryRoomRepository is an in-memory thread-safe implementation of RoomRepository for tests.
type MemoryRoomRepository struct {
	mu         sync.RWMutex
	rooms      map[string]RoomDetail
	idleScores map[string]int64
	charRooms  map[string]string
	kicks      map[[2]string]kickReceipt
	roomLocks  map[string]*sync.Mutex
	lockMu     sync.Mutex
}

// NewMemoryRoomRepository creates a new in-memory room repository.
func NewMemoryRoomRepository() *MemoryRoomRepository { //lint:ignore production-deadcode tracked in #3408
	return &MemoryRoomRepository{
		rooms:      make(map[string]RoomDetail),
		idleScores: make(map[string]int64),
		charRooms:  make(map[string]string),
		kicks:      make(map[[2]string]kickReceipt),
		roomLocks:  make(map[string]*sync.Mutex),
	}
}

func (m *MemoryRoomRepository) SaveRoom(_ context.Context, room GvGRoom, members []GvGMember) error { //lint:ignore production-deadcode tracked in #3408
	m.mu.Lock()
	defer m.mu.Unlock()

	m.saveRoom(room, members)
	m.mapMembers(room.ID, members)
	return nil
}

func (m *MemoryRoomRepository) mapMembers(roomID string, members []GvGMember) { //lint:ignore production-deadcode tracked in #3408
	for _, member := range members {
		if m.charRooms[member.CharacterID] == "" {
			m.charRooms[member.CharacterID] = roomID
		}
	}
}

func (m *MemoryRoomRepository) saveRoom(room GvGRoom, members []GvGMember) { //lint:ignore production-deadcode tracked in #3408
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

func (m *MemoryRoomRepository) GetRoom(_ context.Context, id string) (RoomDetail, error) { //lint:ignore production-deadcode tracked in #3408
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

func (m *MemoryRoomRepository) DeleteRoom(_ context.Context, id string) error { //lint:ignore production-deadcode tracked in #3408
	m.mu.Lock()
	defer m.mu.Unlock()

	delete(m.rooms, id)
	delete(m.idleScores, id)
	return nil
}

func (m *MemoryRoomRepository) ListRooms(_ context.Context) ([]RoomSummary, error) { //lint:ignore production-deadcode tracked in #3408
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

func (m *MemoryRoomRepository) GetCharacterRoom(_ context.Context, characterID string) (string, error) { //lint:ignore production-deadcode tracked in #3408
	m.mu.RLock()
	defer m.mu.RUnlock()

	roomID, ok := m.charRooms[characterID]
	if !ok || roomID == "" {
		return "", ErrRoomNotFound
	}
	return roomID, nil
}

func (m *MemoryRoomRepository) SetCharacterRoom(_ context.Context, characterID string, roomID string) error { //lint:ignore production-deadcode tracked in #3408
	m.mu.Lock()
	defer m.mu.Unlock()

	m.charRooms[characterID] = roomID
	return nil
}

func (m *MemoryRoomRepository) DeleteCharacterRoom(_ context.Context, characterID string, roomID string) error { //lint:ignore production-deadcode tracked in #3408
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.charRooms[characterID] == roomID {
		delete(m.charRooms, characterID)
	}
	return nil
}

// WithRoomLock executes fn inside an exclusive lock for roomID.
// It supports reentrant calls within the same context.
func (m *MemoryRoomRepository) WithRoomLock(ctx context.Context, roomID string, fn func(ctx context.Context) error) error { //lint:ignore production-deadcode tracked in #3408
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

// ValkeyRoomRepository persists GvG waiting rooms in Valkey.
type ValkeyRoomRepository struct {
	client valkey.Client
}

type storedRoomDetail struct {
	RoomDetail
	PasswordHash string                               `json:"password_hash,omitempty"`
	GuildColors  map[string]MatchGuild                `json:"guild_colors,omitempty"`
	Kick         *kickPublication                     `json:"kick,omitempty"`
	PendingKicks []kickPublication                    `json:"pending_kicks,omitempty"`
	SleepUntil   time.Time                            `json:"sleep_until,omitzero"`
	SleepUntils  map[string]time.Time                 `json:"sleep_untils,omitempty"`
	MemberColors map[string]string                    `json:"member_colors,omitempty"`
	BattleActors map[string]*corebattle.LifetimeActor `json:"battle_actors,omitempty"`
}

// NewValkeyRoomRepository creates a new Valkey-backed room repository.
func NewValkeyRoomRepository(client valkey.Client) (*ValkeyRoomRepository, error) {
	if client == nil {
		return nil, ErrInvalidDependencies
	}
	return &ValkeyRoomRepository{client: client}, nil
}

func (v *ValkeyRoomRepository) SaveRoom(ctx context.Context, room GvGRoom, members []GvGMember) error {
	now := time.Now().UTC()
	if room.CreatedAt.IsZero() {
		room.CreatedAt = now
	}
	if room.UpdatedAt.IsZero() {
		room.UpdatedAt = now
	}

	data, err := marshalRoom(RoomDetail{Room: room, Members: members})
	if err != nil {
		return err
	}

	if err := v.indexRoom(ctx, room); err != nil {
		return err
	}

	keys, args := publishRoomInput(room, members, data)
	return publishRoomScript.Exec(ctx, v.client, keys, args).Error()
}

//go:embed lua/publish_room.lua
var publishRoomLua string

var publishRoomScript = valkey.NewLuaScript(publishRoomLua)

// publishRoomInput returns lua/publish_room.lua's KEYS and ARGV.
func publishRoomInput(room GvGRoom, members []GvGMember, body []byte) (keys, args []string) {
	keys = []string{DefaultRoomKeyPrefix + room.ID}
	for _, m := range members {
		keys = append(keys, DefaultCharacterKeyPrefix+m.CharacterID)
	}
	return keys, []string{string(body), room.ID, strconv.FormatInt(lobbyExpiry(room).UnixMilli(), 10)}
}

// lobbyExpiry is shared by a room and its members' mappings.
func lobbyExpiry(room GvGRoom) time.Time {
	if !room.sleepUntil.IsZero() {
		return room.sleepUntil.Add(DefaultLobbyTTL)
	}
	return room.UpdatedAt.Add(DefaultLobbyTTL)
}

func marshalRoom(detail RoomDetail) ([]byte, error) {
	stored := storedRoomDetail{
		RoomDetail:   detail,
		PasswordHash: detail.Room.PasswordHash,
		GuildColors:  detail.Room.GuildColors,
		Kick:         detail.Room.kick,
		PendingKicks: detail.Room.pendingKicks,
		SleepUntil:   detail.Room.sleepUntil,
		SleepUntils:  detail.Room.sleepUntils,
	}
	for _, m := range detail.Members {
		if m.characterColor != "" {
			if stored.MemberColors == nil {
				stored.MemberColors = make(map[string]string)
			}
			stored.MemberColors[m.CharacterID] = m.characterColor
		}
		if m.battleActor == nil {
			continue
		}
		if stored.BattleActors == nil {
			stored.BattleActors = make(map[string]*corebattle.LifetimeActor)
		}
		stored.BattleActors[m.CharacterID] = m.battleActor
	}
	return json.Marshal(stored)
}

func (v *ValkeyRoomRepository) indexRoom(ctx context.Context, room GvGRoom) error {
	// Publish the candidate first so an index failure cannot advance the room.
	cmd := v.client.B().Zadd().Key(DefaultRoomsActiveIndexKey).ScoreMember().
		ScoreMember(float64(room.UpdatedAt.Unix()), room.ID).Build()
	return v.client.Do(ctx, cmd).Error()
}

func (v *ValkeyRoomRepository) GetRoom(ctx context.Context, id string) (RoomDetail, error) {
	key := DefaultRoomKeyPrefix + id
	cmd := v.client.B().Get().Key(key).Build()
	res := v.client.Do(ctx, cmd)
	if err := res.Error(); err != nil {
		if valkey.IsValkeyNil(err) {
			return RoomDetail{}, ErrRoomNotFound
		}
		return RoomDetail{}, err
	}

	str, err := res.ToString()
	if err != nil {
		return RoomDetail{}, err
	}

	var detail storedRoomDetail
	if err := json.Unmarshal([]byte(str), &detail); err != nil {
		return RoomDetail{}, err
	}
	detail.Room.PasswordHash, detail.Room.GuildColors = detail.PasswordHash, detail.GuildColors
	detail.Room.kick, detail.Room.pendingKicks, detail.Room.sleepUntil, detail.Room.sleepUntils = detail.Kick, detail.PendingKicks, detail.SleepUntil, detail.SleepUntils
	for i := range detail.Members {
		detail.Members[i].characterColor = detail.MemberColors[detail.Members[i].CharacterID]
		detail.Members[i].battleActor = detail.BattleActors[detail.Members[i].CharacterID]
	}
	return detail.RoomDetail, nil
}

func (v *ValkeyRoomRepository) DeleteRoom(ctx context.Context, id string) error {
	key := DefaultRoomKeyPrefix + id
	delCmd := v.client.B().Del().Key(key).Build()
	if err := v.client.Do(ctx, delCmd).Error(); err != nil {
		return err
	}

	zremCmd := v.client.B().Zrem().Key(DefaultRoomsActiveIndexKey).Member(id).Build()
	return v.client.Do(ctx, zremCmd).Error()
}

func (v *ValkeyRoomRepository) ListRooms(ctx context.Context) ([]RoomSummary, error) {
	cmd := v.client.B().Zrevrange().Key(DefaultRoomsActiveIndexKey).Start(0).Stop(-1).Build()
	res := v.client.Do(ctx, cmd)
	if err := res.Error(); err != nil {
		return nil, err
	}

	roomIDs, err := res.AsStrSlice()
	if err != nil {
		return nil, err
	}

	var summaries []RoomSummary
	for _, id := range roomIDs {
		detail, err := v.GetRoom(ctx, id)
		if errors.Is(err, ErrRoomNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if detail.Room.Status != StatusRecruiting || !detail.Room.sleepUntil.IsZero() {
			continue
		}
		summaries = append(summaries, newRoomSummary(detail))
	}
	return summaries, nil
}

func (v *ValkeyRoomRepository) GetCharacterRoom(ctx context.Context, characterID string) (string, error) {
	key := DefaultCharacterKeyPrefix + characterID
	cmd := v.client.B().Get().Key(key).Build()
	res := v.client.Do(ctx, cmd)
	if err := res.Error(); err != nil {
		if valkey.IsValkeyNil(err) {
			return "", ErrRoomNotFound
		}
		return "", err
	}
	return res.ToString()
}

//go:embed lua/delete_character_room.lua
var deleteCharacterRoomLua string

var deleteCharacterRoomScript = valkey.NewLuaScript(deleteCharacterRoomLua)

func (v *ValkeyRoomRepository) DeleteCharacterRoom(ctx context.Context, characterID string, roomID string) error {
	key := DefaultCharacterKeyPrefix + characterID
	return deleteCharacterRoomScript.Exec(ctx, v.client, []string{key}, []string{roomID}).Error()
}
