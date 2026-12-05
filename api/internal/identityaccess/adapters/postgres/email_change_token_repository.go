package postgres

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	ports "github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

type EmailChangeTokenDAO interface {
	InsertEmailChangeToken(ctx context.Context, id string, hash []byte, userID string, newEmail ports.ProtectedEmail, expiresAt time.Time, consumedAt, invalidatedAt any) error
	EmailChangeTokenByID(ctx context.Context, id string) (EmailChangeTokenRecord, error)
	EmailChangeTokenByHash(ctx context.Context, hash []byte) (EmailChangeTokenRecord, error)
	ConsumeEmailChangeToken(ctx context.Context, id string, at time.Time) error
	InvalidatePendingEmailChangeTokensByUserID(ctx context.Context, userID string, at time.Time) error
	PurgeTerminalEmailChangeTokens(ctx context.Context, terminalBefore time.Time, limit int) (int64, error)
}

type EmailChangeTokenRepository struct {
	dao       EmailChangeTokenDAO
	protector ports.EmailProtector
}

func NewEmailChangeTokenRepository(dao EmailChangeTokenDAO, protector ports.EmailProtector) *EmailChangeTokenRepository {
	return &EmailChangeTokenRepository{dao: dao, protector: protector}
}

var _ ports.EmailChangeTokenRepository = (*EmailChangeTokenRepository)(nil)

func (r *EmailChangeTokenRepository) Create(ctx context.Context, token *domain.EmailChangeToken, secret string) error {
	if secret == "" {
		return application.ErrInvalidEmailChangeTokenSecret
	}
	protected, err := r.protector.Protect(ctx, token.NewEmail())
	if err != nil {
		return fmt.Errorf("protecting new email: %w", err)
	}
	hash := sha256.Sum256([]byte(secret))
	var consumedAtValue, invalidatedAtValue any
	if at, ok := token.ConsumedAt(); ok {
		consumedAtValue = at
	}
	if at, ok := token.InvalidatedAt(); ok {
		invalidatedAtValue = at
	}
	if err := r.dao.InsertEmailChangeToken(ctx, token.ID(), hash[:], token.UserID(), protected, token.ExpiresAt(), consumedAtValue, invalidatedAtValue); err != nil {
		if isUniqueViolation(err) {
			return application.ErrEmailChangeTokenAlreadyExists
		}
		return fmt.Errorf("creating email change token: %w", err)
	}
	return nil
}

func (r *EmailChangeTokenRepository) FindByID(ctx context.Context, id string) (*domain.EmailChangeToken, error) {
	if id == "" {
		return nil, domain.ErrInvalidEmailChangeTokenID
	}
	record, err := r.dao.EmailChangeTokenByID(ctx, id)
	return r.mapRecord(ctx, record, err, "finding email change token by id")
}

func (r *EmailChangeTokenRepository) FindByToken(ctx context.Context, secret string) (*domain.EmailChangeToken, error) {
	if secret == "" {
		return nil, application.ErrInvalidEmailChangeTokenSecret
	}
	hash := sha256.Sum256([]byte(secret))
	record, err := r.dao.EmailChangeTokenByHash(ctx, hash[:])
	return r.mapRecord(ctx, record, err, "finding email change token by token")
}

func (r *EmailChangeTokenRepository) InvalidatePendingByUserID(ctx context.Context, userID string, at time.Time) error {
	if userID == "" {
		return domain.ErrInvalidEmailChangeTokenUserID
	}
	if at.IsZero() {
		return domain.ErrInvalidEmailChangeTokenInvalidatedAt
	}
	if err := r.dao.InvalidatePendingEmailChangeTokensByUserID(ctx, userID, at.UTC()); err != nil {
		return fmt.Errorf("invalidating pending email change tokens: %w", err)
	}
	return nil
}

func (r *EmailChangeTokenRepository) Save(ctx context.Context, token *domain.EmailChangeToken) error {
	consumedAt, ok := token.ConsumedAt()
	if !ok {
		return domain.ErrInvalidEmailChangeTokenConsumedAt
	}
	err := r.dao.ConsumeEmailChangeToken(ctx, token.ID(), consumedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		current, lookupErr := r.FindByID(ctx, token.ID())
		if lookupErr == nil && current.IsInvalidated() {
			return domain.ErrEmailChangeTokenInvalidated
		}
		return domain.ErrEmailChangeTokenAlreadyConsumed
	}
	if err != nil {
		return fmt.Errorf("saving email change token consumption: %w", err)
	}
	return nil
}

func (r *EmailChangeTokenRepository) PurgeTerminalTokens(ctx context.Context, terminalBefore time.Time, limit int) (int64, error) {
	if limit <= 0 {
		return 0, application.ErrInvalidPurgeBatchSize
	}
	deleted, err := r.dao.PurgeTerminalEmailChangeTokens(ctx, terminalBefore.UTC(), limit)
	if err != nil {
		return 0, fmt.Errorf("purging terminal email change tokens: %w", err)
	}
	return deleted, nil
}

func (r *EmailChangeTokenRepository) mapRecord(ctx context.Context, record EmailChangeTokenRecord, err error, operation string) (*domain.EmailChangeToken, error) {
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, application.ErrEmailChangeTokenNotFound
		}
		return nil, fmt.Errorf("%s: %w", operation, err)
	}
	email, err := r.protector.Unprotect(ctx, record.NewEmail)
	if err != nil {
		return nil, fmt.Errorf("%s: unprotecting new email: %w", operation, err)
	}
	token, err := domain.RehydrateEmailChangeToken(record.ID, record.UserID, email.String(), record.ExpiresAt, record.ConsumedAt, record.InvalidatedAt)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", operation, err)
	}
	return token, nil
}
