package cryptography_test

import (
	"bytes"
	"testing"

	"github.com/eduardoaugustolb/versum/api/internal/config"
	"github.com/eduardoaugustolb/versum/api/internal/cryptography/keyring"
	adapter "github.com/eduardoaugustolb/versum/api/internal/outboxevent/adapters/cryptography"
	ports "github.com/eduardoaugustolb/versum/api/internal/outboxevent/application"
)

func TestPayloadProtectionRejectsTamperingAndUsesRandomNonces(t *testing.T) {
	protector := adapter.NewAESGCMPayloadProtector(keyring.NewKeyRingStatic(config.Config{EncryptionKeyVersion: 3, EncryptionKey: bytes.Repeat([]byte{7}, 32)}))
	raw := []byte("secret payload")
	first, err := protector.Protect(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	second, err := protector.Protect(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if first.KeyVersion != 3 || bytes.Equal(first.Ciphertext, second.Ciphertext) {
		t.Fatal("version or nonce invalid")
	}
	for _, protected := range []ports.ProtectedPayload{first, second} {
		got, err := protector.Unprotect(t.Context(), protected)
		if err != nil || !bytes.Equal(got, raw) {
			t.Fatalf("round trip: %q %v", got, err)
		}
	}
	tampered := append([]byte(nil), first.Ciphertext...)
	tampered[len(tampered)-1] ^= 1
	for name, protected := range map[string]ports.ProtectedPayload{
		"tampered":    {Ciphertext: tampered, KeyVersion: 3},
		"truncated":   {Ciphertext: first.Ciphertext[:2], KeyVersion: 3},
		"unknown key": {Ciphertext: first.Ciphertext, KeyVersion: 99},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := protector.Unprotect(t.Context(), protected); err == nil {
				t.Fatal("invalid payload accepted")
			}
		})
	}
}
