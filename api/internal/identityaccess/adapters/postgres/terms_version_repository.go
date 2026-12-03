package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	ports "github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

type TermsVersionDAO interface {
	InsertTermsVersion(ctx context.Context, id, version, title, content string, contentSHA256 []byte, publishedAt time.Time, active bool) error
	TermsVersionByID(ctx context.Context, id string) (TermsVersionRecord, error)
	InsertTermsAcceptance(ctx context.Context, userID, termsVersionID string, acceptedAt time.Time) error
	TermsAcceptancesByUserID(ctx context.Context, userID string) ([]TermsAcceptanceRecord, error)
}

type TermsVersionRepository struct{ dao TermsVersionDAO }

func NewTermsVersionRepository(dao TermsVersionDAO) *TermsVersionRepository {
	return &TermsVersionRepository{dao: dao}
}

var _ ports.TermsVersionRepository = (*TermsVersionRepository)(nil)

func (r *TermsVersionRepository) Create(ctx context.Context, version *domain.TermsVersion) error {
	if version == nil {
		return domain.ErrInvalidTermsVersionID
	}
	if err := r.dao.InsertTermsVersion(
		ctx,
		version.ID(),
		version.Version(),
		version.Title(),
		version.Content(),
		version.ContentSHA256(),
		version.PublishedAt(),
		version.IsActive(),
	); err != nil {
		if isUniqueViolation(err) {
			return application.ErrTermsVersionAlreadyExists
		}
		return fmt.Errorf("creating terms version: %w", err)
	}
	return nil
}

func (r *TermsVersionRepository) FindByID(ctx context.Context, id string) (*domain.TermsVersion, error) {
	if strings.TrimSpace(id) == "" {
		return nil, domain.ErrInvalidTermsVersionID
	}
	record, err := r.dao.TermsVersionByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, application.ErrTermsVersionNotFound
		}
		return nil, fmt.Errorf("finding terms version by id: %w", err)
	}
	version, err := domain.RehydrateTermsVersion(
		record.ID,
		record.Version,
		record.Title,
		record.Content,
		record.ContentSHA256,
		record.PublishedAt,
		record.Active,
	)
	if err != nil {
		return nil, fmt.Errorf("finding terms version by id: %w", err)
	}
	return version, nil
}

func (r *TermsVersionRepository) RecordAcceptance(ctx context.Context, userID, termsVersionID string, acceptedAt time.Time) error {
	if strings.TrimSpace(userID) == "" {
		return domain.ErrInvalidTermsAcceptanceUserID
	}
	if strings.TrimSpace(termsVersionID) == "" {
		return domain.ErrInvalidTermsVersionID
	}
	if acceptedAt.IsZero() {
		return domain.ErrInvalidTermsAcceptanceTime
	}
	if err := r.dao.InsertTermsAcceptance(ctx, userID, termsVersionID, acceptedAt.UTC()); err != nil {
		return fmt.Errorf("recording terms acceptance: %w", err)
	}
	return nil
}

func (r *TermsVersionRepository) ListAcceptancesByUserID(ctx context.Context, userID string) ([]ports.TermsAcceptance, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, domain.ErrInvalidUserID
	}
	records, err := r.dao.TermsAcceptancesByUserID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("listing terms acceptances: %w", err)
	}
	acceptances := make([]ports.TermsAcceptance, 0, len(records))
	for _, record := range records {
		acceptances = append(acceptances, ports.TermsAcceptance{
			UserID:         record.UserID,
			TermsVersionID: record.TermsVersionID,
			AcceptedAt:     record.AcceptedAt.UTC(),
		})
	}
	return acceptances, nil
}
