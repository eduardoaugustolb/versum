package commands_test

import (
	"testing"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/commands"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

func TestExportAccountDataIncludesTermsAndOmitsSecrets(t *testing.T) {
	now := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
	user := confirmedTestUser(t, "user-1", "ana@example.com", now)
	s1, _ := domain.NewSession("s1", "user-1", "fam-1", "192.0.2.1", "agent", now.Add(time.Hour), now)
	terms := activeTermsVersion(t, "terms-v1", true)

	uow := &FakeUnitOfWork{Inner: application.IdentityAccessUnitOfWorkRepositories{
		Users:    &FakeUserRepository{ByID: map[string]*domain.User{user.ID(): user}},
		Sessions: &FakeSessionRepository{ByID: map[string]*domain.Session{s1.ID(): s1}},
		TermsVersions: &FakeTermsVersionRepository{
			ByID: map[string]*domain.TermsVersion{terms.ID(): terms},
			Acceptances: []application.TermsAcceptance{
				{UserID: user.ID(), TermsVersionID: terms.ID(), AcceptedAt: now},
			},
		},
	}}

	uc := commands.NewExportAccountData(uow, FakeClock{NowTime: now})
	export, err := uc.Execute(t.Context(), user.ID(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	if export.Account.ID != user.ID() || export.Account.Email != "ana@example.com" || export.Account.ConfirmedAt == nil {
		t.Fatalf("unexpected account summary: %+v", export.Account)
	}
	if len(export.Sessions) != 1 || !export.Sessions[0].IsCurrent {
		t.Fatalf("unexpected exported sessions: %+v", export.Sessions)
	}
	if len(export.AcceptedTerms) != 1 || export.AcceptedTerms[0].Content != terms.Content() {
		t.Fatalf("expected recoverable accepted terms content, got %+v", export.AcceptedTerms)
	}
	if len(export.ActiveConsentModules) != 0 {
		t.Fatalf("expected no active consent modules, got %+v", export.ActiveConsentModules)
	}
}
