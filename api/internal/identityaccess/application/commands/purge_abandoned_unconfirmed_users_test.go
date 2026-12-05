package commands_test

import (
	"errors"
	"testing"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/commands"
)

func TestPurgeAbandonedUnconfirmedUsersValidation(t *testing.T) {
	uow := &FakeUnitOfWork{}
	clk := FakeClock{NowTime: time.Now()}
	if _, err := commands.NewPurgeAbandonedUnconfirmedUsers(nil, clk, time.Hour, 10); err == nil {
		t.Fatal("expected error for nil unit of work")
	}
	if _, err := commands.NewPurgeAbandonedUnconfirmedUsers(uow, nil, time.Hour, 10); err == nil {
		t.Fatal("expected error for nil clock")
	}
	if _, err := commands.NewPurgeAbandonedUnconfirmedUsers(uow, clk, 0, 10); !errors.Is(err, application.ErrInvalidUnconfirmedUserTTL) {
		t.Fatalf("expected ErrInvalidUnconfirmedUserTTL, got %v", err)
	}
	if _, err := commands.NewPurgeAbandonedUnconfirmedUsers(uow, clk, time.Hour, 0); !errors.Is(err, application.ErrInvalidPurgeBatchSize) {
		t.Fatalf("expected ErrInvalidPurgeBatchSize, got %v", err)
	}
}

func TestPurgeAbandonedUnconfirmedUsersExecutesWithinTransaction(t *testing.T) {
	now := time.Date(2026, time.January, 2, 10, 0, 0, 0, time.UTC)
	users := &FakeUserRepository{PurgedCount: 3}
	uow := &FakeUnitOfWork{Inner: application.IdentityAccessUnitOfWorkRepositories{Users: users}}
	uc, err := commands.NewPurgeAbandonedUnconfirmedUsers(uow, FakeClock{NowTime: now}, 24*time.Hour, 50)
	if err != nil {
		t.Fatal(err)
	}
	deleted, err := uc.Execute(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 3 || users.PurgeCalls != 1 || uow.Calls != 1 {
		t.Fatalf("unexpected purge result: deleted=%d purgeCalls=%d txCalls=%d", deleted, users.PurgeCalls, uow.Calls)
	}

	users.PurgeErr = errors.New("db failure")
	if _, err := uc.Execute(t.Context()); err == nil {
		t.Fatal("expected error when repository purge fails")
	}
}
