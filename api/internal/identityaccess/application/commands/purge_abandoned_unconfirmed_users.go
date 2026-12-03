package commands

import (
	"context"
	"errors"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/clock"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
)

// PurgeAbandonedUnconfirmedUsers removes provisional accounts whose confirmation window
// elapsed without any remaining active (unconsumed, non-invalidated, unexpired) login token.
type PurgeAbandonedUnconfirmedUsers struct {
	unitOfWork     application.IdentityAccessUnitOfWork
	clock          clock.Clock
	unconfirmedTTL time.Duration
	batchSize      int
}

func NewPurgeAbandonedUnconfirmedUsers(
	unitOfWork application.IdentityAccessUnitOfWork,
	clock clock.Clock,
	unconfirmedTTL time.Duration,
	batchSize int,
) (*PurgeAbandonedUnconfirmedUsers, error) {
	if unitOfWork == nil {
		return nil, errors.New("unit of work is required")
	}
	if clock == nil {
		return nil, errors.New("clock is required")
	}
	if unconfirmedTTL <= 0 {
		return nil, application.ErrInvalidUnconfirmedUserTTL
	}
	if batchSize <= 0 {
		return nil, application.ErrInvalidPurgeBatchSize
	}
	return &PurgeAbandonedUnconfirmedUsers{
		unitOfWork:     unitOfWork,
		clock:          clock,
		unconfirmedTTL: unconfirmedTTL,
		batchSize:      batchSize,
	}, nil
}

func (uc *PurgeAbandonedUnconfirmedUsers) Execute(ctx context.Context) (int64, error) {
	now := uc.clock.Now().UTC()
	createdBefore := now.Add(-uc.unconfirmedTTL)
	var deleted int64
	err := uc.unitOfWork.WithinTransaction(ctx, func(repos application.IdentityAccessUnitOfWorkRepositories) error {
		count, err := repos.Users.PurgeAbandonedUnconfirmedUsers(ctx, createdBefore, now, uc.batchSize)
		if err != nil {
			return err
		}
		deleted = count
		return nil
	})
	if err != nil {
		return 0, err
	}
	return deleted, nil
}
