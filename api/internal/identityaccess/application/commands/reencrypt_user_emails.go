package commands

import (
	"context"
	"errors"

	"github.com/eduardoaugustolb/versum/api/internal/clock"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
)

type ReencryptUserEmails struct {
	unitOfWork           application.IdentityAccessUnitOfWork
	clock                clock.Clock
	targetKeyVersion     int
	batchSize            int
}

func NewReencryptUserEmails(uow application.IdentityAccessUnitOfWork, clk clock.Clock, targetKeyVersion, batchSize int) (*ReencryptUserEmails, error) {
	if uow == nil || clk == nil {
		return nil, errors.New("unit of work and clock are required")
	}
	if targetKeyVersion <= 0 {
		return nil, errors.New("target key version must be positive")
	}
	if batchSize <= 0 {
		return nil, application.ErrInvalidPurgeBatchSize
	}
	return &ReencryptUserEmails{
		unitOfWork:       uow,
		clock:            clk,
		targetKeyVersion: targetKeyVersion,
		batchSize:        batchSize,
	}, nil
}

func (uc *ReencryptUserEmails) ExecuteBatch(ctx context.Context) (int64, error) {
	var updated int64
	now := uc.clock.Now().UTC()
	err := uc.unitOfWork.WithinTransaction(ctx, func(repos application.IdentityAccessUnitOfWorkRepositories) error {
		count, err := repos.Users.ReencryptUserEmailsBatch(ctx, uc.targetKeyVersion, uc.batchSize, now)
		if err != nil {
			return err
		}
		updated = count
		return nil
	})
	if err != nil {
		return 0, err
	}
	return updated, nil
}

func (uc *ReencryptUserEmails) RemainingOldKeyCount(ctx context.Context) (int64, error) {
	var remaining int64
	err := uc.unitOfWork.WithinTransaction(ctx, func(repos application.IdentityAccessUnitOfWorkRepositories) error {
		count, err := repos.Users.CountUsersWithOtherEncryptionKeyVersion(ctx, uc.targetKeyVersion)
		if err != nil {
			return err
		}
		remaining = count
		return nil
	})
	if err != nil {
		return 0, err
	}
	return remaining, nil
}
