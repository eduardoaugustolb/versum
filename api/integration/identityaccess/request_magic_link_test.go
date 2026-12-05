package identityaccess_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/eduardoaugustolb/versum/api/internal/clock"
	"github.com/eduardoaugustolb/versum/api/internal/config"
	"github.com/eduardoaugustolb/versum/api/internal/cryptography/keyring"
	"github.com/eduardoaugustolb/versum/api/internal/id"
	identitycrypto "github.com/eduardoaugustolb/versum/api/internal/identityaccess/adapters/cryptography"
	identitypg "github.com/eduardoaugustolb/versum/api/internal/identityaccess/adapters/postgres"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/commands"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/events"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/policy"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
	outboxcrypto "github.com/eduardoaugustolb/versum/api/internal/outboxevent/adapters/cryptography"
	outboxports "github.com/eduardoaugustolb/versum/api/internal/outboxevent/application"
)

type allowEmailRequests struct{}

func (allowEmailRequests) Allow(context.Context, domain.Email) (bool, error) { return true, nil }

func TestRequestMagicLinkCommitsProvisionalUserTokenAndInvalidatesPrevious(t *testing.T) {
	for _, rejectEvent := range []bool{false, true} {
		name := "commit"
		if rejectEvent {
			name = "rollback"
		}
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			db, _, err := setupPostgresDBExecutor(ctx, t)
			if err != nil {
				t.Fatal(err)
			}
			createTestTermsVersion(ctx, t, db, "terms-v1", "v1", true)
			createTestTermsVersion(ctx, t, db, "terms-inactive", "v0", false)

			keys := keyring.NewKeyRingStatic(config.Config{EncryptionKeyVersion: 1, EncryptionKey: bytes.Repeat([]byte{1}, 32), LookupKeyVersion: 1, LookupKey: bytes.Repeat([]byte{2}, 32)})
			emailProtector := identitycrypto.NewAESGCMEmailProtector(keys)
			payloadProtector := outboxcrypto.NewAESGCMPayloadProtector(keys)
			if rejectEvent {
				if err := db.Exec(ctx, "ALTER TABLE outbox_events ADD CONSTRAINT reject_event CHECK (event_type <> 'identityaccess.magic_link_requested')"); err != nil {
					t.Fatal(err)
				}
			}
			uc, err := commands.NewRequestMagicLink(identitypg.NewUnitOfWork(db, emailProtector, payloadProtector, id.UUIDGenerator{}), identitycrypto.RandomTokenGenerator{}, id.UUIDGenerator{}, clock.SystemClock{}, policy.DefaultMagicLinkPolicy, allowEmailRequests{})
			if err != nil {
				t.Fatal(err)
			}
			address, _ := domain.ParseEmail("integration@example.com")
			if err := uc.Execute(ctx, address, "missing-terms"); !errors.Is(err, application.ErrTermsVersionNotFound) {
				t.Fatalf("expected ErrTermsVersionNotFound, got %v", err)
			}
			if err := uc.Execute(ctx, address, "terms-inactive"); !errors.Is(err, application.ErrTermsVersionInactive) {
				t.Fatalf("expected ErrTermsVersionInactive, got %v", err)
			}
			err = uc.Execute(ctx, address, "terms-v1")
			if rejectEvent {
				if err == nil {
					t.Fatal("expected outbox failure")
				}
				for _, table := range []string{"users", "login_tokens", "outbox_events", "user_terms_acceptances"} {
					var count int
					if err := db.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&count); err != nil || count != 0 {
						t.Fatalf("partial write in %s: %d %v", table, count, err)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			// Reissuing must reuse the provisional user and invalidate the previous pending token.
			if err := uc.Execute(ctx, address, "terms-v1"); err != nil {
				t.Fatal(err)
			}
			var users, unconfirmedUsers, tokens, activeTokens, invalidatedTokens, eventsCount, acceptances int
			if err := db.QueryRow(ctx, `
				SELECT
					(SELECT count(*) FROM users),
					(SELECT count(*) FROM users WHERE confirmed_at IS NULL),
					(SELECT count(*) FROM login_tokens),
					(SELECT count(*) FROM login_tokens WHERE consumed_at IS NULL AND invalidated_at IS NULL),
					(SELECT count(*) FROM login_tokens WHERE invalidated_at IS NOT NULL),
					(SELECT count(*) FROM outbox_events),
					(SELECT count(*) FROM user_terms_acceptances)
			`).Scan(&users, &unconfirmedUsers, &tokens, &activeTokens, &invalidatedTokens, &eventsCount, &acceptances); err != nil {
				t.Fatal(err)
			}
			if users != 1 || unconfirmedUsers != 1 || tokens != 2 || activeTokens != 1 || invalidatedTokens != 1 || eventsCount != 2 || acceptances != 0 {
				t.Fatalf("unexpected counts: users=%d unconfirmed=%d tokens=%d active=%d invalidated=%d events=%d acceptances=%d", users, unconfirmedUsers, tokens, activeTokens, invalidatedTokens, eventsCount, acceptances)
			}
			var protected outboxports.ProtectedPayload
			if err := db.QueryRow(ctx, "SELECT payload_ciphertext,payload_key_version FROM outbox_events ORDER BY created_at DESC, id DESC LIMIT 1").Scan(&protected.Ciphertext, &protected.KeyVersion); err != nil {
				t.Fatal(err)
			}
			raw, err := payloadProtector.Unprotect(ctx, protected)
			if err != nil {
				t.Fatal(err)
			}
			var payload events.MagicLinkRequestedPayload
			if err := json.Unmarshal(raw, &payload); err != nil {
				t.Fatal(err)
			}
			var digest, emailCipher []byte
			if err := db.QueryRow(ctx, "SELECT t.token_hash,u.email_ciphertext FROM login_tokens t JOIN users u ON u.id=t.user_id WHERE t.id=$1", payload.LoginTokenID).Scan(&digest, &emailCipher); err != nil {
				t.Fatal(err)
			}
			want := sha256.Sum256([]byte(payload.Token))
			if !bytes.Equal(digest, want[:]) || payload.Token == "" {
				t.Fatal("token digest mismatch")
			}
			if bytes.Contains(protected.Ciphertext, []byte(payload.Token)) || bytes.Contains(emailCipher, []byte(address.String())) {
				t.Fatal("plaintext persisted")
			}
		})
	}
}

func TestRequestMagicLinkConcurrentRequestsForNewEmail(t *testing.T) {
	ctx := t.Context()
	db, _, err := setupPostgresDBExecutor(ctx, t)
	if err != nil {
		t.Fatal(err)
	}
	createTestTermsVersion(ctx, t, db, "terms-v1", "v1", true)
	keys := keyring.NewKeyRingStatic(config.Config{EncryptionKeyVersion: 1, EncryptionKey: bytes.Repeat([]byte{1}, 32), LookupKeyVersion: 1, LookupKey: bytes.Repeat([]byte{2}, 32)})
	emailProtector := identitycrypto.NewAESGCMEmailProtector(keys)
	payloadProtector := outboxcrypto.NewAESGCMPayloadProtector(keys)
	uc, err := commands.NewRequestMagicLink(identitypg.NewUnitOfWork(db, emailProtector, payloadProtector, id.UUIDGenerator{}), identitycrypto.RandomTokenGenerator{}, id.UUIDGenerator{}, clock.SystemClock{}, policy.DefaultMagicLinkPolicy, allowEmailRequests{})
	if err != nil {
		t.Fatal(err)
	}
	address, _ := domain.ParseEmail("concurrent-new@example.com")
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			<-start
			errs <- uc.Execute(ctx, address, "terms-v1")
		})
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent request failed: %v", err)
		}
	}

	var users, tokens, activeTokens, invalidatedTokens, eventsCount int
	if err := db.QueryRow(ctx, `
		SELECT
			(SELECT count(*) FROM users),
			(SELECT count(*) FROM login_tokens),
			(SELECT count(*) FROM login_tokens WHERE consumed_at IS NULL AND invalidated_at IS NULL),
			(SELECT count(*) FROM login_tokens WHERE invalidated_at IS NOT NULL),
			(SELECT count(*) FROM outbox_events)
	`).Scan(&users, &tokens, &activeTokens, &invalidatedTokens, &eventsCount); err != nil {
		t.Fatal(err)
	}
	if users != 1 || tokens != 2 || activeTokens != 1 || invalidatedTokens != 1 || eventsCount != 2 {
		t.Fatalf("unexpected concurrent state: users=%d tokens=%d active=%d invalidated=%d events=%d", users, tokens, activeTokens, invalidatedTokens, eventsCount)
	}
}
