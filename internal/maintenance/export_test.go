package maintenance

import "time"

// WithKey overrides the default Valkey key in tests.
func WithKey(key string) ValkeyOption {
	return func(r *ValkeyRepository) {
		if key != "" {
			r.key = key
		}
	}
}

// WithMemoryCacheTTL configures the in-memory cache TTL in tests.
func WithMemoryCacheTTL(ttl time.Duration) ValkeyOption {
	return func(r *ValkeyRepository) {
		r.ttl = ttl
	}
}

// WithValkeyCacheTTL configures the Valkey cache TTL in tests.
func WithValkeyCacheTTL(ttl time.Duration) ValkeyOption {
	return func(r *ValkeyRepository) {
		if ttl > 0 {
			r.valkeyTTL = ttl
		}
	}
}

// InvalidateMemoryCache clears the local in-memory cache in tests.
func (r *ValkeyRepository) InvalidateMemoryCache() {
	r.invalidateMemoryCache()
}
