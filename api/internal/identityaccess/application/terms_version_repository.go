package application

import (
	"context"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

type TermsAcceptance struct {
	UserID         string
	TermsVersionID string
	AcceptedAt     time.Time
}

// TermsVersionRepository persists recoverable access-terms versions and contractual acceptances.
type TermsVersionRepository interface {
	Create(ctx context.Context, version *domain.TermsVersion) error
	FindByID(ctx context.Context, id string) (*domain.TermsVersion, error)
	RecordAcceptance(ctx context.Context, userID, termsVersionID string, acceptedAt time.Time) error
	ListAcceptancesByUserID(ctx context.Context, userID string) ([]TermsAcceptance, error)
}
