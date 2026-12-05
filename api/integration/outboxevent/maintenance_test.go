package outboxevent_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/eduardoaugustolb/versum/api/integration/testdb"
	"github.com/eduardoaugustolb/versum/api/internal/config"
	"github.com/eduardoaugustolb/versum/api/internal/cryptography/keyring"
	"github.com/eduardoaugustolb/versum/api/internal/database/postgres"
	"github.com/eduardoaugustolb/versum/api/internal/id"
	outboxcrypto "github.com/eduardoaugustolb/versum/api/internal/outboxevent/adapters/cryptography"
	outboxpg "github.com/eduardoaugustolb/versum/api/internal/outboxevent/adapters/postgres"
	"github.com/eduardoaugustolb/versum/api/internal/outboxevent/application"
	"github.com/eduardoaugustolb/versum/api/internal/outboxevent/domain"
)

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

func TestOutboxScrubPurgeAndReencryptionWithOldKeyRemoval(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	db := postgres.NewPgxExecutor(pool)

	key1 := bytes.Repeat([]byte{1}, 32)
	key2 := bytes.Repeat([]byte{2}, 32)
	protV1 := outboxcrypto.NewAESGCMPayloadProtector(keyring.NewKeyRingStatic(config.Config{
		EncryptionKeyVersion: 1, EncryptionKey: key1, EncryptionKeys: map[int][]byte{1: key1},
	}))
	pub := outboxpg.NewOutboxRepository(outboxpg.NewDAO(db), protV1)

	now := time.Now().UTC().Truncate(time.Microsecond)
	oldCreated := now.Add(-48 * time.Hour)

	expiredEv, _ := domain.NewEvent("ev-expired", "test.event", "", []byte("secret-expired"))
	leasedEv, _ := domain.NewEvent("ev-leased", "test.event", "", []byte("secret-leased"))
	pendingEv, _ := domain.NewEvent("ev-pending", "test.event", "", []byte("secret-pending"))
	termEv, _ := domain.NewEvent("ev-terminal", "test.event", "", []byte("secret-term"))
	for _, ev := range []*domain.Event{expiredEv, leasedEv, pendingEv, termEv} {
		if err := pub.Publish(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Exec(ctx, "UPDATE outbox_events SET created_at = $2 WHERE id = $1", expiredEv.ID(), oldCreated); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(ctx, "UPDATE outbox_events SET created_at = $2, lease_token = 'active-lease', leased_until = $3 WHERE id = $1", leasedEv.ID(), oldCreated, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(ctx, "UPDATE outbox_events SET processed_at = $2, payload_ciphertext = ''::bytea WHERE id = $1", termEv.ID(), oldCreated); err != nil {
		t.Fatal(err)
	}

	// Re-encrypt pending unleased payload from v1 to v2 before scrubbing/purging.
	protV2WithPrev := outboxcrypto.NewAESGCMPayloadProtector(keyring.NewKeyRingStatic(config.Config{
		EncryptionKeyVersion: 2, EncryptionKey: key2, EncryptionKeys: map[int][]byte{2: key2, 1: key1},
	}))
	maintV2 := outboxpg.NewMaintenanceRepository(db, protV2WithPrev)

	scrubUC, err := application.NewPurgeAndScrubOutbox(maintV2, fixedClock{now: now}, application.OutboxRetentionPolicy{
		PendingMaxAge:     24 * time.Hour,
		TerminalRetention: 24 * time.Hour,
		BatchSize:         10,
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := scrubUC.Execute(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.ScrubbedExpired != 1 || res.PurgedTerminal != 1 {
		t.Fatalf("unexpected scrub/purge result (must respect active lease): %+v", res)
	}

	reencUC, err := application.NewReencryptOutboxPayloads(maintV2, 2, 10)
	if err != nil {
		t.Fatal(err)
	}
	if updated, err := reencUC.ExecuteBatch(ctx); err != nil || updated != 1 {
		t.Fatalf("expected 1 unleased pending event reencrypted, got %d, err=%v", updated, err)
	}

	// Remove key v1 and verify pendingEv still claims & decrypts under v2-only protector.
	protV2Only := outboxcrypto.NewAESGCMPayloadProtector(keyring.NewKeyRingStatic(config.Config{
		EncryptionKeyVersion: 2, EncryptionKey: key2, EncryptionKeys: map[int][]byte{2: key2},
	}))
	delivery := outboxpg.NewEventDeliveryRepository(outboxpg.NewDAO(db), protV2Only, id.UUIDGenerator{})
	claimNow := time.Now().UTC().Add(time.Second)
	claim, err := delivery.Claim(ctx, claimNow, claimNow.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if claim.Event.ID() != pendingEv.ID() || string(claim.Event.Payload()) != "secret-pending" {
		t.Fatalf("unexpected claimed event after key v1 removal: %+v", claim.Event)
	}
}
