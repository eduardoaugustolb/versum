package cache_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	cacheadapter "github.com/eduardoaugustolb/versum/api/internal/cache/redis"
	limiteradapter "github.com/eduardoaugustolb/versum/api/internal/identityaccess/adapters/cache"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
	"github.com/redis/go-redis/v9"
)

func TestEmailLimiterQuotaIsolationExpiryAndConcurrency(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	limiter, err := limiteradapter.NewEmailRequestLimiter(
		cacheadapter.NewRedisCache(client),
		limiteradapter.RateLimitHMACKey{Version: 1, Secret: []byte("rate-limit-hmac-secret-key-v1")},
	)
	if err != nil {
		t.Fatal(err)
	}
	email, err := domain.ParseEmail("person@example.com")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan bool, 32)
	for range 32 {
		wg.Go(func() {
			allowed, err := limiter.Allow(t.Context(), email)
			if err != nil {
				t.Error(err)
			}
			results <- allowed
		})
	}
	wg.Wait()
	close(results)
	allowed := 0
	for result := range results {
		if result {
			allowed++
		}
	}
	if allowed != 10 {
		t.Fatalf("allowed %d requests, want 10", allowed)
	}
	unsalted := sha256.Sum256([]byte(email.String()))
	unsaltedHex := hex.EncodeToString(unsalted[:])
	for _, key := range server.Keys() {
		if len(key) == 0 || strings.Contains(key, email.String()) || strings.Contains(key, unsaltedHex) {
			t.Fatalf("email or unsalted sha256 exposed in key %q", key)
		}
		if !strings.HasPrefix(key, "identityaccess:magic-link:email:v1:") {
			t.Fatalf("unexpected rate limit key namespace %q", key)
		}
	}
	other, _ := domain.ParseEmail("other@example.com")
	if ok, err := limiter.Allow(t.Context(), other); !ok || err != nil {
		t.Fatalf("independent quota: %v %v", ok, err)
	}
	server.FastForward(time.Minute)
	if ok, err := limiter.Allow(t.Context(), email); !ok || err != nil {
		t.Fatalf("expired quota: %v %v", ok, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if ok, err := limiter.Allow(ctx, email); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v %v", ok, err)
	}
	server.SetError("ERR unavailable")
	if ok, err := limiter.Allow(t.Context(), email); ok || err == nil {
		t.Fatalf("cache error granted quota: %v %v", ok, err)
	}
}

func TestEmailLimiterKeyRotationPreservesActiveQuota(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	store := cacheadapter.NewRedisCache(client)

	keyV1 := limiteradapter.RateLimitHMACKey{Version: 1, Secret: []byte("rate-limit-hmac-secret-key-v1")}
	keyV2 := limiteradapter.RateLimitHMACKey{Version: 2, Secret: []byte("rate-limit-hmac-secret-key-v2")}

	email, _ := domain.ParseEmail("rotating@example.com")
	oldLimiter, err := limiteradapter.NewEmailRequestLimiter(store, keyV1)
	if err != nil {
		t.Fatal(err)
	}
	for range 7 {
		ok, err := oldLimiter.Allow(t.Context(), email)
		if !ok || err != nil {
			t.Fatalf("v1 allow failed: %v %v", ok, err)
		}
	}

	rotatedLimiter, err := limiteradapter.NewEmailRequestLimiter(store, keyV2, keyV1)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		ok, err := rotatedLimiter.Allow(t.Context(), email)
		if !ok || err != nil {
			t.Fatalf("v2 allow within shared quota failed: %v %v", ok, err)
		}
	}
	ok, err := rotatedLimiter.Allow(t.Context(), email)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("key rotation must not reset active quota mid-window")
	}
}
