package commands

import (
	"context"
	"fmt"

	"github.com/eduardoaugustolb/versum/api/internal/clock"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

type AuthenticateSession struct {
	unitOfWork application.IdentityAccessUnitOfWork
	clock      clock.Clock
}

func NewAuthenticateSession(uow application.IdentityAccessUnitOfWork, clk clock.Clock) *AuthenticateSession {
	return &AuthenticateSession{unitOfWork: uow, clock: clk}
}

// Execute resolves a bearer secret, revokes the entire session family if a
// substituted credential is presented, validates account confirmation and
// updates monotonic last_used_at within a single transaction.
func (uc *AuthenticateSession) Execute(ctx context.Context, secret string) (*domain.Session, error) {
	if secret == "" {
		return nil, application.ErrInvalidSessionSecret
	}
	var authenticated *domain.Session
	var reused bool
	err := uc.unitOfWork.WithinTransaction(ctx, func(repos application.IdentityAccessUnitOfWorkRepositories) error {
		session, err := repos.Sessions.FindSessionBySecret(ctx, secret)
		if err != nil {
			return fmt.Errorf("finding session: %w", err)
		}
		if err := repos.Sessions.LockSessionsByUserID(ctx, session.UserID()); err != nil {
			return err
		}
		session, err = repos.Sessions.FindSessionBySecret(ctx, secret)
		if err != nil {
			return err
		}
		now := uc.clock.Now().UTC()
		if _, replaced := session.ReplacedBySessionID(); replaced {
			if err := repos.Sessions.RevokeSessionFamily(ctx, session.UserID(), session.FamilyID(), now); err != nil {
				return err
			}
			reused = true
			return nil // Commit family revocation before returning reuse error.
		}
		if session.IsExpired(now) {
			return application.ErrSessionExpired
		}
		if !session.IsValidAt(now) {
			return domain.ErrInvalidSessionState
		}
		user, err := repos.Users.FindUserByID(ctx, session.UserID())
		if err != nil {
			return fmt.Errorf("finding session user: %w", err)
		}
		if !user.IsConfirmed() {
			return application.ErrUserNotConfirmed
		}
		if err := session.Use(now); err != nil {
			return err
		}
		if err := repos.Sessions.SaveUsage(ctx, session); err != nil {
			return err
		}
		authenticated = session
		return nil
	})
	if err != nil {
		return nil, err
	}
	if reused {
		return nil, domain.ErrSessionReused
	}
	return authenticated, nil
}
