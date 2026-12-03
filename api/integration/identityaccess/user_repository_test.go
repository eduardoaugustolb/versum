package identityaccess_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	identityaccessPg "github.com/eduardoaugustolb/versum/api/internal/identityaccess/adapters/postgres"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

func setupUserRepository(ctx context.Context, t *testing.T) (*identityaccessPg.UserRepository, *domain.User) {
	t.Helper()

	dbExec, pool, err := setupPostgresDBExecutor(ctx, t)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	repo := identityaccessPg.NewUserRepository(identityaccessPg.NewDAO(dbExec), testEmailProtector{})

	if err := dbExec.Exec(ctx, "DELETE FROM users WHERE id IN ($1, $2)", "test", "another-id"); err != nil {
		t.Fatal(err)
	}

	persistedUser := createTestUser(ctx, t, dbExec, "test", "test@example.com")

	t.Cleanup(func() { // executa primeiro, pois Cleanup é LIFO
		if err := dbExec.Exec(
			context.Background(),
			"DELETE FROM users WHERE id IN ($1, $2)",
			"test", "another-id",
		); err != nil {
			t.Error(err)
		}
	})

	return repo, persistedUser
}

func TestFindUserByID(t *testing.T) {
	ctx := context.Background()
	repo, persistedUser := setupUserRepository(ctx, t)

	tests := []struct {
		name          string
		userID        string
		expectedError error
		expectedUser  domain.User
	}{
		{
			name:          "find user by id",
			userID:        "test",
			expectedError: nil,
			expectedUser:  *persistedUser,
		},
		{
			name:          "find user by id not found",
			userID:        "test-not-found",
			expectedError: application.ErrUserNotFound,
			expectedUser:  domain.User{},
		},
		{
			name:          "find user by empty id",
			userID:        "",
			expectedError: domain.ErrInvalidUserID,
			expectedUser:  domain.User{},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			user, err := repo.FindUserByID(ctx, test.userID)
			if err != test.expectedError {
				t.Errorf("expected error: %v, got: %v", test.expectedError, err)
			}
			if test.expectedError != nil {
				if user != nil {
					t.Fatalf("expected nil user, got %+v", user)
				}
				return
			}

			if user == nil {
				t.Fatal("expected user, got nil")
			}
			if !reflect.DeepEqual(*user, test.expectedUser) {
				t.Errorf("expected user: %v, got: %v", test.expectedUser, user)
			}
		})
	}
}

func TestFindUserByEmail(t *testing.T) {
	ctx := context.Background()
	repo, persistedUser := setupUserRepository(ctx, t)

	tests := []struct {
		name          string
		email         domain.Email
		expectedError error
		expectedUser  domain.User
	}{
		{
			name:          "find user by email",
			email:         persistedUser.Email(),
			expectedError: nil,
			expectedUser:  *persistedUser,
		},
		{
			name: "find user by email not found",
			email: func() domain.Email {
				email, err := domain.ParseEmail("not-found@example.com")
				if err != nil {
					t.Fatal(err)
				}
				return email
			}(),
			expectedError: application.ErrUserNotFound,
			expectedUser:  domain.User{},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			user, err := repo.FindUserByEmail(ctx, test.email)
			if err != test.expectedError {
				t.Errorf("expected error: %v, got: %v", test.expectedError, err)
			}
			if test.expectedError != nil {
				if user != nil {
					t.Fatalf("expected nil user, got %+v", user)
				}
				return
			}

			if user == nil {
				t.Fatal("expected user, got nil")
			}
			if !reflect.DeepEqual(*user, test.expectedUser) {
				t.Errorf("expected user: %v, got: %v", test.expectedUser, user)
			}
		})
	}
}

func TestFindUserByEmailMigratesLookupKeyVersion(t *testing.T) {
	ctx := context.Background()
	dbExec, pool, err := setupPostgresDBExecutor(ctx, t)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	const userID = "lookup-rotation-user"
	const rawEmail = "lookup-rotation@example.com"
	if err := dbExec.Exec(ctx, "DELETE FROM users WHERE id = $1", userID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := dbExec.Exec(context.Background(), "DELETE FROM users WHERE id = $1", userID); err != nil {
			t.Error(err)
		}
	})

	if err := dbExec.Exec(
		ctx,
		`INSERT INTO users (id, email_ciphertext, email_lookup_hmac, email_encryption_key_version, email_lookup_key_version)
		 VALUES ($1, $2, $3, $4, $5)`,
		userID,
		[]byte("ciphertext:"+rawEmail),
		[]byte("lookup:v1:"+rawEmail),
		1,
		1,
	); err != nil {
		t.Fatal(err)
	}

	repo := identityaccessPg.NewUserRepository(identityaccessPg.NewDAO(dbExec), rotatingEmailProtector{})
	email, err := domain.ParseEmail(rawEmail)
	if err != nil {
		t.Fatal(err)
	}
	user, err := repo.FindUserByEmail(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	if user.ID() != userID {
		t.Fatalf("expected user %q, got %q", userID, user.ID())
	}

	var lookupHMAC []byte
	var lookupKeyVersion int
	if err := dbExec.QueryRow(ctx, "SELECT email_lookup_hmac, email_lookup_key_version FROM users WHERE id = $1", userID).Scan(&lookupHMAC, &lookupKeyVersion); err != nil {
		t.Fatal(err)
	}
	if string(lookupHMAC) != "lookup:v2:"+rawEmail || lookupKeyVersion != 2 {
		t.Fatalf("expected lookup migration to version 2, got hmac=%q version=%d", lookupHMAC, lookupKeyVersion)
	}
}

func TestCreateUser(t *testing.T) {
	ctx := context.Background()
	repo, persistedUser := setupUserRepository(ctx, t)
	anotherEmail, err := domain.ParseEmail("anotheruser@test.com")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name          string
		id            string
		email         domain.Email
		expectedError error
	}{
		{
			name:          "try create existed user",
			email:         persistedUser.Email(),
			id:            persistedUser.ID(),
			expectedError: application.ErrUserAlreadyExists,
		},
		{
			name:  "create user",
			email: anotherEmail,
			id:    "another-id",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			user, err := domain.NewUser(tc.id, tc.email.String())
			if err != nil {
				t.Fatal(err)
			}
			err = repo.CreateUser(ctx, user)
			if !errors.Is(err, tc.expectedError) {
				t.Errorf("expected error matching: %v, got: %v", tc.expectedError, err)
			}
		})
	}
}

func TestUserRepositoryConfirmUserIsIdempotentAndPurgeRespectsActiveTokens(t *testing.T) {
	ctx := t.Context()
	dbExec, pool, err := setupPostgresDBExecutor(ctx, t)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	dao := identityaccessPg.NewDAO(dbExec)
	repo := identityaccessPg.NewUserRepository(dao, testEmailProtector{})
	tokens := identityaccessPg.NewLoginTokenRepository(dao)
	createTestTermsVersion(ctx, t, dbExec, "terms-v1", "v1", true)

	confirmed := createTestUser(ctx, t, dbExec, "confirmed-user", "confirmed@example.com")
	abandonedOld := createTestUser(ctx, t, dbExec, "abandoned-old", "abandoned@example.com")
	pendingRecentToken := createTestUser(ctx, t, dbExec, "pending-active", "pending-active@example.com")

	firstConfirm := time.Date(2026, time.January, 1, 10, 0, 0, 0, time.UTC)
	secondConfirm := firstConfirm.Add(2 * time.Hour)
	if err := repo.ConfirmUser(ctx, confirmed.ID(), firstConfirm); err != nil {
		t.Fatal(err)
	}
	if err := repo.ConfirmUser(ctx, confirmed.ID(), secondConfirm); err != nil {
		t.Fatal(err)
	}
	gotConfirmed, err := repo.FindUserByID(ctx, confirmed.ID())
	if err != nil {
		t.Fatal(err)
	}
	confirmedAt, ok := gotConfirmed.ConfirmedAt()
	if !ok || !confirmedAt.Equal(firstConfirm) {
		t.Fatalf("expected original confirmedAt %v, got %v (ok=%v)", firstConfirm, confirmedAt, ok)
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	oldCreated := now.Add(-48 * time.Hour)
	for _, id := range []string{confirmed.ID(), abandonedOld.ID(), pendingRecentToken.ID()} {
		if err := dbExec.Exec(ctx, "UPDATE users SET created_at = $2 WHERE id = $1", id, oldCreated); err != nil {
			t.Fatal(err)
		}
	}

	expiredTok, err := domain.NewLoginToken("expired-tok", abandonedOld.ID(), "terms-v1", now.Add(time.Minute), now)
	if err != nil {
		t.Fatal(err)
	}
	if err := tokens.Create(ctx, expiredTok, "expired-secret"); err != nil {
		t.Fatal(err)
	}
	if err := dbExec.Exec(ctx, "UPDATE login_tokens SET created_at = $2, expires_at = $3 WHERE id = $1", expiredTok.ID(), now.Add(-2*time.Hour), now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}

	activeTok, err := domain.NewLoginToken("active-tok", pendingRecentToken.ID(), "terms-v1", now.Add(15*time.Minute), now)
	if err != nil {
		t.Fatal(err)
	}
	if err := tokens.Create(ctx, activeTok, "active-secret"); err != nil {
		t.Fatal(err)
	}

	deleted, err := repo.PurgeAbandonedUnconfirmedUsers(ctx, now.Add(-24*time.Hour), now, 10)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 1 {
		t.Fatalf("expected 1 purged abandoned user, got %d", deleted)
	}
	if _, err := repo.FindUserByID(ctx, abandonedOld.ID()); !errors.Is(err, application.ErrUserNotFound) {
		t.Fatalf("expected abandoned user deleted, got %v", err)
	}
	if _, err := repo.FindUserByID(ctx, confirmed.ID()); err != nil {
		t.Fatalf("confirmed user must be preserved: %v", err)
	}
	if _, err := repo.FindUserByID(ctx, pendingRecentToken.ID()); err != nil {
		t.Fatalf("unconfirmed user with active token must be preserved: %v", err)
	}
}
