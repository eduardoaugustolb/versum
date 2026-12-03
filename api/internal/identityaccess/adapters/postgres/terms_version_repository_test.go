package postgres_test

import (
	"errors"
	"testing"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/adapters/postgres"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestTermsVersionRepositoryTranslationsAndValidation(t *testing.T) {
	now := time.Now().UTC()
	terms, err := domain.NewTermsVersion("terms-v1", "v1", "Termos de uso", "Conteudo dos termos", now, true)
	if err != nil {
		t.Fatal(err)
	}

	dupRepo := postgres.NewTermsVersionRepository(postgres.NewDAO(userRepositoryExecutor{execErr: &pgconn.PgError{Code: uniqueViolationCode}}))
	if err := dupRepo.Create(t.Context(), terms); !errors.Is(err, application.ErrTermsVersionAlreadyExists) {
		t.Fatalf("expected ErrTermsVersionAlreadyExists, got %v", err)
	}

	missingRepo := postgres.NewTermsVersionRepository(postgres.NewDAO(userRepositoryExecutor{row: errorRow{err: pgx.ErrNoRows}}))
	if _, err := missingRepo.FindByID(t.Context(), "missing"); !errors.Is(err, application.ErrTermsVersionNotFound) {
		t.Fatalf("expected ErrTermsVersionNotFound, got %v", err)
	}
	if _, err := missingRepo.FindByID(t.Context(), "  "); !errors.Is(err, domain.ErrInvalidTermsVersionID) {
		t.Fatalf("expected ErrInvalidTermsVersionID, got %v", err)
	}
	if err := missingRepo.RecordAcceptance(t.Context(), "", "terms-v1", now); !errors.Is(err, domain.ErrInvalidTermsAcceptanceUserID) {
		t.Fatalf("expected ErrInvalidTermsAcceptanceUserID, got %v", err)
	}
	if err := missingRepo.RecordAcceptance(t.Context(), "user-1", "", now); !errors.Is(err, domain.ErrInvalidTermsVersionID) {
		t.Fatalf("expected ErrInvalidTermsVersionID, got %v", err)
	}
	if err := missingRepo.RecordAcceptance(t.Context(), "user-1", "terms-v1", time.Time{}); !errors.Is(err, domain.ErrInvalidTermsAcceptanceTime) {
		t.Fatalf("expected ErrInvalidTermsAcceptanceTime, got %v", err)
	}
}
