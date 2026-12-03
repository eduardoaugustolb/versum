package application

import (
	"context"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

// UserRepository persists and retrieves User aggregates.
type UserRepository interface {
	CreateUser(ctx context.Context, user *domain.User) error
	FindUserByID(ctx context.Context, id string) (*domain.User, error)
	FindUserByEmail(ctx context.Context, email domain.Email) (*domain.User, error)
	LockUserByID(ctx context.Context, id string) error
	ConfirmUser(ctx context.Context, id string, confirmedAt time.Time) error
	UpdateUserEmail(ctx context.Context, userID string, newEmail domain.Email, updatedAt time.Time) error
	PurgeAbandonedUnconfirmedUsers(ctx context.Context, createdBefore, now time.Time, limit int) (int64, error)
	ReencryptUserEmailsBatch(ctx context.Context, targetEncryptionKeyVersion, batchSize int, updatedAt time.Time) (int64, error)
	CountUsersWithOtherEncryptionKeyVersion(ctx context.Context, currentEncryptionKeyVersion int) (int64, error)
	DeleteUser(ctx context.Context, id string) error
}
