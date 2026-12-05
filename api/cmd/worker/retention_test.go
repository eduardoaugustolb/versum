package main

import (
	"context"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/eduardoaugustolb/versum/api/integration/testdb"
	"github.com/eduardoaugustolb/versum/api/internal/config"
)

func TestWorkerRunsRetentionOnStartup(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()

	// Point run at the test schema and keep local .env values out of the test.
	dbURL, err := url.Parse(os.Getenv(config.DefaultDatabaseURLKey))
	if err != nil || dbURL.Host == "" {
		t.Fatal("this test requires DATABASE_URL in postgres:// URL format")
	}
	query := dbURL.Query()
	query.Set("search_path", pool.Config().ConnConfig.RuntimeParams["search_path"])
	dbURL.RawQuery = query.Encode()
	t.Chdir(t.TempDir())
	t.Setenv(config.DefaultDatabaseURLKey, dbURL.String())
	t.Setenv(config.DefaultRedisURLKey, "redis://127.0.0.1:6379")
	t.Setenv(config.DefaultEncryptionSecretKey, "0123456789abcdef0123456789abcdef")
	t.Setenv(config.DefaultEncryptionSecretVersion, "1")
	t.Setenv(config.DefaultLookupSecretKey, "test-lookup-key-for-worker")
	t.Setenv(config.DefaultLookupSecretVersion, "1")
	t.Setenv(config.DefaultPreviousEncryptionKeys, "")
	t.Setenv(config.DefaultPreviousLookupKeys, "")
	t.Setenv(config.DefaultRateLimitHMACKey, "")
	t.Setenv("ENVIRONMENT", "development")
	for _, name := range []string{"PORT", "ALLOWED_ORIGINS", "TRUSTED_PROXIES", "SESSION_COOKIE_SECURE", "SESSION_TTL"} {
		t.Setenv(name, "")
	}
	t.Setenv("RESEND_API_KEY", "unused-test-key")
	t.Setenv("EMAIL_FROM", "test@example.com")
	t.Setenv("MAGIC_LINK_ACCESS_URL", "https://example.com/access/confirm")
	t.Setenv("EMAIL_CHANGE_CONFIRM_URL", "https://example.com/email-change/confirm")

	_, err = pool.Exec(ctx, `
		INSERT INTO users (id, email_ciphertext, email_lookup_hmac,
			email_encryption_key_version, email_lookup_key_version, created_at)
		VALUES ('abandoned', 'placeholder', 'old-hmac', 1, 1, now() - interval '2 days'),
		       ('recent', 'placeholder', 'recent-hmac', 1, 1, now());

		INSERT INTO outbox_events (id, event_type, payload_ciphertext, payload_key_version,
			created_at, available_at, processed_at)
		VALUES ('old-delivery', 'test.event', '', 1,
		            now() - interval '9 days', now() - interval '9 days', now() - interval '8 days'),
		       ('stale-pending', 'test.event', 'placeholder', 1,
		            now() - interval '2 days', now() + interval '1 day', NULL),
		       ('recent-pending', 'test.event', 'placeholder', 1,
		            now(), now() + interval '1 day', NULL);
	`)
	if err != nil {
		t.Fatal(err)
	}
	// Pending fixtures are unavailable for delivery, so only retention can change them.
	workerCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	var workerErr error
	go func() {
		defer close(done)
		workerErr = run(workerCtx)
	}()
	defer func() {
		stop()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("worker did not stop after cancellation")
		}
	}()

	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()

	var abandoned, recent, oldDelivery, scrubbed, recentPending bool
	for {
		err := pool.QueryRow(checkCtx, `
			SELECT EXISTS (SELECT 1 FROM users WHERE id = 'abandoned'),
			       EXISTS (SELECT 1 FROM users WHERE id = 'recent'),
			       EXISTS (SELECT 1 FROM outbox_events WHERE id = 'old-delivery'),
			       EXISTS (SELECT 1 FROM outbox_events WHERE id = 'stale-pending'
			           AND failed_at IS NOT NULL AND octet_length(payload_ciphertext) = 0),
			       EXISTS (SELECT 1 FROM outbox_events WHERE id = 'recent-pending'
			           AND failed_at IS NULL AND octet_length(payload_ciphertext) > 0)
		`).Scan(&abandoned, &recent, &oldDelivery, &scrubbed, &recentPending)
		if err != nil && checkCtx.Err() == nil {
			t.Fatal(err)
		}
		if err == nil && (!recent || !recentPending) {
			t.Fatalf("retention changed recent records: user=%t pending event=%t", recent, recentPending)
		}
		if err == nil && !abandoned && !oldDelivery && scrubbed {
			return
		}
		select {
		case <-done:
			t.Fatalf("worker exited before completing retention: %v", workerErr)
		case <-checkCtx.Done():
			t.Fatalf("worker did not complete startup retention: abandoned user exists=%t, old delivery exists=%t, stale event scrubbed=%t", abandoned, oldDelivery, scrubbed)
		case <-ticker.C:
		}
	}
}
