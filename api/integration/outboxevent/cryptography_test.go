package outboxevent_test

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/config"
	"github.com/eduardoaugustolb/versum/api/internal/cryptography/keyring"
	"github.com/eduardoaugustolb/versum/api/internal/id"
	cryptoadapter "github.com/eduardoaugustolb/versum/api/internal/outboxevent/adapters/cryptography"
	outboxpg "github.com/eduardoaugustolb/versum/api/internal/outboxevent/adapters/postgres"
	ports "github.com/eduardoaugustolb/versum/api/internal/outboxevent/application"
	"github.com/eduardoaugustolb/versum/api/internal/outboxevent/domain"
)

func TestEncryptedDeliveryRecoversAfterHistoricalKeyRestored(t *testing.T) {
	_, db, _ := setupOutboxRepository(t.Context(), t)
	ctx := t.Context()
	key1, key2 := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32)
	old := cryptoadapter.NewAESGCMPayloadProtector(keyring.NewKeyRingStatic(config.Config{EncryptionKeyVersion: 1, EncryptionKey: key1}))
	publisher := outboxpg.NewOutboxRepository(outboxpg.NewDAO(db), old)
	event, err := domain.NewEvent("encrypted-event", "test.event", "", []byte("sensitive-token"))
	if err != nil {
		t.Fatal(err)
	}
	if err := publisher.Publish(ctx, event); err != nil {
		t.Fatal(err)
	}
	var ciphertext []byte
	if err := db.QueryRow(ctx, "SELECT payload_ciphertext FROM outbox_events WHERE id=$1", event.ID()).Scan(&ciphertext); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ciphertext, event.Payload()) {
		t.Fatal("plaintext persisted")
	}
	missingKey := cryptoadapter.NewAESGCMPayloadProtector(keyring.NewKeyRingStatic(config.Config{EncryptionKeyVersion: 2, EncryptionKey: key2}))
	delivery := outboxpg.NewEventDeliveryRepository(outboxpg.NewDAO(db), missingKey, id.UUIDGenerator{})
	now := time.Now().UTC().Add(time.Second)
	if _, err := delivery.Claim(ctx, now, now.Add(time.Minute)); err == nil {
		t.Fatal("missing key accepted")
	}
	var retained []byte
	if err := db.QueryRow(ctx, "SELECT payload_ciphertext FROM outbox_events WHERE id=$1", event.ID()).Scan(&retained); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(retained, ciphertext) {
		t.Fatal("decrypt failure destroyed ciphertext")
	}
	restored := cryptoadapter.NewAESGCMPayloadProtector(keyring.NewKeyRingStatic(config.Config{EncryptionKeyVersion: 2, EncryptionKey: key2, EncryptionKeys: map[int][]byte{1: key1}}))
	delivery = outboxpg.NewEventDeliveryRepository(outboxpg.NewDAO(db), restored, id.UUIDGenerator{})
	if _, err := delivery.Claim(ctx, now, now.Add(time.Minute)); !errors.Is(err, ports.ErrNoEventAvailable) {
		t.Fatalf("lease lost after decryption error: %v", err)
	}
	claim, err := delivery.Claim(ctx, now.Add(time.Minute), now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(claim.Event.Payload(), event.Payload()) || claim.Attempt != 2 {
		t.Fatalf("incorrect recovered claim: %+v", claim)
	}
	if err := delivery.Complete(ctx, claim.Event.ID(), claim.LeaseToken, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
}

func TestDeliveryRejectsExpiredAndIncorrectLeasesForEveryMutation(t *testing.T) {
	for _, action := range []string{"complete", "retry", "fail"} {
		t.Run(action, func(t *testing.T) {
			publisher, db, _ := setupOutboxRepository(t.Context(), t)
			delivery := outboxpg.NewEventDeliveryRepository(outboxpg.NewDAO(db), testPayloadProtector{}, id.UUIDGenerator{})
			event, _ := domain.NewEvent("lease-event", "test.event", "", []byte("payload"))
			if err := publisher.Publish(t.Context(), event); err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC().Add(time.Second)
			claim, err := delivery.Claim(t.Context(), now, now.Add(time.Minute))
			if err != nil {
				t.Fatal(err)
			}
			mutate := func(lease string, at time.Time) error {
				switch action {
				case "complete":
					return delivery.Complete(t.Context(), event.ID(), lease, at)
				case "retry":
					return delivery.Retry(t.Context(), event.ID(), lease, at, at.Add(time.Minute))
				default:
					return delivery.Fail(t.Context(), event.ID(), lease, at)
				}
			}
			if err := mutate("wrong", now); !errors.Is(err, ports.ErrEventLeaseLost) {
				t.Fatalf("wrong lease: %v", err)
			}
			if err := mutate(claim.LeaseToken, now.Add(time.Minute)); !errors.Is(err, ports.ErrEventLeaseLost) {
				t.Fatalf("expired lease: %v", err)
			}
			recovered, err := delivery.Claim(t.Context(), now.Add(time.Minute), now.Add(2*time.Minute))
			if err != nil {
				t.Fatal(err)
			}
			if recovered.Attempt != 2 || string(recovered.Event.Payload()) != "payload" {
				t.Fatal("rejected mutations changed event")
			}
		})
	}
}
