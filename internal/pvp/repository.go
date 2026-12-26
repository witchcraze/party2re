package pvp

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/core/timer"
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

func (v *ValkeyRoomRepository) ttlFromContext(ctx context.Context) time.Duration {
	if ttl, ok := ctx.Value(roomTTLContextKey{}).(time.Duration); ok && ttl > 0 {
		if ttl < time.Millisecond {
			return time.Millisecond
		}
		return ttl
	}
	return v.idle.Timeout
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

// ValkeyRoomRepository persists colosseum rooms in Valkey that expire with the idle timeout.
type ValkeyRoomRepository struct {
	client valkey.Client
	idle   timer.RoomIdle
}

// RepositoryOption configures a ValkeyRoomRepository.
type RepositoryOption func(*ValkeyRoomRepository)

// WithRepositoryIdle overrides the idle timeout that bounds room and mapping lifetimes.
func WithRepositoryIdle(idle timer.RoomIdle) RepositoryOption {
	return func(v *ValkeyRoomRepository) { v.idle = idle.OrDefault() }
}

type storedLobby struct {
	storedRoomDetail
	PasswordHash     string    `json:"password_hash,omitempty"`
	FinancialVersion int       `json:"financial_version,omitempty"`
	LastActivityAt   time.Time `json:"last_activity_at,omitempty"`
}

// NewValkeyRoomRepository creates a new Valkey-backed room repository.
func NewValkeyRoomRepository(client valkey.Client, opts ...RepositoryOption) (*ValkeyRoomRepository, error) {
	if client == nil {
		return nil, ErrInvalidDependencies
	}
	v := &ValkeyRoomRepository{client: client, idle: timer.RoomIdle{}.OrDefault()}
	for _, opt := range opts {
		opt(v)
	}
	return v, nil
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
	cmd := v.client.B().Set().Key(key).Value(string(data)).Px(v.ttlFromContext(ctx)).Build()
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
		if !detail.Room.LastActivityAt.IsZero() && now.After(detail.Room.LastActivityAt.Add(v.idle.Timeout)) {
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
	cmd := v.client.B().Set().Key(key).Value(roomID).Px(v.ttlFromContext(ctx)).Build()
	return v.client.Do(ctx, cmd).Error()
}

func (v *ValkeyRoomRepository) DeleteCharacterRoom(ctx context.Context, characterID string, roomID string) error {
	key := DefaultCharacterKeyPrefix + characterID
	return v.client.Do(ctx, v.client.B().Delifeq().Key(key).Value(roomID).Build()).Error()
}
