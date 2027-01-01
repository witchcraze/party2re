package costume

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/valkey-io/valkey-go"
)

//go:embed lua/release_with_claim.lua
var releaseWithClaimLua string

var releaseWithClaimScript = valkey.NewLuaScript(releaseWithClaimLua)

const (
	// No expiry: waking, a job change or account deletion ends a costume.
	valkeyCostumeKeyPrefix = "party2:costume:active:"
)

// ValkeyCostumeRepository stores active character costume state in Valkey Master.
type ValkeyCostumeRepository struct {
	client valkey.Client
}

// NewValkeyCostumeRepository creates a new Valkey-backed costume repository.
// It panics if client is nil.
func NewValkeyCostumeRepository(client valkey.Client) *ValkeyCostumeRepository {
	if client == nil {
		panic("costume: Valkey client is required")
	}
	return &ValkeyCostumeRepository{client: client}
}

// GetActiveCostume retrieves the active costume for a character from Valkey.
func (r *ValkeyCostumeRepository) GetActiveCostume(ctx context.Context, characterID string) (*ActiveCostume, error) {
	key := valkeyCostumeKeyPrefix + characterID
	cmd := r.client.B().Get().Key(key).Build()
	resp := r.client.Do(ctx, cmd)
	if err := resp.Error(); err != nil {
		if errors.Is(err, valkey.Nil) {
			return nil, nil
		}
		return nil, err
	}

	raw, err := resp.AsBytes()
	if err != nil {
		return nil, err
	}

	var c ActiveCostume
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// GetActiveCostumes retrieves the active costumes of many characters in one read.
func (r *ValkeyCostumeRepository) GetActiveCostumes(ctx context.Context, characterIDs []string) (map[string]*ActiveCostume, error) {
	costumes := make(map[string]*ActiveCostume)
	if len(characterIDs) == 0 {
		return costumes, nil
	}
	keys := make([]string, len(characterIDs))
	for i, id := range characterIDs {
		keys[i] = valkeyCostumeKeyPrefix + id
	}
	values, err := r.client.Do(ctx, r.client.B().Mget().Key(keys...).Build()).ToArray()
	if err != nil {
		return nil, fmt.Errorf("read active costumes: %w", err)
	}
	if len(values) != len(characterIDs) {
		return nil, fmt.Errorf("read active costumes: %d values for %d characters", len(values), len(characterIDs))
	}
	for i, value := range values {
		if value.IsNil() {
			continue
		}
		raw, err := value.AsBytes()
		if err != nil {
			return nil, fmt.Errorf("read active costume of %q: %w", characterIDs[i], err)
		}
		var c ActiveCostume
		if err := json.Unmarshal(raw, &c); err != nil {
			return nil, fmt.Errorf("decode active costume of %q: %w", characterIDs[i], err)
		}
		costumes[characterIDs[i]] = &c
	}
	return costumes, nil
}

// SaveActiveCostume stores active costume state in Valkey without a time-based expiry.
func (r *ValkeyCostumeRepository) SaveActiveCostume(ctx context.Context, costume ActiveCostume) error {
	raw, err := json.Marshal(costume)
	if err != nil {
		return err
	}

	key := valkeyCostumeKeyPrefix + costume.CharacterID
	cmd := r.client.B().Set().Key(key).Value(string(raw)).Build()
	return r.client.Do(ctx, cmd).Error()
}

// ClearActiveCostume deletes active costume rental state from Valkey.
func (r *ValkeyCostumeRepository) ClearActiveCostume(ctx context.Context, characterID string) error {
	key := valkeyCostumeKeyPrefix + characterID
	cmd := r.client.B().Del().Key(key).Build()
	return r.client.Do(ctx, cmd).Error()
}

// ClearActiveCostumeWithClaim atomically deletes active costume rental state only if claimCategory has claimToken.
func (r *ValkeyCostumeRepository) ClearActiveCostumeWithClaim(ctx context.Context, characterID, claimCategory, claimToken string) (bool, error) {
	claimToken = strings.TrimSpace(claimToken)
	if claimToken == "" {
		return false, errors.New("claim token cannot be empty")
	}
	characterID = strings.TrimSpace(characterID)
	if characterID == "" {
		return false, errors.New("character id cannot be empty")
	}
	claimCategory = strings.TrimSpace(claimCategory)
	if claimCategory == "" {
		return false, errors.New("claim category cannot be empty")
	}

	claimK := "party2:timer:" + claimCategory + ":" + characterID
	costumeK := valkeyCostumeKeyPrefix + characterID

	res := releaseWithClaimScript.Exec(ctx, r.client, []string{claimK, costumeK}, []string{claimToken})
	if res.Error() != nil {
		if valkey.IsValkeyNil(res.Error()) {
			return false, nil
		}
		return false, res.Error()
	}
	n, err := res.AsInt64()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

// RestoreActiveCostume atomically restores previous (or deletes) only while the
// stored value matches applied (or is absent when applied carries only CharacterID,
// undoing a reset), so a newer save or reset is never undone.
func (r *ValkeyCostumeRepository) RestoreActiveCostume(ctx context.Context, applied ActiveCostume, previous *ActiveCostume) (bool, error) {
	characterID := strings.TrimSpace(applied.CharacterID)
	if characterID == "" {
		return false, errors.New("character id cannot be empty")
	}
	key := valkeyCostumeKeyPrefix + characterID
	appliedEmpty := applied == (ActiveCostume{CharacterID: applied.CharacterID})
	var appliedRaw string
	if !appliedEmpty {
		raw, err := json.Marshal(applied)
		if err != nil {
			return false, err
		}
		appliedRaw = string(raw)
	}
	var previousRaw string
	if previous != nil {
		raw, err := json.Marshal(previous)
		if err != nil {
			return false, err
		}
		previousRaw = string(raw)
	}

	switch {
	case appliedEmpty && previous == nil:
		count, err := r.client.Do(ctx, r.client.B().Exists().Key(key).Build()).AsInt64()
		if err != nil {
			return false, err
		}
		return count == 0, nil
	case appliedEmpty:
		err := r.client.Do(ctx, r.client.B().Set().Key(key).Value(previousRaw).Nx().Build()).Error()
		if valkey.IsValkeyNil(err) {
			return false, nil
		}
		return err == nil, err
	case previous == nil:
		n, err := r.client.Do(ctx, r.client.B().Delifeq().Key(key).Value(appliedRaw).Build()).AsInt64()
		if err != nil {
			return false, err
		}
		return n == 1, nil
	default:
		err := r.client.Do(ctx, r.client.B().Set().Key(key).Value(previousRaw).Ifeq(appliedRaw).Build()).Error()
		if valkey.IsValkeyNil(err) {
			return false, nil
		}
		return err == nil, err
	}
}
