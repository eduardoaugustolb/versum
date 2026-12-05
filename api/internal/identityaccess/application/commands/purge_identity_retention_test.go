package commands_test

import (
	"errors"
	"testing"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/commands"
)

func TestPurgeIdentityRetentionValidationAndExecution(t *testing.T) {
	uow := &FakeUnitOfWork{Inner: application.IdentityAccessUnitOfWorkRepositories{
		Users:             &FakeUserRepository{PurgedCount: 2},
		LoginTokens:       &FakeLoginTokenRepository{},
		EmailChangeTokens: &FakeEmailChangeTokenRepository{},
		Sessions:          &FakeSessionRepository{},
	}}
	clk := FakeClock{NowTime: time.Date(2026, time.January, 10, 0, 0, 0, 0, time.UTC)}

	badPolicy := commands.DefaultRetentionPolicy
	badPolicy.SessionTerminalTTL = 0
	if _, err := commands.NewPurgeIdentityRetention(uow, clk, badPolicy); !errors.Is(err, application.ErrInvalidRetentionTTL) {
		t.Fatalf("expected ErrInvalidRetentionTTL, got %v", err)
	}
	uc, err := commands.NewPurgeIdentityRetention(uow, clk, commands.DefaultRetentionPolicy)
	if err != nil {
		t.Fatal(err)
	}
	res, err := uc.Execute(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if res.UnconfirmedUsers != 2 {
		t.Fatalf("expected 2 unconfirmed users purged, got %+v", res)
	}
}
