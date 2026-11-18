package identityaccess_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"testing"

	"github.com/eduardoaugustolb/versum/api/internal/clock"
	"github.com/eduardoaugustolb/versum/api/internal/config"
	"github.com/eduardoaugustolb/versum/api/internal/cryptography/keyring"
	"github.com/eduardoaugustolb/versum/api/internal/id"
	identitycrypto "github.com/eduardoaugustolb/versum/api/internal/identityaccess/adapters/cryptography"
	identitypg "github.com/eduardoaugustolb/versum/api/internal/identityaccess/adapters/postgres"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/commands"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/events"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/policy"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
	outboxcrypto "github.com/eduardoaugustolb/versum/api/internal/outboxevent/adapters/cryptography"
	outboxports "github.com/eduardoaugustolb/versum/api/internal/outboxevent/application"
)

type allowEmailRequests struct{}

func (allowEmailRequests) Allow(context.Context, domain.Email) (bool, error) { return true, nil }

func TestRequestMagicLinkCommitsEncryptedUserTokenAndEventAtomically(t *testing.T) {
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
			err = uc.Execute(ctx, address)
			if rejectEvent {
				if err == nil {
					t.Fatal("expected outbox failure")
				}
				for _, table := range []string{"users", "login_tokens", "outbox_events"} {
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
			// Reissuing must reuse the user and issue independent tokens/events.
			if err := uc.Execute(ctx, address); err != nil {
				t.Fatal(err)
			}
			var users, tokens, eventsCount int
			if err := db.QueryRow(ctx, "SELECT (SELECT count(*) FROM users), (SELECT count(*) FROM login_tokens), (SELECT count(*) FROM outbox_events)").Scan(&users, &tokens, &eventsCount); err != nil {
				t.Fatal(err)
			}
			if users != 1 || tokens != 2 || eventsCount != 2 {
				t.Fatalf("unexpected counts: %d %d %d", users, tokens, eventsCount)
			}
			var protected outboxports.ProtectedPayload
			if err := db.QueryRow(ctx, "SELECT payload_ciphertext,payload_key_version FROM outbox_events ORDER BY id LIMIT 1").Scan(&protected.Ciphertext, &protected.KeyVersion); err != nil {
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
