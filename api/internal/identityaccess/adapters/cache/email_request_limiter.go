package cache

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	shared "github.com/eduardoaugustolb/versum/api/internal/cache"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

const (
	emailRateLimitWindow = time.Minute
	emailRateLimitMax    = 10
)

type RateLimitHMACKey struct {
	Version int
	Secret  []byte
}

type EmailRequestLimiter struct {
	store    shared.Cache
	current  RateLimitHMACKey
	previous []RateLimitHMACKey
}

var _ application.EmailRequestLimiter = (*EmailRequestLimiter)(nil)

var ErrInvalidRateLimitKey = errors.New("invalid email rate limit hmac key")

func NewEmailRequestLimiter(store shared.Cache, keys ...RateLimitHMACKey) (*EmailRequestLimiter, error) {
	if len(keys) == 0 {
		return nil, ErrInvalidRateLimitKey
	}
	for _, k := range keys {
		if k.Version <= 0 || len(k.Secret) < 16 {
			return nil, ErrInvalidRateLimitKey
		}
	}
	current := RateLimitHMACKey{Version: keys[0].Version, Secret: append([]byte(nil), keys[0].Secret...)}
	var previous []RateLimitHMACKey
	for _, k := range keys[1:] {
		if k.Version == current.Version {
			continue
		}
		previous = append(previous, RateLimitHMACKey{Version: k.Version, Secret: append([]byte(nil), k.Secret...)})
	}
	return &EmailRequestLimiter{
		store:    store,
		current:  current,
		previous: previous,
	}, nil
}

func (l *EmailRequestLimiter) Allow(ctx context.Context, email domain.Email) (bool, error) {
	if l == nil || len(l.current.Secret) < 16 {
		return false, ErrInvalidRateLimitKey
	}
	currentKey := emailRateLimitCacheKey(l.current, email)
	currentCount, err := shared.IncrementWithinWindow(ctx, l.store, currentKey, emailRateLimitWindow)
	if err != nil {
		return false, err
	}
	total := currentCount
	for _, prev := range l.previous {
		prevKey := emailRateLimitCacheKey(prev, email)
		raw, err := l.store.Get(ctx, prevKey)
		if err != nil {
			if errors.Is(err, shared.ErrCacheMiss) {
				continue
			}
			return false, fmt.Errorf("reading previous rate limit key: %w", err)
		}
		if len(raw) == 0 {
			continue
		}
		prevCount, err := strconv.Atoi(string(raw))
		if err != nil {
			return false, fmt.Errorf("parsing previous rate limit count: %w", err)
		}
		total += prevCount
	}
	return total <= emailRateLimitMax, nil
}

func emailRateLimitCacheKey(key RateLimitHMACKey, email domain.Email) string {
	mac := hmac.New(sha256.New, key.Secret)
	_, _ = mac.Write([]byte(email.String()))
	return fmt.Sprintf("identityaccess:magic-link:email:v%d:%s", key.Version, hex.EncodeToString(mac.Sum(nil)))
}
