package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/cache"
)

type rateLimit struct {
	generateID func(r *http.Request) string
	window     time.Duration
	limit      int
	cache      cache.Cache
	canSkip    bool
	ipResolver ClientIPResolver
}

func NewRateLimit(generateID func(r *http.Request) string, window time.Duration, limit int, cache cache.Cache, canSkip bool, trustedProxies ...netip.Prefix) *rateLimit {
	if cache == nil {
		slog.Warn("rate limit cache not configured, limited requests will fail unless canSkip is set")
	}
	return &rateLimit{
		generateID: generateID,
		window:     window,
		limit:      limit,
		cache:      cache,
		canSkip:    canSkip,
		ipResolver: NewClientIPResolver(trustedProxies),
	}
}

func (r *rateLimit) Allow(ctx context.Context, key string) (bool, error) {
	return cache.AllowWithinWindow(ctx, r.cache, key, r.window, r.limit)
}

func (r *rateLimit) Execute(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		key := r.generateID(req) + ":ratelimit:" + r.ipResolver.Resolve(req)
		allowed, err := r.Allow(req.Context(), key)
		if err != nil && r.canSkip {
			handler.ServeHTTP(w, req)
			return
		}

		if err != nil {
			slog.ErrorContext(req.Context(), "rate limit check failed", "code", "rate_limit_unavailable")
			http.Error(w, "service unavailable", http.StatusServiceUnavailable)
			return
		}

		if !allowed {
			http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
			return
		}
		handler.ServeHTTP(w, req)
	})
}
