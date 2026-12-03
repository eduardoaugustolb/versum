package application

import (
	"context"
)

type IdentityAccessUnitOfWorkRepositories struct {
	Users             UserRepository
	LoginTokens       LoginTokenRepository
	EmailChangeTokens EmailChangeTokenRepository
	Sessions          SessionRepository
	TermsVersions     TermsVersionRepository
	EventPublisher    MagicLinkEventPublisher
}

type IdentityAccessUnitOfWork interface {
	WithinTransaction(
		ctx context.Context,
		fn func(IdentityAccessUnitOfWorkRepositories) error,
	) error
}
