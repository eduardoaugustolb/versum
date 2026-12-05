package application

import (
	"context"
	"errors"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

var ErrInvalidEmailChangeTokenSecret = errors.New("invalid email change token secret")

type EmailChangeTokenRepository interface {
	Create(ctx context.Context, token *domain.EmailChangeToken, secret string) error
	FindByID(ctx context.Context, id string) (*domain.EmailChangeToken, error)
	FindByToken(ctx context.Context, secret string) (*domain.EmailChangeToken, error)
	InvalidatePendingByUserID(ctx context.Context, userID string, at time.Time) error
	Save(ctx context.Context, token *domain.EmailChangeToken) error
	PurgeTerminalTokens(ctx context.Context, terminalBefore time.Time, limit int) (int64, error)
}
