package ratelimit

// WithKeyPrefix overrides the default key prefix in Valkey for tests.
func WithKeyPrefix(prefix string) ValkeyOption {
	return func(v *ValkeyLimiter) {
		v.keyPrefix = prefix
	}
}

// WithFailOpen specifies whether the limiter should allow requests when Valkey is down in tests.
func WithFailOpen(failOpen bool) ValkeyOption {
	return func(v *ValkeyLimiter) {
		v.failOpen = failOpen
	}
}
