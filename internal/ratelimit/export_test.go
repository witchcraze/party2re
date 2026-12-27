package ratelimit

// WithKeyPrefix overrides the default key prefix in Valkey for tests.
func WithKeyPrefix(prefix string) ValkeyOption {
	return func(v *ValkeyLimiter) {
		v.keyPrefix = prefix
	}
}
