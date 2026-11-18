package application

import (
	"context"
)

type IdentityAccessUnitOfWorkRepositories struct {
	Users          UserRepository
	LoginTokens    LoginTokenRepository
	Sessions       SessionRepository
	EventPublisher MagicLinkEventPublisher
}

type IdentityAccessUnitOfWork interface {
	WithinTransaction(
		ctx context.Context,
		fn func(IdentityAccessUnitOfWorkRepositories) error,
	) error
}
