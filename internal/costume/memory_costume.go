//lint:file-ignore production-deadcode in-memory test adapter

package costume

import (
	"context"
	"errors"
	"strings"
	"sync"
)

// ClaimExecutor executes an action within the exclusive claim ownership boundary.
type ClaimExecutor func(ctx context.Context, category, targetID, token string, action func() error) (bool, error)

// MemoryCostumeRepository provides thread-safe in-memory costume storage.
type MemoryCostumeRepository struct {
	mu            sync.RWMutex
	costumes      map[string]ActiveCostume
	claimExecutor ClaimExecutor
}

// NewMemoryCostumeRepository creates a new in-memory costume repository.
func NewMemoryCostumeRepository() *MemoryCostumeRepository {
	return &MemoryCostumeRepository{
		costumes: make(map[string]ActiveCostume),
	}
}

// SetClaimExecutor registers an atomic claim execution boundary for claim-guarded reset.
func (r *MemoryCostumeRepository) SetClaimExecutor(executor ClaimExecutor) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.claimExecutor = executor
}

// GetActiveCostume retrieves the active costume from memory.
func (r *MemoryCostumeRepository) GetActiveCostume(_ context.Context, characterID string) (*ActiveCostume, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	c, ok := r.costumes[characterID]
	if !ok {
		return nil, nil
	}
	res := c
	return &res, nil
}

// GetActiveCostumes retrieves the active costumes of many characters from memory.
func (r *MemoryCostumeRepository) GetActiveCostumes(_ context.Context, characterIDs []string) (map[string]*ActiveCostume, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	costumes := make(map[string]*ActiveCostume)
	for _, id := range characterIDs {
		if c, ok := r.costumes[id]; ok {
			costumes[id] = &c
		}
	}
	return costumes, nil
}

// SaveActiveCostume stores active costume state in memory.
func (r *MemoryCostumeRepository) SaveActiveCostume(_ context.Context, costume ActiveCostume) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.costumes[costume.CharacterID] = costume
	return nil
}

// ClearActiveCostume deletes active costume rental state from memory.
func (r *MemoryCostumeRepository) ClearActiveCostume(_ context.Context, characterID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	delete(r.costumes, characterID)
	return nil
}

// ClearActiveCostumeWithClaim atomically deletes active costume rental state within the exclusive claim boundary.
func (r *MemoryCostumeRepository) ClearActiveCostumeWithClaim(ctx context.Context, characterID, claimCategory, claimToken string) (bool, error) {
	if r.claimExecutor == nil {
		// When claimExecutor is not configured, ownership cannot be verified atomically.
		// Refuse unsafe deletion to preserve successor state.
		return false, nil
	}

	return r.claimExecutor(ctx, claimCategory, characterID, claimToken, func() error {
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.costumes, characterID)
		return nil
	})
}

// RestoreActiveCostume restores previous only while applied is still stored
// (or absent when applied carries only CharacterID, undoing a reset).
func (r *MemoryCostumeRepository) RestoreActiveCostume(_ context.Context, applied ActiveCostume, previous *ActiveCostume) (bool, error) {
	if strings.TrimSpace(applied.CharacterID) == "" {
		return false, errors.New("character id cannot be empty")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	current, ok := r.costumes[applied.CharacterID]
	if applied == (ActiveCostume{CharacterID: applied.CharacterID}) {
		if ok {
			return false, nil
		}
	} else if !ok || current != applied {
		return false, nil
	}
	if previous == nil {
		delete(r.costumes, applied.CharacterID)
	} else {
		r.costumes[applied.CharacterID] = *previous
	}
	return true, nil
}
