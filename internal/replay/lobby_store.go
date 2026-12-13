package replay

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/valkey-io/valkey-go"
)

const (
	// DefaultLobbySceneTTL matches the waiting party lobby's 2-hour safety expiry.
	DefaultLobbySceneTTL = 2 * time.Hour

	lobbySceneKeyPrefix = "party2:party:replay:"
)

// LobbyScene is one encoded pre-run scene staged for a waiting Adventure party lobby.
type LobbyScene struct {
	CommandID string `json:"command_id"`
	ActorID   string `json:"actor_id"`
	SceneJSON string `json:"scene_json"`
}

// LobbySceneStore persists pre-run scenes for waiting Adventure party lobbies until
// the run's start transaction adopts them or lobby disposal deletes them.
type LobbySceneStore interface {
	Append(ctx context.Context, partyID string, scene LobbyScene, limit int64) (bool, error)
	Read(ctx context.Context, partyID string) ([]LobbyScene, error)
	Delete(ctx context.Context, partyID string) error
}

//go:embed lua/append_lobby_scene.lua
var appendLobbySceneLua string

var appendLobbySceneScript = valkey.NewLuaScript(appendLobbySceneLua)

// ValkeyLobbySceneStore keeps waiting Adventure party lobby scenes in Valkey Master.
type ValkeyLobbySceneStore struct {
	client valkey.Client
	ttl    time.Duration
}

// NewValkeyLobbySceneStore constructs a ValkeyLobbySceneStore; non-positive ttl uses DefaultLobbySceneTTL.
func NewValkeyLobbySceneStore(client valkey.Client, ttl time.Duration) *ValkeyLobbySceneStore {
	if ttl < time.Second {
		ttl = DefaultLobbySceneTTL
	}
	return &ValkeyLobbySceneStore{client: client, ttl: ttl}
}

func lobbySceneKeys(partyID string) (scenesKey, bytesKey string, err error) {
	if strings.TrimSpace(partyID) == "" {
		return "", "", ErrInvalidReplay
	}
	// Hash tag keeps both keys in one slot for clustered Valkey Lua execution.
	base := lobbySceneKeyPrefix + "{" + partyID + "}"
	return base + ":scenes", base + ":bytes", nil
}

func (s *ValkeyLobbySceneStore) Append(ctx context.Context, partyID string, scene LobbyScene, limit int64) (bool, error) {
	scenesKey, bytesKey, err := lobbySceneKeys(partyID)
	if err != nil {
		return false, err
	}
	raw, err := json.Marshal(scene)
	if err != nil {
		return false, err
	}
	n, err := appendLobbySceneScript.Exec(ctx, s.client, []string{scenesKey, bytesKey}, []string{
		strconv.FormatInt(limit, 10),
		string(raw),
		strconv.FormatInt(int64(s.ttl/time.Second), 10),
		strconv.Itoa(len(scene.SceneJSON)),
	}).AsInt64()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

func (s *ValkeyLobbySceneStore) Read(ctx context.Context, partyID string) ([]LobbyScene, error) {
	scenesKey, _, err := lobbySceneKeys(partyID)
	if err != nil {
		return nil, err
	}
	raws, err := s.client.Do(ctx, s.client.B().Lrange().Key(scenesKey).Start(0).Stop(-1).Build()).AsStrSlice()
	if err != nil && !errors.Is(err, valkey.Nil) {
		return nil, err
	}
	out := make([]LobbyScene, 0, len(raws))
	for _, raw := range raws {
		var sc LobbyScene
		if err := json.Unmarshal([]byte(raw), &sc); err != nil {
			return nil, fmt.Errorf("replay lobby scene decode %s: %w", partyID, err)
		}
		out = append(out, sc)
	}
	return out, nil
}

func (s *ValkeyLobbySceneStore) Delete(ctx context.Context, partyID string) error {
	scenesKey, bytesKey, err := lobbySceneKeys(partyID)
	if err != nil {
		return err
	}
	return s.client.Do(ctx, s.client.B().Del().Key(scenesKey, bytesKey).Build()).Error()
}

// MemoryLobbySceneStore is the in-memory test adapter matching ValkeyLobbySceneStore semantics.
type MemoryLobbySceneStore struct {
	mu      sync.Mutex
	byParty map[string]*memoryLobbyEntry
}

type memoryLobbyEntry struct {
	scenes []LobbyScene
	total  int64
}

func NewMemoryLobbySceneStore() *MemoryLobbySceneStore { //lint:ignore production-deadcode in-memory test adapter (05-database-and-caching.md §4)
	return &MemoryLobbySceneStore{byParty: make(map[string]*memoryLobbyEntry)}
}

func (m *MemoryLobbySceneStore) Append(_ context.Context, partyID string, scene LobbyScene, limit int64) (bool, error) { //lint:ignore production-deadcode in-memory test adapter (05-database-and-caching.md §4)
	if strings.TrimSpace(partyID) == "" {
		return false, ErrInvalidReplay
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.byParty[partyID]
	if e == nil {
		e = &memoryLobbyEntry{}
		m.byParty[partyID] = e
	}
	if e.total > limit {
		return false, nil
	}
	e.scenes = append(e.scenes, scene)
	e.total += int64(len(scene.SceneJSON))
	return true, nil
}

func (m *MemoryLobbySceneStore) Read(_ context.Context, partyID string) ([]LobbyScene, error) { //lint:ignore production-deadcode in-memory test adapter (05-database-and-caching.md §4)
	if strings.TrimSpace(partyID) == "" {
		return nil, ErrInvalidReplay
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.byParty[partyID]
	if e == nil {
		return nil, nil
	}
	out := make([]LobbyScene, len(e.scenes))
	copy(out, e.scenes)
	return out, nil
}

func (m *MemoryLobbySceneStore) Delete(_ context.Context, partyID string) error { //lint:ignore production-deadcode in-memory test adapter (05-database-and-caching.md §4)
	if strings.TrimSpace(partyID) == "" {
		return ErrInvalidReplay
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.byParty, partyID)
	return nil
}
