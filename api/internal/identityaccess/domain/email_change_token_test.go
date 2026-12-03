package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

func TestEmailChangeTokenLifecycle(t *testing.T) {
	now := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
	email, _ := domain.ParseEmail("new@example.com")

	if _, err := domain.NewEmailChangeToken("", "user-1", email, now.Add(time.Minute), now); !errors.Is(err, domain.ErrInvalidEmailChangeTokenID) {
		t.Fatalf("expected ErrInvalidEmailChangeTokenID, got %v", err)
	}
	if _, err := domain.NewEmailChangeToken("tok-1", "", email, now.Add(time.Minute), now); !errors.Is(err, domain.ErrInvalidEmailChangeTokenUserID) {
		t.Fatalf("expected ErrInvalidEmailChangeTokenUserID, got %v", err)
	}
	if _, err := domain.NewEmailChangeToken("tok-1", "user-1", email, now, now); !errors.Is(err, domain.ErrInvalidEmailChangeTokenExpiresAt) {
		t.Fatalf("expected ErrInvalidEmailChangeTokenExpiresAt, got %v", err)
	}

	tok, err := domain.NewEmailChangeToken("tok-1", "user-1", email, now.Add(15*time.Minute), now)
	if err != nil {
		t.Fatal(err)
	}
	if err := tok.Consume(now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := tok.Consume(now.Add(2 * time.Minute)); !errors.Is(err, domain.ErrEmailChangeTokenAlreadyConsumed) {
		t.Fatalf("expected ErrEmailChangeTokenAlreadyConsumed, got %v", err)
	}
	if err := tok.Invalidate(now.Add(2 * time.Minute)); !errors.Is(err, domain.ErrEmailChangeTokenAlreadyConsumed) {
		t.Fatalf("expected ErrEmailChangeTokenAlreadyConsumed, got %v", err)
	}

	inv, err := domain.NewEmailChangeToken("tok-2", "user-1", email, now.Add(15*time.Minute), now)
	if err != nil {
		t.Fatal(err)
	}
	if err := inv.Invalidate(now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := inv.Consume(now.Add(2 * time.Minute)); !errors.Is(err, domain.ErrEmailChangeTokenInvalidated) {
		t.Fatalf("expected ErrEmailChangeTokenInvalidated, got %v", err)
	}

	exp, err := domain.NewEmailChangeToken("tok-3", "user-1", email, now.Add(time.Minute), now)
	if err != nil {
		t.Fatal(err)
	}
	if err := exp.Consume(now.Add(time.Minute)); !errors.Is(err, domain.ErrEmailChangeTokenExpired) {
		t.Fatalf("expected ErrEmailChangeTokenExpired, got %v", err)
	}
}
