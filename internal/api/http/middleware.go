package http

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"

	"github.com/witchcraze/party2re/internal/ratelimit"
)

func (h *Handler) extractClientIP(r *http.Request) string {
	return ExtractClientIP(r, h.trustedProxies...)
}

func (h *Handler) setRateLimitHeaders(w http.ResponseWriter, res ratelimit.Result) {
	w.Header().Set("X-RateLimit-Limit", strconv.FormatInt(res.Limit, 10))
	w.Header().Set("X-RateLimit-Remaining", strconv.FormatInt(res.Remaining, 10))
	w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(int64(res.ResetAfter.Seconds()), 10))
}

func (h *Handler) writeRateLimitExceeded(w http.ResponseWriter, res ratelimit.Result) {
	retrySec := int64(res.ResetAfter.Seconds())
	if retrySec < 1 {
		retrySec = 1
	}
	w.Header().Set("Retry-After", strconv.FormatInt(retrySec, 10))
	writeAppError(w, http.StatusTooManyRequests, "RATE_LIMIT_EXCEEDED", "Rate limit exceeded.")
}

// rejectUnlimited fails a request whose quota could not be checked, except for system paths.
func (h *Handler) rejectUnlimited(w http.ResponseWriter, r *http.Request, next http.Handler, err error) {
	if isSystemPath(r.URL.Path) {
		next.ServeHTTP(w, r)
		return
	}
	writeServerError(w, http.StatusInternalServerError, err)
}

// rateLimitMiddleware applies rate limiting to incoming HTTP requests. A limiter error fails the request.
func (h *Handler) rateLimitMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// One screen shows more images than the general limit allows in a minute, and serving one
		// costs less than counting it.
		if (r.Method == http.MethodGet || r.Method == http.MethodHead) && strings.HasPrefix(r.URL.Path, assetImagePath) {
			next.ServeHTTP(w, r)
			return
		}

		ip := h.extractClientIP(r)

		// Public registration/login endpoints: strictly keyed by client IP
		if r.Method == http.MethodPost && (r.URL.Path == "/players" || r.URL.Path == "/sessions") {
			limit := h.rateLimitCfg.PublicLimit
			window := h.rateLimitCfg.PublicWindow
			if limit <= 0 || window <= 0 {
				next.ServeHTTP(w, r)
				return
			}

			key := "http:public:" + ip + ":" + r.URL.Path
			res, err := h.limiter.Allow(r.Context(), key, limit, window)
			if err != nil {
				h.rejectUnlimited(w, r, next, err)
				return
			}

			h.setRateLimitHeaders(w, res)
			if !res.Allowed {
				h.writeRateLimitExceeded(w, res)
				return
			}

			next.ServeHTTP(w, r)
			return
		}

		// General endpoints:
		// 1. Check aggregate client IP rate limit (flood-protection against unauthenticated or rotating token flooding).
		ipLimit := h.rateLimitCfg.IPLimit
		ipWindow := h.rateLimitCfg.IPWindow
		if ipLimit <= 0 && h.rateLimitCfg.GeneralLimit > 0 {
			ipLimit = h.rateLimitCfg.GeneralLimit * 5
		}
		if ipWindow <= 0 {
			ipWindow = h.rateLimitCfg.GeneralWindow
		}

		var ipRes ratelimit.Result
		var hasIPRes bool
		if ipLimit > 0 && ipWindow > 0 {
			res, ipErr := h.limiter.Allow(r.Context(), "http:ip:"+ip, ipLimit, ipWindow)
			if ipErr != nil {
				h.rejectUnlimited(w, r, next, ipErr)
				return
			}
			if !res.Allowed {
				h.setRateLimitHeaders(w, res)
				h.writeRateLimitExceeded(w, res)
				return
			}
			ipRes = res
			hasIPRes = true
		}

		// 2. Check token-based limit if Bearer token present, or general IP limit if unauthenticated
		tokenLimit := h.rateLimitCfg.GeneralLimit
		tokenWindow := h.rateLimitCfg.GeneralWindow
		if tokenLimit <= 0 || tokenWindow <= 0 {
			if hasIPRes {
				h.setRateLimitHeaders(w, ipRes)
			}
			next.ServeHTTP(w, r)
			return
		}

		targetKey := "http:general:" + ip
		if token := sessionIDFromRequest(r); token != "" {
			sum := sha256.Sum256([]byte(token))
			targetKey = "http:auth:" + hex.EncodeToString(sum[:])
		}

		targetRes, targetErr := h.limiter.Allow(r.Context(), targetKey, tokenLimit, tokenWindow)
		if targetErr != nil {
			h.rejectUnlimited(w, r, next, targetErr)
			return
		}

		if !targetRes.Allowed {
			h.setRateLimitHeaders(w, targetRes)
			h.writeRateLimitExceeded(w, targetRes)
			return
		}

		effectiveRes := targetRes
		if hasIPRes {
			if ipRes.Remaining < targetRes.Remaining {
				effectiveRes = ipRes
			} else if ipRes.Remaining == targetRes.Remaining && ipRes.ResetAfter > targetRes.ResetAfter {
				effectiveRes = ipRes
			}
		}

		h.setRateLimitHeaders(w, effectiveRes)
		next.ServeHTTP(w, r)
	})
}

// corsMiddleware handles CORS headers and preflight OPTIONS requests based on allowed origins.
func (h *Handler) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin == "" || origin == "*" {
			next.ServeHTTP(w, r)
			return
		}

		if _, allowed := h.allowedOrigins[origin]; allowed {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Expose-Headers", "Retry-After, X-RateLimit-Limit, X-RateLimit-Remaining, X-RateLimit-Reset")

			if r.Method == http.MethodOptions {
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Admin-Key")
				w.Header().Set("Access-Control-Max-Age", "86400")
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

// securityHeadersMiddleware injects standard security response headers on every response.
func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
		next.ServeHTTP(w, r)
	})
}

// WithAllowedOrigins configures the whitelist of allowed CORS origins.
// Any wildcard ("*") or empty entries are ignored/discarded.
func WithAllowedOrigins(origins ...string) Option {
	return func(h *Handler) {
		h.setAllowedOrigins(origins)
	}
}

// ParseCORSOrigins splits a comma-separated origins string, trimming whitespace and ignoring "*" and empty entries.
func ParseCORSOrigins(s string) []string {
	var origins []string
	for _, part := range strings.Split(s, ",") {
		origin := strings.TrimSpace(part)
		if origin != "" && origin != "*" {
			origins = append(origins, origin)
		}
	}
	return origins
}

func (h *Handler) setAllowedOrigins(origins []string) {
	if h.allowedOrigins == nil {
		h.allowedOrigins = make(map[string]struct{})
	}
	for _, o := range origins {
		trimmed := strings.TrimSpace(o)
		if trimmed != "" && trimmed != "*" {
			h.allowedOrigins[trimmed] = struct{}{}
		}
	}
}
