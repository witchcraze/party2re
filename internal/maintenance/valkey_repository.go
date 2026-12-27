package maintenance

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/valkey-io/valkey-go"
)

const (
	// DefaultMaintenanceKey is the default Valkey key storing the global maintenance status.
	DefaultMaintenanceKey = "party2:maintenance:status"

	// DefaultMemoryCacheTTL is the duration for in-memory caching to eliminate socket round-trips.
	DefaultMemoryCacheTTL = 1 * time.Second

	// DefaultValkeyCacheTTL bounds how long a cached Valkey entry lives before re-reading the store.
	DefaultValkeyCacheTTL = 30 * time.Second

	defaultValkeyCleanupTimeout = 2 * time.Second
)

// ValkeyOption defines configuration options for ValkeyRepository.
type ValkeyOption func(*ValkeyRepository)

// ValkeyRepository caches the status of an authoritative store (MariaDB) in Valkey with a bounded TTL
// and briefly in memory. Both stores are required: an error from either is returned.
type ValkeyRepository struct {
	client    valkey.Client
	store     Repository
	key       string
	ttl       time.Duration
	valkeyTTL time.Duration

	mu        sync.RWMutex
	cached    Status
	cachedAt  time.Time
	hasCached bool
}

// NewValkeyRepository constructs a new ValkeyRepository in front of store. It panics if either is nil.
func NewValkeyRepository(client valkey.Client, store Repository, opts ...ValkeyOption) *ValkeyRepository {
	if client == nil || store == nil {
		panic("maintenance: Valkey client and store are required")
	}
	r := &ValkeyRepository{
		client:    client,
		store:     store,
		key:       DefaultMaintenanceKey,
		ttl:       DefaultMemoryCacheTTL,
		valkeyTTL: DefaultValkeyCacheTTL,
	}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

// GetStatus returns the maintenance status from memory, Valkey, or the store when Valkey holds no usable entry.
func (r *ValkeyRepository) GetStatus(ctx context.Context) (Status, error) {
	r.mu.RLock()
	st, fresh := r.cached, r.hasCached && time.Since(r.cachedAt) < r.ttl
	r.mu.RUnlock()
	if fresh {
		return st, nil
	}

	val, err := r.client.Do(ctx, r.client.B().Get().Key(r.key).Build()).ToString()
	if err != nil && !valkey.IsValkeyNil(err) {
		return Status{}, fmt.Errorf("read cached maintenance status: %w", err)
	}
	if err == nil {
		var cached Status
		if json.Unmarshal([]byte(val), &cached) == nil {
			r.setMemoryCache(cached)
			return cached, nil
		}
	}

	st, err = r.store.GetStatus(ctx)
	if err != nil {
		return Status{}, fmt.Errorf("read maintenance status: %w", err)
	}
	data, err := json.Marshal(st)
	if err != nil {
		return Status{}, err
	}
	// Backfill only when absent so a slow reader cannot overwrite a concurrent SetStatus.
	setCmd := r.client.B().Set().Key(r.key).Value(string(data)).Nx().Px(r.valkeyTTL).Build()
	if err := r.client.Do(ctx, setCmd).Error(); err != nil && !valkey.IsValkeyNil(err) {
		return Status{}, fmt.Errorf("cache maintenance status: %w", err)
	}
	r.setMemoryCache(st)
	return st, nil
}

// SetStatus updates the maintenance status in the store, Valkey, and memory.
func (r *ValkeyRepository) SetStatus(ctx context.Context, status Status) error {
	if err := r.store.SetStatus(ctx, status); err != nil {
		return err
	}
	data, err := json.Marshal(status)
	if err != nil {
		return err
	}
	cmd := r.client.B().Set().Key(r.key).Value(string(data)).Px(r.valkeyTTL).Build()
	if err := r.client.Do(ctx, cmd).Error(); err != nil {
		delCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultValkeyCleanupTimeout)
		defer cancel()
		_ = r.client.Do(delCtx, r.client.B().Del().Key(r.key).Build()).Error() //lint:ignore error-swallow best-effort stale cache eviction before returning the SET error
		r.invalidateMemoryCache()
		return err
	}
	r.setMemoryCache(status)
	return nil
}

func (r *ValkeyRepository) invalidateMemoryCache() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hasCached = false
}

func (r *ValkeyRepository) setMemoryCache(st Status) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cached = st
	r.cachedAt = time.Now()
	r.hasCached = true
}
