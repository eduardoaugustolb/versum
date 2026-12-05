package commands_test

import (
	"errors"
	"testing"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/commands"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

func TestSessionManagementListRevokeSingleAndRevokeAll(t *testing.T) {
	now := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
	s1, _ := domain.NewSession("s1", "user-1", "fam-1", "192.0.2.1", "ua-1", now.Add(time.Hour), now)
	s2, _ := domain.NewSession("s2", "user-1", "fam-2", "192.0.2.2", "ua-2", now.Add(time.Hour), now)
	other, _ := domain.NewSession("s3", "user-2", "fam-3", "192.0.2.3", "ua-3", now.Add(time.Hour), now)

	sessions := &FakeSessionRepository{
		ByID: map[string]*domain.Session{"s1": s1, "s2": s2, "s3": other},
	}
	uow := &FakeUnitOfWork{Inner: application.IdentityAccessUnitOfWorkRepositories{Sessions: sessions}}
	clk := FakeClock{NowTime: now.Add(time.Minute)}

	listUC := commands.NewListSessions(uow, clk)
	views, err := listUC.Execute(t.Context(), "user-1", "s1")
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 2 || !views[0].IsCurrent || views[1].IsCurrent {
		t.Fatalf("unexpected session views: %+v", views)
	}

	revokeOne := commands.NewRevokeSessionByID(uow, clk)
	if err := revokeOne.Execute(t.Context(), "user-1", "s3"); !errors.Is(err, application.ErrSessionNotFound) {
		t.Fatalf("cross-user revocation must return ErrSessionNotFound, got %v", err)
	}
	if err := revokeOne.Execute(t.Context(), "user-1", "s2"); err != nil {
		t.Fatal(err)
	}
	if !s2.IsRevoked() || s1.IsRevoked() {
		t.Fatal("only target family s2 should be revoked")
	}

	revokeAll := commands.NewRevokeAllSessions(uow, clk)
	if err := revokeAll.Execute(t.Context(), "user-1"); err != nil {
		t.Fatal(err)
	}
	if !s1.IsRevoked() || other.IsRevoked() {
		t.Fatal("RevokeAllSessions must revoke all sessions of user-1 only")
	}
}
