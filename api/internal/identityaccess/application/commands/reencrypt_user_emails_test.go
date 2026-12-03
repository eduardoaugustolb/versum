package commands_test

import (
	"testing"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/commands"
)

func TestReencryptUserEmails(t *testing.T) {
	users := &FakeUserRepository{Reencrypted: 5, OldKeyCount: 0}
	uow := &FakeUnitOfWork{Inner: application.IdentityAccessUnitOfWorkRepositories{Users: users}}
	uc, err := commands.NewReencryptUserEmails(uow, FakeClock{NowTime: time.Now().UTC()}, 2, 100)
	if err != nil {
		t.Fatal(err)
	}
	updated, err := uc.ExecuteBatch(t.Context())
	if err != nil || updated != 5 {
		t.Fatalf("unexpected ExecuteBatch: %d, %v", updated, err)
	}
	remaining, err := uc.RemainingOldKeyCount(t.Context())
	if err != nil || remaining != 0 {
		t.Fatalf("unexpected RemainingOldKeyCount: %d, %v", remaining, err)
	}
}
