package commands

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/clock"
	ids "github.com/eduardoaugustolb/versum/api/internal/id"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

type RequestEmailChange struct {
	unitOfWork     application.IdentityAccessUnitOfWork
	tokenGenerator application.LoginTokenGenerator
	idGenerator    ids.Generator
	clock          clock.Clock
	tokenTTL       time.Duration
}

func NewRequestEmailChange(
	uow application.IdentityAccessUnitOfWork,
	tokenGenerator application.LoginTokenGenerator,
	idGenerator ids.Generator,
	clk clock.Clock,
	tokenTTL time.Duration,
) (*RequestEmailChange, error) {
	if tokenTTL <= 0 {
		return nil, application.ErrInvalidMagicLinkTTL
	}
	return &RequestEmailChange{
		unitOfWork:     uow,
		tokenGenerator: tokenGenerator,
		idGenerator:    idGenerator,
		clock:          clk,
		tokenTTL:       tokenTTL,
	}, nil
}

func (uc *RequestEmailChange) Execute(ctx context.Context, userID string, newEmail domain.Email) error {
	if strings.TrimSpace(userID) == "" {
		return domain.ErrInvalidUserID
	}
	return uc.unitOfWork.WithinTransaction(ctx, func(repos application.IdentityAccessUnitOfWorkRepositories) error {
		if err := repos.Users.LockUserByID(ctx, userID); err != nil {
			return fmt.Errorf("locking user: %w", err)
		}
		user, err := repos.Users.FindUserByID(ctx, userID)
		if err != nil {
			return fmt.Errorf("finding user: %w", err)
		}
		if !user.IsConfirmed() {
			return application.ErrUserNotConfirmed
		}
		if user.Email().String() == newEmail.String() {
			return application.ErrEmailUnchanged
		}
		if existing, err := repos.Users.FindUserByEmail(ctx, newEmail); err == nil {
			if existing.ID() != userID {
				return application.ErrEmailAlreadyInUse
			}
			return application.ErrEmailUnchanged
		} else if !errors.Is(err, application.ErrUserNotFound) {
			return fmt.Errorf("checking email availability: %w", err)
		}

		now := uc.clock.Now().UTC()
		if err := repos.EmailChangeTokens.InvalidatePendingByUserID(ctx, userID, now); err != nil {
			return fmt.Errorf("invalidating previous email change tokens: %w", err)
		}
		rawToken, err := uc.tokenGenerator.GenerateLoginToken()
		if err != nil {
			return fmt.Errorf("generating email change token: %w", err)
		}
		tokenID := uc.idGenerator.Generate()
		token, err := domain.NewEmailChangeToken(tokenID, userID, newEmail, now.Add(uc.tokenTTL), now)
		if err != nil {
			return fmt.Errorf("creating email change token: %w", err)
		}
		if err := repos.EmailChangeTokens.Create(ctx, token, rawToken); err != nil {
			return fmt.Errorf("saving email change token: %w", err)
		}
		if err := repos.EventPublisher.PublishEmailChangeRequested(ctx, userID, token.ID(), rawToken); err != nil {
			return fmt.Errorf("publishing email change event: %w", err)
		}
		return nil
	})
}

type ConfirmEmailChange struct {
	unitOfWork application.IdentityAccessUnitOfWork
	clock      clock.Clock
}

func NewConfirmEmailChange(uow application.IdentityAccessUnitOfWork, clk clock.Clock) *ConfirmEmailChange {
	return &ConfirmEmailChange{unitOfWork: uow, clock: clk}
}

// Execute confirms ownership of the new address, atomically rotates ciphertext
// and lookup HMAC, invalidates pending login links, and revokes all active sessions.
func (uc *ConfirmEmailChange) Execute(ctx context.Context, rawToken string) error {
	if rawToken == "" {
		return application.ErrInvalidEmailChangeTokenSecret
	}
	return uc.unitOfWork.WithinTransaction(ctx, func(repos application.IdentityAccessUnitOfWorkRepositories) error {
		token, err := repos.EmailChangeTokens.FindByToken(ctx, rawToken)
		if err != nil {
			return fmt.Errorf("finding email change token: %w", err)
		}
		if err := repos.Users.LockUserByID(ctx, token.UserID()); err != nil {
			return fmt.Errorf("locking user: %w", err)
		}
		token, err = repos.EmailChangeTokens.FindByID(ctx, token.ID())
		if err != nil {
			return fmt.Errorf("finding email change token: %w", err)
		}
		now := uc.clock.Now().UTC()
		if err := token.Consume(now); err != nil {
			return err
		}
		if err := repos.EmailChangeTokens.Save(ctx, token); err != nil {
			return fmt.Errorf("consuming email change token: %w", err)
		}
		if err := repos.Users.UpdateUserEmail(ctx, token.UserID(), token.NewEmail(), now); err != nil {
			return fmt.Errorf("updating user email: %w", err)
		}
		if err := repos.LoginTokens.InvalidatePendingByUserID(ctx, token.UserID(), now); err != nil {
			return fmt.Errorf("invalidating pending login tokens: %w", err)
		}
		if err := repos.Sessions.RevokeAllSessions(ctx, token.UserID(), &now); err != nil {
			return fmt.Errorf("revoking sessions after email change: %w", err)
		}
		return nil
	})
}
