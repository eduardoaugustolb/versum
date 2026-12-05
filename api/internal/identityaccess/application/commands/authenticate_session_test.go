package commands_test

import (
	"errors"
	"testing"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/commands"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

func confirmedTestUser(t *testing.T, id, email string, at time.Time) *domain.User {
	t.Helper()
	u, err := domain.NewUser(id, email)
	if err != nil {
		t.Fatal(err)
	}
	if err := u.Confirm(at); err != nil {
		t.Fatal(err)
	}
	return u
}

func TestAuthenticateSessionSuccessAndReuseRevokesFamily(t *testing.T) {
	now := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
	user := confirmedTestUser(t, "user-1", "ana@example.com", now.Add(-time.Hour))
	active, _ := domain.NewSession("s2", "user-1", "fam-1", "192.0.2.1", "agent", now.Add(time.Hour), now)
	replaced, _ := domain.NewSession("s1", "user-1", "fam-1", "192.0.2.1", "agent", now.Add(time.Hour), now.Add(-time.Minute))
	_ = replaced.ReplaceWith(active, now)
	// active has lastUsedAt == nil; replaced now points to s2.
	active, _ = domain.NewSession("s2", "user-1", "fam-1", "192.0.2.1", "agent", now.Add(time.Hour), now)

	sessions := &FakeSessionRepository{
		ByID:     map[string]*domain.Session{"s1": replaced, "s2": active},
		BySecret: map[string]*domain.Session{"sec-1": replaced, "sec-2": active},
	}
	users := &FakeUserRepository{ByID: map[string]*domain.User{user.ID(): user}}
	uow := &FakeUnitOfWork{Inner: application.IdentityAccessUnitOfWorkRepositories{Users: users, Sessions: sessions}}

	uc := commands.NewAuthenticateSession(uow, FakeClock{NowTime: now.Add(time.Second)})
	got, err := uc.Execute(t.Context(), "sec-2")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID() != "s2" {
		t.Fatalf("got %s, want s2", got.ID())
	}
	if _, ok := got.LastUsedAt(); !ok {
		t.Fatal("expected lastUsedAt updated")
	}

	// Presenting substituted credential sec-1 must fail and revoke family.
	if _, err := uc.Execute(t.Context(), "sec-1"); !errors.Is(err, domain.ErrSessionReused) {
		t.Fatalf("expected ErrSessionReused, got %v", err)
	}
	if len(sessions.RevokeFamilyCalls) != 1 || sessions.RevokeFamilyCalls[0].FamilyID != "fam-1" {
		t.Fatalf("expected family revocation, got %+v", sessions.RevokeFamilyCalls)
	}
	if !active.IsRevoked() {
		t.Fatal("active sibling session in family should be revoked")
	}
}

func TestAuthenticateSessionRejectsInvalidAndUnconfirmedStates(t *testing.T) {
	now := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
	provisional, _ := domain.NewUser("user-prov", "prov@example.com")
	expired, _ := domain.NewSession("s-exp", "user-prov", "fam", "", "", now.Add(time.Minute), now)
	validForProv, _ := domain.NewSession("s-prov", "user-prov", "fam", "", "", now.Add(time.Hour), now)
	revoked, _ := domain.NewSession("s-rev", "user-prov", "fam", "", "", now.Add(time.Hour), now)
	_ = revoked.Revoke(now)

	sessions := &FakeSessionRepository{
		ByID:     map[string]*domain.Session{"s-exp": expired, "s-prov": validForProv, "s-rev": revoked},
		BySecret: map[string]*domain.Session{"exp": expired, "prov": validForProv, "rev": revoked},
	}
	users := &FakeUserRepository{ByID: map[string]*domain.User{provisional.ID(): provisional}}
	uow := &FakeUnitOfWork{Inner: application.IdentityAccessUnitOfWorkRepositories{Users: users, Sessions: sessions}}

	uc := commands.NewAuthenticateSession(uow, FakeClock{NowTime: now.Add(2 * time.Minute)})
	if _, err := uc.Execute(t.Context(), ""); !errors.Is(err, application.ErrInvalidSessionSecret) {
		t.Fatalf("empty secret: got %v", err)
	}
	if _, err := uc.Execute(t.Context(), "exp"); !errors.Is(err, application.ErrSessionExpired) {
		t.Fatalf("expired: got %v", err)
	}
	if _, err := uc.Execute(t.Context(), "rev"); !errors.Is(err, domain.ErrInvalidSessionState) {
		t.Fatalf("revoked: got %v", err)
	}
	if _, err := uc.Execute(t.Context(), "prov"); !errors.Is(err, application.ErrUserNotConfirmed) {
		t.Fatalf("provisional user: got %v", err)
	}
}
