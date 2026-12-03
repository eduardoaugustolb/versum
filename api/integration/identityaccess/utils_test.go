package identityaccess_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/eduardoaugustolb/versum/api/integration/testdb"
	dbexec "github.com/eduardoaugustolb/versum/api/internal/database"
	"github.com/eduardoaugustolb/versum/api/internal/database/postgres"
	identityaccesspg "github.com/eduardoaugustolb/versum/api/internal/identityaccess/adapters/postgres"
	ports "github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
	"github.com/jackc/pgx/v5/pgxpool"
)

func setupPostgresDBExecutor(ctx context.Context, t *testing.T) (dbexec.Executor, *pgxpool.Pool, error) {
	t.Helper()
	pool := testdb.New(t)

	dbExec := postgres.NewPgxExecutor(pool)
	return dbExec, pool, nil
}

type testEmailProtector struct{}

func (testEmailProtector) Protect(_ context.Context, email domain.Email) (ports.ProtectedEmail, error) {
	value := email.String()
	return ports.ProtectedEmail{
		Ciphertext:           []byte("ciphertext:" + value),
		LookupHMAC:           []byte("lookup:" + value),
		EncryptionKeyVersion: 1,
		LookupKeyVersion:     1,
	}, nil
}

func (testEmailProtector) Unprotect(_ context.Context, protected ports.ProtectedEmail) (domain.Email, error) {
	return domain.ParseEmail(strings.TrimPrefix(string(protected.Ciphertext), "ciphertext:"))
}

func (testEmailProtector) LookupHMAC(_ context.Context, email domain.Email) ([]byte, error) {
	return []byte("lookup:" + email.String()), nil
}

func (testEmailProtector) LookupCandidates(_ context.Context, email domain.Email) ([]ports.LookupCandidate, error) {
	return []ports.LookupCandidate{{LookupKeyVersion: 1, LookupHMAC: []byte("lookup:" + email.String())}}, nil
}

type rotatingEmailProtector struct{}

func (rotatingEmailProtector) Protect(_ context.Context, email domain.Email) (ports.ProtectedEmail, error) {
	value := email.String()
	return ports.ProtectedEmail{
		Ciphertext:           []byte("ciphertext:" + value),
		LookupHMAC:           []byte("lookup:v2:" + value),
		EncryptionKeyVersion: 1,
		LookupKeyVersion:     2,
	}, nil
}

func (rotatingEmailProtector) Unprotect(_ context.Context, protected ports.ProtectedEmail) (domain.Email, error) {
	return domain.ParseEmail(strings.TrimPrefix(string(protected.Ciphertext), "ciphertext:"))
}

func (rotatingEmailProtector) LookupHMAC(_ context.Context, email domain.Email) ([]byte, error) {
	return []byte("lookup:v2:" + email.String()), nil
}

func (rotatingEmailProtector) LookupCandidates(_ context.Context, email domain.Email) ([]ports.LookupCandidate, error) {
	value := email.String()
	return []ports.LookupCandidate{
		{LookupKeyVersion: 2, LookupHMAC: []byte("lookup:v2:" + value)},
		{LookupKeyVersion: 1, LookupHMAC: []byte("lookup:v1:" + value)},
	}, nil
}

func createTestUser(ctx context.Context, t *testing.T, db dbexec.Executor, id, rawEmail string) *domain.User {
	t.Helper()
	user, err := domain.NewUser(id, rawEmail)
	if err != nil {
		t.Fatal(err)
	}
	if err := identityaccesspg.NewUserRepository(identityaccesspg.NewDAO(db), testEmailProtector{}).CreateUser(ctx, user); err != nil {
		t.Fatal(err)
	}
	return user
}

func createTestTermsVersion(ctx context.Context, t *testing.T, db dbexec.Executor, id, version string, active bool) *domain.TermsVersion {
	t.Helper()
	publishedAt := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	terms, err := domain.NewTermsVersion(id, version, "Termos de uso "+version, "Texto integral "+version, publishedAt, active)
	if err != nil {
		t.Fatal(err)
	}
	if err := identityaccesspg.NewTermsVersionRepository(identityaccesspg.NewDAO(db)).Create(ctx, terms); err != nil {
		t.Fatal(err)
	}
	return terms
}
