package commands

import (
	"context"
	"errors"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/clock"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
)

type RetentionPolicy struct {
	UnconfirmedUserTTL          time.Duration
	LoginTokenTerminalTTL       time.Duration
	EmailChangeTokenTerminalTTL time.Duration
	SessionTerminalTTL          time.Duration
	BatchSize                   int
}

var DefaultRetentionPolicy = RetentionPolicy{
	UnconfirmedUserTTL:          24 * time.Hour,
	LoginTokenTerminalTTL:       24 * time.Hour,
	EmailChangeTokenTerminalTTL: 24 * time.Hour,
	SessionTerminalTTL:          7 * 24 * time.Hour,
	BatchSize:                   100,
}

type PurgeIdentityRetentionResult struct {
	UnconfirmedUsers  int64
	LoginTokens       int64
	EmailChangeTokens int64
	Sessions          int64
}

type PurgeIdentityRetention struct {
	unitOfWork application.IdentityAccessUnitOfWork
	clock      clock.Clock
	policy     RetentionPolicy
}

func NewPurgeIdentityRetention(uow application.IdentityAccessUnitOfWork, clk clock.Clock, p RetentionPolicy) (*PurgeIdentityRetention, error) {
	if uow == nil {
		return nil, errors.New("unit of work is required")
	}
	if clk == nil {
		return nil, errors.New("clock is required")
	}
	if p.UnconfirmedUserTTL <= 0 || p.LoginTokenTerminalTTL <= 0 || p.EmailChangeTokenTerminalTTL <= 0 || p.SessionTerminalTTL <= 0 {
		return nil, application.ErrInvalidRetentionTTL
	}
	if p.BatchSize <= 0 {
		return nil, application.ErrInvalidPurgeBatchSize
	}
	return &PurgeIdentityRetention{unitOfWork: uow, clock: clk, policy: p}, nil
}

func (uc *PurgeIdentityRetention) Execute(ctx context.Context) (PurgeIdentityRetentionResult, error) {
	var result PurgeIdentityRetentionResult
	now := uc.clock.Now().UTC()
	err := uc.unitOfWork.WithinTransaction(ctx, func(repos application.IdentityAccessUnitOfWorkRepositories) error {
		var err error
		if result.LoginTokens, err = repos.LoginTokens.PurgeTerminalTokens(ctx, now.Add(-uc.policy.LoginTokenTerminalTTL), uc.policy.BatchSize); err != nil {
			return err
		}
		if result.EmailChangeTokens, err = repos.EmailChangeTokens.PurgeTerminalTokens(ctx, now.Add(-uc.policy.EmailChangeTokenTerminalTTL), uc.policy.BatchSize); err != nil {
			return err
		}
		if result.Sessions, err = repos.Sessions.PurgeTerminalSessions(ctx, now.Add(-uc.policy.SessionTerminalTTL), uc.policy.BatchSize); err != nil {
			return err
		}
		if result.UnconfirmedUsers, err = repos.Users.PurgeAbandonedUnconfirmedUsers(ctx, now.Add(-uc.policy.UnconfirmedUserTTL), now, uc.policy.BatchSize); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return PurgeIdentityRetentionResult{}, err
	}
	return result, nil
}
