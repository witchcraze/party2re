package replay

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/valkey-io/valkey-go"

	"github.com/witchcraze/party2re/internal/core/timer"
)

const (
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
	// Append keeps the lobby's newest MaxWaitingScenes scenes.
	Append(ctx context.Context, partyID string, scene LobbyScene) error
	// Read returns at most the newest MaxWaitingScenes scenes, oldest first.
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

// NewValkeyLobbySceneStore constructs a ValkeyLobbySceneStore whose scenes live as long as the waiting lobby.
func NewValkeyLobbySceneStore(client valkey.Client, idle timer.RoomIdle) *ValkeyLobbySceneStore {
	return &ValkeyLobbySceneStore{client: client, ttl: idle.SafetyTTL()}
}

func lobbyScenesKey(partyID string) (string, error) {
	if strings.TrimSpace(partyID) == "" {
		return "", ErrInvalidReplay
	}
	return lobbySceneKeyPrefix + "{" + partyID + "}:scenes", nil
}

func (s *ValkeyLobbySceneStore) Append(ctx context.Context, partyID string, scene LobbyScene) error {
	key, err := lobbyScenesKey(partyID)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(scene)
	if err != nil {
		return err
	}
	return appendLobbySceneScript.Exec(ctx, s.client, []string{key}, []string{
		string(raw),
		strconv.Itoa(MaxWaitingScenes),
		strconv.FormatInt(int64(s.ttl/time.Second), 10),
	}).Error()
}

func (s *ValkeyLobbySceneStore) Read(ctx context.Context, partyID string) ([]LobbyScene, error) {
	key, err := lobbyScenesKey(partyID)
	if err != nil {
		return nil, err
	}
	raws, err := s.client.Do(ctx, s.client.B().Lrange().Key(key).Start(-MaxWaitingScenes).Stop(-1).Build()).AsStrSlice()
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
	key, err := lobbyScenesKey(partyID)
	if err != nil {
		return err
	}
	return s.client.Do(ctx, s.client.B().Del().Key(key).Build()).Error()
}

// MemoryLobbySceneStore is the in-memory test adapter matching ValkeyLobbySceneStore semantics.
type MemoryLobbySceneStore struct {
	mu      sync.Mutex
	byParty map[string][]LobbyScene
}

func NewMemoryLobbySceneStore() *MemoryLobbySceneStore { //lint:ignore production-deadcode in-memory test adapter (05-database-and-caching.md §4)
	return &MemoryLobbySceneStore{byParty: make(map[string][]LobbyScene)}
}

func (m *MemoryLobbySceneStore) Append(_ context.Context, partyID string, scene LobbyScene) error { //lint:ignore production-deadcode in-memory test adapter (05-database-and-caching.md §4)
	if strings.TrimSpace(partyID) == "" {
		return ErrInvalidReplay
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	scenes := append(m.byParty[partyID], scene)
	m.byParty[partyID] = scenes[max(0, len(scenes)-MaxWaitingScenes):]
	return nil
}

func (m *MemoryLobbySceneStore) Read(_ context.Context, partyID string) ([]LobbyScene, error) { //lint:ignore production-deadcode in-memory test adapter (05-database-and-caching.md §4)
	if strings.TrimSpace(partyID) == "" {
		return nil, ErrInvalidReplay
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.byParty[partyID]), nil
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
