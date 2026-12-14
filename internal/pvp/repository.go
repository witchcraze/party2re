package pvp

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/valkey-io/valkey-go"
)

const (
	DefaultRoomKeyPrefix       = "party2:pvp:room:"
	DefaultCharacterKeyPrefix  = "party2:pvp:character:"
	DefaultRoomsActiveIndexKey = "party2:pvp:rooms:active"
)

type roomTTLContextKey struct{}

func withRemainingTTL(ctx context.Context, ttl time.Duration) context.Context {
	return context.WithValue(ctx, roomTTLContextKey{}, ttl)
}

func ttlFromContext(ctx context.Context) time.Duration {
	if ttl, ok := ctx.Value(roomTTLContextKey{}).(time.Duration); ok && ttl > 0 {
		if ttl < time.Millisecond {
			return time.Millisecond
		}
		return ttl
	}
	return DefaultLobbyTTL
}

// RoomRepository manages ephemeral colosseum room state.
type RoomRepository interface {
	SaveRoom(ctx context.Context, room ColosseumRoom, members []RoomMember) error
	GetRoom(ctx context.Context, id string) (RoomDetail, error)
	DeleteRoom(ctx context.Context, id string) error
	ListRooms(ctx context.Context) ([]RoomSummary, error)
	// PruneIndex drops index entries last active before cutoff, including those whose room is gone.
	PruneIndex(ctx context.Context, cutoff time.Time) error
	GetCharacterRoom(ctx context.Context, characterID string) (string, error)
	SetCharacterRoom(ctx context.Context, characterID string, roomID string) error
	DeleteCharacterRoom(ctx context.Context, characterID string, roomID string) error
	RoomLockRepository
}

// ValkeyRoomRepository persists colosseum rooms in Valkey with automatic 30-minute expiration.
type ValkeyRoomRepository struct {
	client valkey.Client
}

type storedLobby struct {
	storedRoomDetail
	PasswordHash     string    `json:"password_hash,omitempty"`
	FinancialVersion int       `json:"financial_version,omitempty"`
	LastActivityAt   time.Time `json:"last_activity_at,omitempty"`
}

// NewValkeyRoomRepository creates a new Valkey-backed room repository.
func NewValkeyRoomRepository(client valkey.Client) (*ValkeyRoomRepository, error) {
	if client == nil {
		return nil, ErrInvalidDependencies
	}
	return &ValkeyRoomRepository{client: client}, nil
}

func (v *ValkeyRoomRepository) SaveRoom(ctx context.Context, room ColosseumRoom, members []RoomMember) error {
	now := time.Now().UTC()
	if room.CreatedAt.IsZero() {
		room.CreatedAt = now
	}
	if room.UpdatedAt.IsZero() {
		room.UpdatedAt = now
	}

	data, err := json.Marshal(storedLobby{
		storedRoomDetail: storeRoomDetail(RoomDetail{Room: room, Members: members}),
		PasswordHash:     room.PasswordHash, FinancialVersion: room.FinancialVersion, LastActivityAt: room.LastActivityAt,
	})
	if err != nil {
		return err
	}

	key := DefaultRoomKeyPrefix + room.ID
	cmd := v.client.B().Set().Key(key).Value(string(data)).Px(ttlFromContext(ctx)).Build()
	if err := v.client.Do(ctx, cmd).Error(); err != nil {
		return err
	}

	scoreTime := room.UpdatedAt
	if !room.LastActivityAt.IsZero() {
		scoreTime = room.LastActivityAt
	}
	indexCmd := v.client.B().Zadd().Key(DefaultRoomsActiveIndexKey).ScoreMember().
		ScoreMember(float64(scoreTime.Unix()), room.ID).Build()
	return v.client.Do(ctx, indexCmd).Error()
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

	var detail storedLobby
	if err := json.Unmarshal([]byte(str), &detail); err != nil {
		return RoomDetail{}, err
	}
	detail.Room.PasswordHash = detail.PasswordHash
	detail.Room.FinancialVersion = detail.FinancialVersion
	detail.Room.LastActivityAt = detail.LastActivityAt
	return detail.restore(), nil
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
	now := time.Now().UTC()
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
		if detail.Room.Status != StatusRecruiting {
			continue
		}
		if !detail.Room.LastActivityAt.IsZero() && now.After(detail.Room.LastActivityAt.Add(DefaultLobbyTTL)) {
			continue
		}
		summaries = append(summaries, newRoomSummary(detail))
	}
	return summaries, nil
}

func (v *ValkeyRoomRepository) PruneIndex(ctx context.Context, cutoff time.Time) error {
	cmd := v.client.B().Zremrangebyscore().Key(DefaultRoomsActiveIndexKey).Min("-inf").Max("(" + strconv.FormatInt(cutoff.Unix(), 10)).Build()
	return v.client.Do(ctx, cmd).Error()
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

func (v *ValkeyRoomRepository) SetCharacterRoom(ctx context.Context, characterID string, roomID string) error {
	key := DefaultCharacterKeyPrefix + characterID
	cmd := v.client.B().Set().Key(key).Value(roomID).Px(ttlFromContext(ctx)).Build()
	return v.client.Do(ctx, cmd).Error()
}

//go:embed lua/delete_character_room.lua
var deleteCharacterRoomLua string

var deleteCharacterRoomScript = valkey.NewLuaScript(deleteCharacterRoomLua)

func (v *ValkeyRoomRepository) DeleteCharacterRoom(ctx context.Context, characterID string, roomID string) error {
	key := DefaultCharacterKeyPrefix + characterID
	return deleteCharacterRoomScript.Exec(ctx, v.client, []string{key}, []string{roomID}).Error()
}
