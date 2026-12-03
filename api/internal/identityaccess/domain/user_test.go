package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

func TestNewUser(t *testing.T) {
	tests := []struct {
		name      string
		id        string
		email     string
		wantEmail string
		wantErr   error
	}{
		{name: "valid provisional user", id: "user-1", email: "User@EXAMPLE.com", wantEmail: "user@example.com", wantErr: nil},
		{name: "missing id", id: "", email: "user@example.com", wantErr: domain.ErrInvalidUserID},
		{name: "whitespace id", id: "   ", email: "user@example.com", wantErr: domain.ErrInvalidUserID},
		{name: "invalid email", id: "user-1", email: "invalid-email", wantErr: domain.ErrInvalidEmail},
		{name: "missing email", id: "user-1", email: "", wantErr: domain.ErrInvalidEmail},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			user, err := domain.NewUser(tt.id, tt.email)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("NewUser(%q, %q) error %v, want %v", tt.id, tt.email, err, tt.wantErr)
			}

			if tt.wantErr != nil {
				return
			}

			if user == nil {
				t.Fatalf("NewUser(%q, %q) = nil, want non-nil user", tt.id, tt.email)
			}

			if got := user.Email().String(); got != tt.wantEmail {
				t.Errorf("user.Email() = %q, want %q", got, tt.wantEmail)
			}
			if user.IsConfirmed() {
				t.Error("new provisional user must not be confirmed")
			}
			if _, ok := user.ConfirmedAt(); ok {
				t.Error("new provisional user must not have confirmedAt")
			}
		})
	}
}

func TestUserRehydrate(t *testing.T) {
	brt := time.FixedZone("BRT", -3*60*60)
	confirmedAt := time.Date(2026, time.January, 1, 10, 0, 0, 0, brt)
	zero := time.Time{}

	tests := []struct {
		name          string
		id            string
		email         string
		wantEmail     string
		confirmedAt   *time.Time
		wantConfirmed bool
		wantErr       error
	}{
		{
			name:          "normalizes email for provisional user",
			id:            "user-1",
			email:         "eXaMpLe@EXAMPLE.com",
			wantEmail:     "example@example.com",
			confirmedAt:   nil,
			wantConfirmed: false,
		},
		{
			name:          "rehydrates confirmed user in UTC",
			id:            "user-1",
			email:         "user@example.com",
			wantEmail:     "user@example.com",
			confirmedAt:   &confirmedAt,
			wantConfirmed: true,
		},
		{
			name:    "missing id",
			id:      "",
			email:   "example@example.com",
			wantErr: domain.ErrInvalidUserID,
		},
		{
			name:    "invalid email",
			id:      "user-1",
			email:   "invalid-email",
			wantErr: domain.ErrInvalidEmail,
		},
		{
			name:    "missing email",
			id:      "user-1",
			email:   "",
			wantErr: domain.ErrInvalidEmail,
		},
		{
			name:        "zero confirmed at",
			id:          "user-1",
			email:       "user@example.com",
			confirmedAt: &zero,
			wantErr:     domain.ErrInvalidUserConfirmedAt,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			user, err := domain.RehydrateUser(tt.id, tt.email, tt.confirmedAt)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("RehydrateUser(%q, %q) error %v, want %v", tt.id, tt.email, err, tt.wantErr)
			}

			if tt.wantErr != nil {
				return
			}

			if user == nil {
				t.Fatalf("RehydrateUser(%q, %q) = nil, want non-nil user", tt.id, tt.email)
			}

			if got := user.Email().String(); got != tt.wantEmail {
				t.Errorf("user.Email() = %q, want %q", got, tt.wantEmail)
			}
			if user.IsConfirmed() != tt.wantConfirmed {
				t.Errorf("user.IsConfirmed() = %v, want %v", user.IsConfirmed(), tt.wantConfirmed)
			}
			if tt.wantConfirmed {
				gotAt, ok := user.ConfirmedAt()
				if !ok || !gotAt.Equal(confirmedAt) || gotAt.Location() != time.UTC {
					t.Errorf("user.ConfirmedAt() = (%v, %v), want (%v UTC, true)", gotAt, ok, confirmedAt.UTC())
				}
			}
		})
	}
}

func TestUserConfirm(t *testing.T) {
	user, err := domain.NewUser("user-1", "ana@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := user.Confirm(time.Time{}); !errors.Is(err, domain.ErrInvalidUserConfirmedAt) {
		t.Fatalf("expected ErrInvalidUserConfirmedAt, got %v", err)
	}
	brt := time.FixedZone("BRT", -3*60*60)
	first := time.Date(2026, time.January, 1, 10, 0, 0, 0, brt)
	if err := user.Confirm(first); err != nil {
		t.Fatalf("confirm failed: %v", err)
	}
	if !user.IsConfirmed() {
		t.Fatal("user should be confirmed")
	}
	got, ok := user.ConfirmedAt()
	if !ok || !got.Equal(first) || got.Location() != time.UTC {
		t.Fatalf("unexpected confirmedAt: %v, ok=%v", got, ok)
	}
	second := first.Add(time.Hour)
	if err := user.Confirm(second); err != nil {
		t.Fatalf("second confirm failed: %v", err)
	}
	gotAfter, _ := user.ConfirmedAt()
	if !gotAfter.Equal(first) {
		t.Fatalf("confirm must preserve first timestamp: got %v, want %v", gotAfter, first)
	}
}
