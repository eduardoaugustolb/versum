package postgres_test

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	dbexec "github.com/eduardoaugustolb/versum/api/internal/database"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/adapters/postgres"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
	"github.com/jackc/pgx/v5"
)

type loginTokenRow struct {
	id, userID, termsVersionID string
	expiresAt                  time.Time
	consumedAt, invalidatedAt  *time.Time
}

func (r loginTokenRow) Scan(destinations ...any) error {
	*destinations[0].(*string) = r.id
	*destinations[1].(*string) = r.userID
	*destinations[2].(*string) = r.termsVersionID
	*destinations[3].(*time.Time) = r.expiresAt
	*destinations[4].(**time.Time) = r.consumedAt
	*destinations[5].(**time.Time) = r.invalidatedAt
	return nil
}

func TestLoginTokenRepositoryHashesSecretForCreateAndLookup(t *testing.T) {
	now := time.Now().UTC()
	token, err := domain.NewLoginToken("token-1", "user-1", "terms-v1", now.Add(time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	db := &lookupExecutor{}
	repo := postgres.NewLoginTokenRepository(postgres.NewDAO(db))
	if err := repo.Create(t.Context(), token, "secret"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.FindByToken(t.Context(), "secret"); !errors.Is(err, application.ErrLoginTokenNotFound) {
		t.Fatal(err)
	}
	want := sha256.Sum256([]byte("secret"))
	if !bytes.Equal(db.execArgs[0][1].([]byte), want[:]) || !bytes.Equal(db.queryArgs[0][0].([]byte), want[:]) {
		t.Fatal("creation and lookup must use the SHA-256 digest")
	}
}

func TestLoginTokenRepositoryRejectsEmptySecret(t *testing.T) {
	repo := postgres.NewLoginTokenRepository(postgres.NewDAO(&lookupExecutor{}))
	if err := repo.Create(t.Context(), nil, ""); !errors.Is(err, application.ErrInvalidLoginTokenSecret) {
		t.Fatal(err)
	}
	if _, err := repo.FindByToken(t.Context(), ""); !errors.Is(err, application.ErrInvalidLoginTokenSecret) {
		t.Fatal(err)
	}
}

func TestLoginTokenRepositoryRejectsDuplicateAndInvalidatedConsumption(t *testing.T) {
	now := time.Now().UTC()
	token, err := domain.NewLoginToken("token-1", "user-1", "terms-v1", now.Add(time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if err := token.Consume(now); err != nil {
		t.Fatal(err)
	}
	repo := postgres.NewLoginTokenRepository(postgres.NewDAO(userRepositoryExecutor{row: errorRow{err: pgx.ErrNoRows}}))
	if err := repo.Save(t.Context(), token); !errors.Is(err, domain.ErrLoginTokenAlreadyConsumed) {
		t.Fatal(err)
	}

	invAt := now.Add(-time.Minute)
	executor := &lookupExecutor{rows: []dbexec.Row{
		errorRow{err: pgx.ErrNoRows},
		loginTokenRow{
			id:             token.ID(),
			userID:         token.UserID(),
			termsVersionID: token.TermsVersionID(),
			expiresAt:      token.ExpiresAt(),
			invalidatedAt:  &invAt,
		},
	}}
	invRepo := postgres.NewLoginTokenRepository(postgres.NewDAO(executor))
	if err := invRepo.Save(t.Context(), token); !errors.Is(err, domain.ErrLoginTokenInvalidated) {
		t.Fatalf("expected ErrLoginTokenInvalidated, got %v", err)
	}
}

func TestLoginTokenRepositoryInvalidatePendingValidation(t *testing.T) {
	repo := postgres.NewLoginTokenRepository(postgres.NewDAO(&lookupExecutor{}))
	if err := repo.InvalidatePendingByUserID(t.Context(), "", time.Now()); !errors.Is(err, domain.ErrInvalidLoginTokenUserID) {
		t.Fatalf("expected ErrInvalidLoginTokenUserID, got %v", err)
	}
	if err := repo.InvalidatePendingByUserID(t.Context(), "user-1", time.Time{}); !errors.Is(err, domain.ErrInvalidLoginTokenInvalidatedAt) {
		t.Fatalf("expected ErrInvalidLoginTokenInvalidatedAt, got %v", err)
	}
}
