package commands_test

import (
	"errors"
	"testing"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/commands"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/events"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

func TestRequestAndConfirmEmailChange(t *testing.T) {
	now := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
	user := confirmedTestUser(t, "user-1", "old@example.com", now.Add(-time.Hour))
	other := confirmedTestUser(t, "user-2", "taken@example.com", now.Add(-time.Hour))
	session, _ := domain.NewSession("s1", user.ID(), "fam-1", "", "", now.Add(time.Hour), now)
	pendingLogin, _ := domain.NewLoginToken("lt-1", user.ID(), "terms-v1", now.Add(15*time.Minute), now)

	users := &FakeUserRepository{
		ByID:    map[string]*domain.User{user.ID(): user, other.ID(): other},
		ByEmail: map[string]*domain.User{user.Email().String(): user, other.Email().String(): other},
	}
	loginTokens := &FakeLoginTokenRepository{
		ByID: map[string]*domain.LoginToken{pendingLogin.ID(): pendingLogin},
	}
	emailChangeTokens := &FakeEmailChangeTokenRepository{}
	sessions := &FakeSessionRepository{ByID: map[string]*domain.Session{session.ID(): session}}
	outbox := &FakeOutboxRepository{}

	uow := &FakeUnitOfWork{Inner: application.IdentityAccessUnitOfWorkRepositories{
		Users:             users,
		LoginTokens:       loginTokens,
		EmailChangeTokens: emailChangeTokens,
		Sessions:          sessions,
		EventPublisher:    outbox,
	}}
	clk := FakeClock{NowTime: now}

	reqUC, err := commands.NewRequestEmailChange(uow, FakeLoginTokenGenerator{Token: "ec-secret"}, &FakeIDGenerator{IDs: []string{"ec-1"}}, clk, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	takenEmail, _ := domain.ParseEmail("taken@example.com")
	if err := reqUC.Execute(t.Context(), user.ID(), takenEmail); !errors.Is(err, application.ErrEmailAlreadyInUse) {
		t.Fatalf("expected ErrEmailAlreadyInUse, got %v", err)
	}
	sameEmail, _ := domain.ParseEmail("old@example.com")
	if err := reqUC.Execute(t.Context(), user.ID(), sameEmail); !errors.Is(err, application.ErrEmailUnchanged) {
		t.Fatalf("expected ErrEmailUnchanged, got %v", err)
	}

	newEmail, _ := domain.ParseEmail("new@example.com")
	if err := reqUC.Execute(t.Context(), user.ID(), newEmail); err != nil {
		t.Fatal(err)
	}
	if len(outbox.Published) != 1 || outbox.Published[0].EventType() != events.EmailChangeRequested {
		t.Fatalf("expected email change outbox event, got %+v", outbox.Published)
	}

	confirmUC := commands.NewConfirmEmailChange(uow, clk)
	if err := confirmUC.Execute(t.Context(), "ec-secret"); err != nil {
		t.Fatal(err)
	}
	updated, err := users.FindUserByID(t.Context(), user.ID())
	if err != nil || updated.Email().String() != "new@example.com" {
		t.Fatalf("expected updated email, got %+v, err=%v", updated, err)
	}
	if !pendingLogin.IsInvalidated() {
		t.Fatal("pending login tokens must be invalidated after email change")
	}
	if !session.IsRevoked() {
		t.Fatal("all sessions must be revoked after email change")
	}
}
