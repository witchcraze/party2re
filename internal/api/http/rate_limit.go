package http

import (
	"context"
	"time"

	"github.com/witchcraze/party2re/internal/ratelimit"
)

// RateLimiter defines the rate limiting interface required by HTTP middleware.
type RateLimiter interface {
	Allow(ctx context.Context, key string, limit int64, window time.Duration) (ratelimit.Result, error)
}

// RateLimitConfig configures rate limiting thresholds and windows.
type RateLimitConfig struct {
	PublicLimit   int64
	PublicWindow  time.Duration
	GeneralLimit  int64
	GeneralWindow time.Duration
	IPLimit       int64
	IPWindow      time.Duration
}

// DefaultRateLimitConfig returns the limits every server uses. The general one
// leaves room for the browser's two requests per action, the command and the read
// when its wait ends, at a wait of one second. Without a wait no read follows, and
// this limit alone paces a player.
func DefaultRateLimitConfig() RateLimitConfig {
	return RateLimitConfig{
		PublicLimit:   10,
		PublicWindow:  time.Minute,
		GeneralLimit:  150,
		GeneralWindow: time.Minute,
		IPLimit:       750, // five players behind one address
		IPWindow:      time.Minute,
	}
}

// WithRateLimiter configures rate limiting for the Handler.
func WithRateLimiter(limiter RateLimiter, cfg ...RateLimitConfig) Option {
	return func(h *Handler) {
		h.limiter = limiter
		if len(cfg) > 0 {
			h.rateLimitCfg = cfg[0]
		} else {
			h.rateLimitCfg = DefaultRateLimitConfig()
		}
	}
}
