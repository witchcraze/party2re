package gvg

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/valkey-io/valkey-go"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/timer"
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
	PublishAdmission(ctx context.Context, detail RoomDetail, member GvGMember) error
	RoomLockRepository
}

// ValkeyRoomRepository persists GvG waiting rooms in Valkey.
type ValkeyRoomRepository struct {
	client valkey.Client
	// safetyTTL is the expiry, measured from the last activity, if the idle sweep cannot run.
	safetyTTL time.Duration
}

// RepositoryOption configures a ValkeyRoomRepository.
type RepositoryOption func(*ValkeyRoomRepository)

// WithRepositoryIdle derives stored lifetimes from the idle timeout.
func WithRepositoryIdle(idle timer.RoomIdle) RepositoryOption {
	return func(v *ValkeyRoomRepository) { v.safetyTTL = idle.SafetyTTL() }
}

var _ RoomRepository = (*ValkeyRoomRepository)(nil)

func unwrapRepo[T any](repo RoomRepository) (T, bool) {
	for repo != nil {
		if target, ok := repo.(T); ok {
			return target, true
		}
		u, ok := repo.(interface{ Unwrap() RoomRepository })
		if !ok {
			break
		}
		repo = u.Unwrap()
	}
	var zero T
	return zero, false
}

type storedRoomDetail struct {
	RoomDetail
	PasswordHash string                              `json:"password_hash,omitempty"`
	GuildColors  map[string]MatchGuild               `json:"guild_colors,omitempty"`
	Kick         *kickPublication                    `json:"kick,omitempty"`
	SleepUntil   time.Time                           `json:"sleep_until,omitzero"`
	SleepUntils  map[string]time.Time                `json:"sleep_untils,omitempty"`
	MemberColors map[string]string                   `json:"member_colors,omitempty"`
	BattleActors map[string]corebattle.LifetimeActor `json:"battle_actors"`
}

// NewValkeyRoomRepository creates a new Valkey-backed room repository.
func NewValkeyRoomRepository(client valkey.Client, opts ...RepositoryOption) (*ValkeyRoomRepository, error) {
	if client == nil {
		return nil, ErrInvalidDependencies
	}
	v := &ValkeyRoomRepository{client: client, safetyTTL: timer.RoomIdle{}.SafetyTTL()}
	for _, opt := range opts {
		opt(v)
	}
	return v, nil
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

	keys, args := v.publishRoomInput(room, members, data)
	return publishRoomScript.Exec(ctx, v.client, keys, args).Error()
}

//go:embed lua/publish_room.lua
var publishRoomLua string

var publishRoomScript = valkey.NewLuaScript(publishRoomLua)

// publishRoomInput returns lua/publish_room.lua's KEYS and ARGV.
func (v *ValkeyRoomRepository) publishRoomInput(room GvGRoom, members []GvGMember, body []byte) (keys, args []string) {
	keys = []string{DefaultRoomKeyPrefix + room.ID}
	for _, m := range members {
		keys = append(keys, DefaultCharacterKeyPrefix+m.CharacterID)
	}
	return keys, []string{string(body), room.ID, strconv.FormatInt(v.lobbyExpiry(room).UnixMilli(), 10)}
}

// lobbyExpiry is shared by a room and its members' mappings.
func (v *ValkeyRoomRepository) lobbyExpiry(room GvGRoom) time.Time {
	if !room.sleepUntil.IsZero() {
		return room.sleepUntil.Add(v.safetyTTL)
	}
	return room.UpdatedAt.Add(v.safetyTTL)
}

func marshalRoom(detail RoomDetail) ([]byte, error) {
	stored := storedRoomDetail{
		RoomDetail:   detail,
		PasswordHash: detail.Room.PasswordHash,
		GuildColors:  detail.Room.GuildColors,
		Kick:         detail.Room.kick,
		SleepUntil:   detail.Room.sleepUntil,
		SleepUntils:  detail.Room.sleepUntils,
		BattleActors: make(map[string]corebattle.LifetimeActor, len(detail.Members)),
	}
	for _, m := range detail.Members {
		if m.characterColor != "" {
			if stored.MemberColors == nil {
				stored.MemberColors = make(map[string]string)
			}
			stored.MemberColors[m.CharacterID] = m.characterColor
		}
		stored.BattleActors[m.CharacterID] = m.BattleActor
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
	detail.Room.kick, detail.Room.sleepUntil, detail.Room.sleepUntils = detail.Kick, detail.SleepUntil, detail.SleepUntils
	for i := range detail.Members {
		detail.Members[i].characterColor = detail.MemberColors[detail.Members[i].CharacterID]
		detail.Members[i].BattleActor = detail.BattleActors[detail.Members[i].CharacterID]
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

// NameInUse reports whether a waiting room has name.
func (v *ValkeyRoomRepository) NameInUse(ctx context.Context, name string) (bool, error) {
	rooms, err := v.ListRooms(ctx)
	return slices.ContainsFunc(rooms, func(r RoomSummary) bool { return r.Name == name }), err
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

func (v *ValkeyRoomRepository) DeleteCharacterRoom(ctx context.Context, characterID string, roomID string) error {
	key := DefaultCharacterKeyPrefix + characterID
	return v.client.Do(ctx, v.client.B().Delifeq().Key(key).Value(roomID).Build()).Error()
}
