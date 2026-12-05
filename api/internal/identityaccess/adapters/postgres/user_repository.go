package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	ports "github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

type UserDAO interface {
	InsertUser(ctx context.Context, id string, email ports.ProtectedEmail) error
	UserByID(ctx context.Context, id string) (UserRecord, error)
	UserByLookupCandidates(ctx context.Context, hashes [][]byte, versions []int16) (UserRecord, error)
	UpdateUserLookup(ctx context.Context, id string, hash []byte, version, previousVersion int) error
	LockUser(ctx context.Context, userID string) error
	ConfirmUser(ctx context.Context, id string, confirmedAt time.Time) error
	UpdateUserEmail(ctx context.Context, id string, email ports.ProtectedEmail, updatedAt time.Time) error
	UsersForReencryption(ctx context.Context, targetEncryptionKeyVersion, limit int) ([]UserRecord, error)
	UpdateUserReencryptedEmail(ctx context.Context, id string, email ports.ProtectedEmail, updatedAt time.Time, previousEncryptionKeyVersion int) error
	CountUsersWithOtherEncryptionKeyVersion(ctx context.Context, currentVersion int) (int64, error)
	PurgeAbandonedUnconfirmedUsers(ctx context.Context, createdBefore, now time.Time, limit int) (int64, error)
	DeleteUser(ctx context.Context, id string) error
}

type UserRepository struct {
	dao       UserDAO
	protector ports.EmailProtector
}

func NewUserRepository(dao UserDAO, protector ports.EmailProtector) *UserRepository {
	return &UserRepository{dao: dao, protector: protector}
}

func (r *UserRepository) CreateUser(ctx context.Context, user *domain.User) error {
	protected, err := r.protector.Protect(ctx, user.Email())
	if err != nil {
		return fmt.Errorf("protecting user email: %w", err)
	}
	if err := r.dao.InsertUser(ctx, user.ID(), protected); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return application.ErrUserAlreadyExists
		}
		return fmt.Errorf("creating user: %w", err)
	}
	return nil
}

func (r *UserRepository) FindUserByID(ctx context.Context, id string) (*domain.User, error) {
	if id == "" {
		return nil, domain.ErrInvalidUserID
	}
	record, err := r.dao.UserByID(ctx, id)
	return r.mapUser(ctx, record, err, "finding user by id")
}

func (r *UserRepository) FindUserByEmail(ctx context.Context, email domain.Email) (*domain.User, error) {
	candidates, err := r.protector.LookupCandidates(ctx, email)
	if err != nil {
		return nil, fmt.Errorf("creating email lookup candidates: %w", err)
	}
	if len(candidates) == 0 {
		return nil, application.ErrUserNotFound
	}

	lookupHMACs := make([][]byte, 0, len(candidates))
	lookupKeyVersions := make([]int16, 0, len(candidates))
	for _, candidate := range candidates {
		lookupHMACs = append(lookupHMACs, candidate.LookupHMAC)
		lookupKeyVersions = append(lookupKeyVersions, int16(candidate.LookupKeyVersion))
	}

	record, findErr := r.dao.UserByLookupCandidates(ctx, lookupHMACs, lookupKeyVersions)
	user, err := r.mapUser(ctx, record, findErr, "finding user by email")
	protected := record.Email
	if err != nil {
		return nil, err
	}

	currentCandidate := candidates[0]
	if protected.LookupKeyVersion != currentCandidate.LookupKeyVersion {
		if err := r.dao.UpdateUserLookup(ctx, user.ID(), currentCandidate.LookupHMAC, currentCandidate.LookupKeyVersion, protected.LookupKeyVersion); err != nil {
			return nil, fmt.Errorf("migrating user email lookup key: %w", err)
		}
	}

	return user, nil
}

func (r *UserRepository) LockUserByID(ctx context.Context, id string) error {
	if id == "" {
		return domain.ErrInvalidUserID
	}
	err := r.dao.LockUser(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return application.ErrUserNotFound
	}
	if err != nil {
		return fmt.Errorf("locking user: %w", err)
	}
	return nil
}

func (r *UserRepository) ConfirmUser(ctx context.Context, id string, confirmedAt time.Time) error {
	if id == "" {
		return domain.ErrInvalidUserID
	}
	if confirmedAt.IsZero() {
		return domain.ErrInvalidUserConfirmedAt
	}
	err := r.dao.ConfirmUser(ctx, id, confirmedAt.UTC())
	if errors.Is(err, pgx.ErrNoRows) {
		return application.ErrUserNotFound
	}
	if err != nil {
		return fmt.Errorf("confirming user: %w", err)
	}
	return nil
}

func (r *UserRepository) UpdateUserEmail(ctx context.Context, userID string, newEmail domain.Email, updatedAt time.Time) error {
	if userID == "" {
		return domain.ErrInvalidUserID
	}
	if updatedAt.IsZero() {
		return domain.ErrInvalidUserConfirmedAt
	}
	protected, err := r.protector.Protect(ctx, newEmail)
	if err != nil {
		return fmt.Errorf("protecting updated user email: %w", err)
	}
	err = r.dao.UpdateUserEmail(ctx, userID, protected, updatedAt.UTC())
	if errors.Is(err, pgx.ErrNoRows) {
		return application.ErrUserNotFound
	}
	if isUniqueViolation(err) {
		return application.ErrEmailAlreadyInUse
	}
	if err != nil {
		return fmt.Errorf("updating user email: %w", err)
	}
	return nil
}

func (r *UserRepository) ReencryptUserEmailsBatch(ctx context.Context, targetEncryptionKeyVersion, batchSize int, updatedAt time.Time) (int64, error) {
	if targetEncryptionKeyVersion <= 0 {
		return 0, errors.New("target encryption key version must be positive")
	}
	if batchSize <= 0 {
		return 0, application.ErrInvalidPurgeBatchSize
	}
	records, err := r.dao.UsersForReencryption(ctx, targetEncryptionKeyVersion, batchSize)
	if err != nil {
		return 0, fmt.Errorf("loading users for reencryption: %w", err)
	}
	var updated int64
	for _, record := range records {
		email, err := r.protector.Unprotect(ctx, record.Email)
		if err != nil {
			return updated, fmt.Errorf("unprotecting user email for reencryption: %w", err)
		}
		protected, err := r.protector.Protect(ctx, email)
		if err != nil {
			return updated, fmt.Errorf("reencrypting user email: %w", err)
		}
		if protected.EncryptionKeyVersion != targetEncryptionKeyVersion {
			return updated, fmt.Errorf("current protector encryption key version is %d, want %d", protected.EncryptionKeyVersion, targetEncryptionKeyVersion)
		}
		if err := r.dao.UpdateUserReencryptedEmail(ctx, record.ID, protected, updatedAt.UTC(), record.Email.EncryptionKeyVersion); err != nil {
			return updated, fmt.Errorf("saving reencrypted user email: %w", err)
		}
		updated++
	}
	return updated, nil
}

func (r *UserRepository) CountUsersWithOtherEncryptionKeyVersion(ctx context.Context, currentEncryptionKeyVersion int) (int64, error) {
	if currentEncryptionKeyVersion <= 0 {
		return 0, errors.New("current encryption key version must be positive")
	}
	count, err := r.dao.CountUsersWithOtherEncryptionKeyVersion(ctx, currentEncryptionKeyVersion)
	if err != nil {
		return 0, fmt.Errorf("counting users with legacy encryption key: %w", err)
	}
	return count, nil
}

func (r *UserRepository) PurgeAbandonedUnconfirmedUsers(ctx context.Context, createdBefore, now time.Time, limit int) (int64, error) {
	if limit <= 0 {
		return 0, application.ErrInvalidPurgeBatchSize
	}
	deleted, err := r.dao.PurgeAbandonedUnconfirmedUsers(ctx, createdBefore.UTC(), now.UTC(), limit)
	if err != nil {
		return 0, fmt.Errorf("purging abandoned unconfirmed users: %w", err)
	}
	return deleted, nil
}

func (r *UserRepository) mapUser(ctx context.Context, record UserRecord, err error, operation string) (*domain.User, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, application.ErrUserNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", operation, err)
	}
	email, err := r.protector.Unprotect(ctx, record.Email)
	if err != nil {
		return nil, fmt.Errorf("%s: unprotecting user email: %w", operation, err)
	}
	user, err := domain.RehydrateUser(record.ID, email.String(), record.ConfirmedAt)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", operation, err)
	}
	return user, nil
}

func (r *UserRepository) DeleteUser(ctx context.Context, id string) error {
	err := r.dao.DeleteUser(ctx, id)
	if err != nil {
		return fmt.Errorf("deleting user: %w", err)
	}
	return nil
}

var _ ports.UserRepository = (*UserRepository)(nil)
