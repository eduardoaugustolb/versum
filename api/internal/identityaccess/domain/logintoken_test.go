package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

func TestNewLoginToken(t *testing.T) {
	now := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name           string
		id             string
		userID         string
		termsVersionID string
		expiresAt      time.Time
		wantErr        error
	}{
		{"valid", "token-1", "user-1", "terms-v1", now.Add(time.Hour), nil},
		{"missing id", "", "user-1", "terms-v1", now.Add(time.Hour), domain.ErrInvalidLoginTokenID},
		{"missing user", "token-1", "", "terms-v1", now.Add(time.Hour), domain.ErrInvalidLoginTokenUserID},
		{"missing terms version", "token-1", "user-1", "", now.Add(time.Hour), domain.ErrInvalidTermsVersionID},
		{"zero expiration", "token-1", "user-1", "terms-v1", time.Time{}, domain.ErrInvalidLoginTokenExpiresAt},
		{"expiration equal to now", "token-1", "user-1", "terms-v1", now, domain.ErrInvalidLoginTokenExpiresAt},
		{"expiration in the past", "token-1", "user-1", "terms-v1", now.Add(-time.Second), domain.ErrInvalidLoginTokenExpiresAt},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			token, err := domain.NewLoginToken(tt.id, tt.userID, tt.termsVersionID, tt.expiresAt, now)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("expected error %v, got %v", tt.wantErr, err)
			}
			if tt.wantErr == nil {
				if token == nil {
					t.Fatal("valid token was not created")
				}
				if token.TermsVersionID() != tt.termsVersionID {
					t.Fatalf("got terms version %q, want %q", token.TermsVersionID(), tt.termsVersionID)
				}
			}
		})
	}
}

func TestLoginTokenRehydrateOptionalTimestamps(t *testing.T) {
	expiresAt := time.Date(2026, time.January, 1, 13, 0, 0, 0, time.UTC)
	token, err := domain.RehydrateLoginToken("token-1", "user-1", "terms-v1", expiresAt, nil, nil)
	if err != nil {
		t.Fatalf("rehydration failed: %v", err)
	}
	if token.IsConsumed() || token.IsInvalidated() {
		t.Fatal("token with nil timestamps must be pending")
	}
	if _, ok := token.ConsumedAt(); ok {
		t.Fatal("token without consumed_at returned a timestamp")
	}
	if _, ok := token.InvalidatedAt(); ok {
		t.Fatal("token without invalidated_at returned a timestamp")
	}

	consumedAt := expiresAt.Add(-time.Minute)
	consumed, err := domain.RehydrateLoginToken("token-1", "user-1", "terms-v1", expiresAt, &consumedAt, nil)
	if err != nil {
		t.Fatalf("rehydration of consumed token failed: %v", err)
	}
	got, ok := consumed.ConsumedAt()
	if !ok || !got.Equal(consumedAt) {
		t.Fatalf("incorrect consumed_at: got %v, ok=%v", got, ok)
	}

	invalidatedAt := expiresAt.Add(-2 * time.Minute)
	invalidated, err := domain.RehydrateLoginToken("token-1", "user-1", "terms-v1", expiresAt, nil, &invalidatedAt)
	if err != nil {
		t.Fatalf("rehydration of invalidated token failed: %v", err)
	}
	if gotInv, ok := invalidated.InvalidatedAt(); !ok || !gotInv.Equal(invalidatedAt) || !invalidated.IsInvalidated() {
		t.Fatalf("incorrect invalidated_at: got %v, ok=%v", gotInv, ok)
	}

	zero := time.Time{}
	if _, err := domain.RehydrateLoginToken("token-1", "user-1", "terms-v1", expiresAt, &zero, nil); !errors.Is(err, domain.ErrInvalidLoginTokenConsumedAt) {
		t.Fatalf("expected zero consumed_at error, got %v", err)
	}
	if _, err := domain.RehydrateLoginToken("token-1", "user-1", "terms-v1", expiresAt, nil, &zero); !errors.Is(err, domain.ErrInvalidLoginTokenInvalidatedAt) {
		t.Fatalf("expected zero invalidated_at error, got %v", err)
	}
	if _, err := domain.RehydrateLoginToken("token-1", "user-1", "terms-v1", expiresAt, &consumedAt, &invalidatedAt); !errors.Is(err, domain.ErrInvalidLoginTokenState) {
		t.Fatalf("expected invalid state error when both consumed and invalidated, got %v", err)
	}
}

func TestLoginTokenConsumeAndInvalidate(t *testing.T) {
	now := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
	token, err := domain.NewLoginToken("token-1", "user-1", "terms-v1", now.Add(time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if err := token.Consume(now.Add(10 * time.Minute)); err != nil {
		t.Fatalf("valid consumption failed: %v", err)
	}
	if !token.IsConsumed() {
		t.Fatal("token was not marked as consumed")
	}
	if err := token.Consume(now.Add(20 * time.Minute)); !errors.Is(err, domain.ErrLoginTokenAlreadyConsumed) {
		t.Fatalf("expected duplicate consumption error, got %v", err)
	}
	if err := token.Invalidate(now.Add(20 * time.Minute)); !errors.Is(err, domain.ErrLoginTokenAlreadyConsumed) {
		t.Fatalf("expected consumed-token invalidation error, got %v", err)
	}

	superseded, err := domain.NewLoginToken("token-2", "user-1", "terms-v1", now.Add(time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if err := superseded.Invalidate(time.Time{}); !errors.Is(err, domain.ErrInvalidLoginTokenInvalidatedAt) {
		t.Fatalf("expected zero invalidation error, got %v", err)
	}
	if err := superseded.Invalidate(now.Add(5 * time.Minute)); err != nil {
		t.Fatalf("invalidate failed: %v", err)
	}
	if err := superseded.Invalidate(now.Add(6 * time.Minute)); err != nil {
		t.Fatalf("idempotent invalidate failed: %v", err)
	}
	if invAt, ok := superseded.InvalidatedAt(); !ok || !invAt.Equal(now.Add(5*time.Minute)) {
		t.Fatalf("invalidate did not preserve first timestamp: %v", invAt)
	}
	if err := superseded.Consume(now.Add(10 * time.Minute)); !errors.Is(err, domain.ErrLoginTokenInvalidated) {
		t.Fatalf("expected ErrLoginTokenInvalidated, got %v", err)
	}

	expired, err := domain.NewLoginToken("token-3", "user-1", "terms-v1", now.Add(time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if err := expired.Consume(now.Add(time.Hour)); !errors.Is(err, domain.ErrLoginTokenExpired) {
		t.Fatalf("expected expired token error, got %v", err)
	}
}

func TestLoginTokenIsExpired(t *testing.T) {
	now := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
	token, err := domain.NewLoginToken("token-1", "user-1", "terms-v1", now.Add(time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if token.IsExpired(now.Add(59 * time.Minute)) {
		t.Fatal("token expired before its deadline")
	}
	if !token.IsExpired(now.Add(time.Hour)) {
		t.Fatal("token should expire at its deadline")
	}
}
