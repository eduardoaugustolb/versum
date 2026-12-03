package commands

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/eduardoaugustolb/versum/api/internal/clock"
	ids "github.com/eduardoaugustolb/versum/api/internal/id"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/policy"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

type RequestMagicLink struct {
	limiter         application.EmailRequestLimiter
	unitOfWork      application.IdentityAccessUnitOfWork
	tokenGenerator  application.LoginTokenGenerator
	idGenerator     ids.Generator
	clock           clock.Clock
	magicLinkPolicy policy.MagicLinkPolicy
}

func NewRequestMagicLink(
	unitOfWork application.IdentityAccessUnitOfWork,
	tokenGenerator application.LoginTokenGenerator,
	idGenerator ids.Generator,
	clock clock.Clock,
	magicLinkPolicy policy.MagicLinkPolicy,
	limiter application.EmailRequestLimiter,
) (*RequestMagicLink, error) {
	if err := policy.ValidateMagicLinkPolicy(magicLinkPolicy); err != nil {
		return nil, err
	}
	if limiter == nil {
		return nil, application.ErrEmailRateLimitUnavailable
	}
	return &RequestMagicLink{
		limiter:         limiter,
		unitOfWork:      unitOfWork,
		tokenGenerator:  tokenGenerator,
		idGenerator:     idGenerator,
		clock:           clock,
		magicLinkPolicy: magicLinkPolicy,
	}, nil
}

func (uc *RequestMagicLink) Execute(ctx context.Context, email domain.Email, termsVersionID string) error {
	termsVersionID = strings.TrimSpace(termsVersionID)
	if termsVersionID == "" {
		return domain.ErrInvalidTermsVersionID
	}
	allowed, err := uc.limiter.Allow(ctx, email)
	if err != nil {
		return fmt.Errorf("%w: %w", application.ErrEmailRateLimitUnavailable, err)
	}
	if !allowed {
		return application.ErrEmailRateLimitExceeded
	}
	return uc.unitOfWork.WithinTransaction(ctx, func(repositories application.IdentityAccessUnitOfWorkRepositories) error {
		return uc.execute(ctx, email, termsVersionID, repositories)
	})
}

func (uc *RequestMagicLink) execute(ctx context.Context, email domain.Email, termsVersionID string, repositories application.IdentityAccessUnitOfWorkRepositories) error {
	terms, err := repositories.TermsVersions.FindByID(ctx, termsVersionID)
	if err != nil {
		return fmt.Errorf("finding terms version: %w", err)
	}
	if !terms.IsActive() {
		return application.ErrTermsVersionInactive
	}

	userID := uc.idGenerator.Generate()
	user, err := domain.NewUser(userID, email.String())
	if err != nil {
		return fmt.Errorf("creating user: %w", err)
	}

	existingUser, err := repositories.Users.FindUserByEmail(ctx, user.Email())
	if err == nil {
		user = existingUser
	} else if !errors.Is(err, application.ErrUserNotFound) {
		return fmt.Errorf("finding user: %w", err)
	} else if err := repositories.Users.CreateUser(ctx, user); err != nil {
		if !errors.Is(err, application.ErrUserAlreadyExists) {
			return fmt.Errorf("creating user: %w", err)
		}
		user, err = repositories.Users.FindUserByEmail(ctx, user.Email())
		if err != nil {
			return fmt.Errorf("finding user: %w", err)
		}
	}

	if err := repositories.Users.LockUserByID(ctx, user.ID()); err != nil {
		return fmt.Errorf("locking user: %w", err)
	}

	now := uc.clock.Now().UTC()
	if err := repositories.LoginTokens.InvalidatePendingByUserID(ctx, user.ID(), now); err != nil {
		return fmt.Errorf("invalidating previous login tokens: %w", err)
	}

	loginTokenRaw, err := uc.tokenGenerator.GenerateLoginToken()
	if err != nil {
		return fmt.Errorf("generating login token: %w", err)
	}

	tokenID := uc.idGenerator.Generate()
	loginToken, err := domain.NewLoginToken(
		tokenID,
		user.ID(),
		terms.ID(),
		now.Add(uc.magicLinkPolicy.TTL),
		now,
	)
	if err != nil {
		return fmt.Errorf("creating login token: %w", err)
	}

	if err := repositories.LoginTokens.Create(ctx, loginToken, loginTokenRaw); err != nil {
		return fmt.Errorf("saving login token: %w", err)
	}

	err = repositories.EventPublisher.PublishMagicLinkRequested(ctx, user.ID(), loginToken.ID(), loginTokenRaw)
	if err != nil {
		return fmt.Errorf("publishing event: %w", err)
	}

	return nil
}
