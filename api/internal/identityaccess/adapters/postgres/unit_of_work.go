package postgres

import (
	"context"

	"github.com/eduardoaugustolb/versum/api/internal/id"
	dbexec "github.com/eduardoaugustolb/versum/api/internal/database"
	ports "github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	identityoutbox "github.com/eduardoaugustolb/versum/api/internal/identityaccess/adapters/outbox"
	outboxPg "github.com/eduardoaugustolb/versum/api/internal/outboxevent/adapters/postgres"
	outboxPorts "github.com/eduardoaugustolb/versum/api/internal/outboxevent/application"
)

type UnitOfWork struct {
	DbExecutor             dbexec.Executor
	EmailProtector         ports.EmailProtector
	OutboxPayloadProtector outboxPorts.PayloadProtector
	IDGenerator            id.Generator
}

var _ ports.IdentityAccessUnitOfWork = &UnitOfWork{}

func NewUnitOfWork(dbExecutor dbexec.Executor, emailProtector ports.EmailProtector, outboxPayloadProtector outboxPorts.PayloadProtector, idGenerator id.Generator) *UnitOfWork {
	return &UnitOfWork{
		DbExecutor:             dbExecutor,
		EmailProtector:         emailProtector,
		OutboxPayloadProtector: outboxPayloadProtector,
		IDGenerator:            idGenerator,
	}
}

func (u *UnitOfWork) WithinTransaction(ctx context.Context, f func(repositories ports.IdentityAccessUnitOfWorkRepositories) error) error {
	tx, err := u.DbExecutor.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	dao := NewDAO(tx)
	outboxRepo := outboxPg.NewOutboxRepository(outboxPg.NewDAO(tx), u.OutboxPayloadProtector)
	repositories := ports.IdentityAccessUnitOfWorkRepositories{
		Users:             NewUserRepository(dao, u.EmailProtector),
		LoginTokens:       NewLoginTokenRepository(dao),
		EmailChangeTokens: NewEmailChangeTokenRepository(dao, u.EmailProtector),
		Sessions:          NewSessionRepository(dao),
		TermsVersions:     NewTermsVersionRepository(dao),
		EventPublisher:    identityoutbox.NewMagicLinkPublisher(outboxRepo, u.IDGenerator),
	}
	err = f(repositories)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
