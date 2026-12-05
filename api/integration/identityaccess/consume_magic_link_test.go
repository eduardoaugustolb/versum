package identityaccess_test

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/clock"
	"github.com/eduardoaugustolb/versum/api/internal/id"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/adapters/cryptography"
	identitypg "github.com/eduardoaugustolb/versum/api/internal/identityaccess/adapters/postgres"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/commands"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

type fixedSessionID struct{ value string }

func (g fixedSessionID) Generate() string { return g.value }

func TestConsumeMagicLinkActivatesUserAcceptsTermsPersistsSessionAndRejectsReuse(t *testing.T) {
	ctx := t.Context()
	sessions, db, _, user := setupSessionRepository(ctx, t)
	wantTerms := createTestTermsVersion(ctx, t, db, "terms-v1", "v1", true)
	tokens := identitypg.NewLoginTokenRepository(identitypg.NewDAO(db))
	termsRepo := identitypg.NewTermsVersionRepository(identitypg.NewDAO(db))
	usersRepo := identitypg.NewUserRepository(identitypg.NewDAO(db), testEmailProtector{})

	token := newLoginToken(t, "consume-link", user.ID())
	if err := tokens.Create(ctx, token, "link-secret"); err != nil {
		t.Fatal(err)
	}
	uc, err := commands.NewConsumeMagicLink(identitypg.NewUnitOfWork(db, testEmailProtector{}, nil, id.UUIDGenerator{}), cryptography.RandomTokenGenerator{}, id.UUIDGenerator{}, clock.SystemClock{}, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	got, err := uc.Execute(ctx, "link-secret", "2001:db8::1", "integration-browser")
	if err != nil {
		t.Fatal(err)
	}
	confirmedUser, err := usersRepo.FindUserByID(ctx, user.ID())
	if err != nil {
		t.Fatal(err)
	}
	if !confirmedUser.IsConfirmed() {
		t.Fatal("consuming link must activate provisional user")
	}
	firstConfirmedAt, _ := confirmedUser.ConfirmedAt()

	acceptances, err := termsRepo.ListAcceptancesByUserID(ctx, user.ID())
	if err != nil {
		t.Fatal(err)
	}
	if len(acceptances) != 1 || acceptances[0].TermsVersionID != wantTerms.ID() {
		t.Fatalf("expected acceptance for %q, got %+v", wantTerms.ID(), acceptances)
	}
	recoveredTerms, err := termsRepo.FindByID(ctx, acceptances[0].TermsVersionID)
	if err != nil {
		t.Fatal(err)
	}
	if recoveredTerms.Content() != wantTerms.Content() || !bytes.Equal(recoveredTerms.ContentSHA256(), wantTerms.ContentSHA256()) {
		t.Fatal("accepted terms version must remain recoverable")
	}

	persisted, err := sessions.FindSessionBySecret(ctx, got.Secret)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.ID() != got.Session.ID() || persisted.FamilyID() != got.Session.FamilyID() || persisted.UserID() != user.ID() || persisted.IPAddress() != "2001:db8::1" || persisted.UserAgent() != "integration-browser" || !persisted.IsValidAt(time.Now()) {
		t.Fatal("session was not fully persisted")
	}
	var digest []byte
	if err := db.QueryRow(ctx, "SELECT secret_hash FROM sessions WHERE id = $1", persisted.ID()).Scan(&digest); err != nil {
		t.Fatal(err)
	}
	want := sha256.Sum256([]byte(got.Secret))
	if !bytes.Equal(digest, want[:]) {
		t.Fatal("session secret must only be stored as a digest")
	}
	consumed, err := tokens.FindByID(ctx, token.ID())
	if err != nil {
		t.Fatal(err)
	}
	if !consumed.IsConsumed() {
		t.Fatal("token consumption was not committed")
	}
	if result, err := uc.Execute(ctx, "link-secret", "", ""); result != nil || !errors.Is(err, domain.ErrLoginTokenAlreadyConsumed) {
		t.Fatalf("expected consumed-token error: %v", err)
	}
	// Re-login for an already confirmed user preserves original confirmed_at and idempotent acceptance.
	secondToken := newLoginToken(t, "second-link", user.ID())
	if err := tokens.Create(ctx, secondToken, "second-secret"); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.Execute(ctx, "second-secret", "", ""); err != nil {
		t.Fatal(err)
	}
	reloadedUser, err := usersRepo.FindUserByID(ctx, user.ID())
	if err != nil {
		t.Fatal(err)
	}
	secondConfirmedAt, _ := reloadedUser.ConfirmedAt()
	if !secondConfirmedAt.Equal(firstConfirmedAt) {
		t.Fatalf("re-login changed original confirmed_at: %v vs %v", secondConfirmedAt, firstConfirmedAt)
	}
	acceptancesAfter, err := termsRepo.ListAcceptancesByUserID(ctx, user.ID())
	if err != nil {
		t.Fatal(err)
	}
	if len(acceptancesAfter) != 1 {
		t.Fatalf("expected idempotent single acceptance for same terms version, got %d", len(acceptancesAfter))
	}

	all, err := sessions.ListSessionsByUserID(ctx, user.ID())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 {
		t.Fatalf("expected 2 sessions after second valid login, got %d", len(all))
	}
}

func TestConsumeMagicLinkRollsBackTokenConfirmationAndAcceptanceOnSessionConflict(t *testing.T) {
	ctx := t.Context()
	sessions, db, _, user := setupSessionRepository(ctx, t)
	createTestTermsVersion(ctx, t, db, "terms-v1", "v1", true)
	existing := newSession(t, "existing-session", user.ID())
	if err := sessions.CreateSession(ctx, existing, "existing-secret"); err != nil {
		t.Fatal(err)
	}
	tokens := identitypg.NewLoginTokenRepository(identitypg.NewDAO(db))
	usersRepo := identitypg.NewUserRepository(identitypg.NewDAO(db), testEmailProtector{})
	termsRepo := identitypg.NewTermsVersionRepository(identitypg.NewDAO(db))
	token := newLoginToken(t, "rollback-link", user.ID())
	if err := tokens.Create(ctx, token, "link-secret"); err != nil {
		t.Fatal(err)
	}
	uc, err := commands.NewConsumeMagicLink(identitypg.NewUnitOfWork(db, testEmailProtector{}, nil, id.UUIDGenerator{}), cryptography.RandomTokenGenerator{}, fixedSessionID{value: existing.ID()}, clock.SystemClock{}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if result, err := uc.Execute(ctx, "link-secret", "", ""); result != nil || !errors.Is(err, application.ErrSessionAlreadyExists) {
		t.Fatalf("expected session conflict: %v", err)
	}
	restored, err := tokens.FindByID(ctx, token.ID())
	if err != nil {
		t.Fatal(err)
	}
	if restored.IsConsumed() {
		t.Fatal("failed session creation must roll back consumption")
	}
	unconfirmedUser, err := usersRepo.FindUserByID(ctx, user.ID())
	if err != nil || unconfirmedUser.IsConfirmed() {
		t.Fatalf("rollback must leave user unconfirmed: %+v, err=%v", unconfirmedUser, err)
	}
	acceptances, err := termsRepo.ListAcceptancesByUserID(ctx, user.ID())
	if err != nil || len(acceptances) != 0 {
		t.Fatalf("rollback must leave zero acceptances: %+v, err=%v", acceptances, err)
	}
	all, err := sessions.ListSessionsByUserID(ctx, user.ID())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 {
		t.Fatal("rollback left an extra session")
	}
	// The same link remains usable after the failed transaction.
	retry, err := commands.NewConsumeMagicLink(identitypg.NewUnitOfWork(db, testEmailProtector{}, nil, id.UUIDGenerator{}), cryptography.RandomTokenGenerator{}, id.UUIDGenerator{}, clock.SystemClock{}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := retry.Execute(ctx, "link-secret", "", ""); err != nil {
		t.Fatal(err)
	}
}

func TestConsumeMagicLinkConcurrentConsumptionIssuesOneSession(t *testing.T) {
	ctx := t.Context()
	sessions, db, _, user := setupSessionRepository(ctx, t)
	createTestTermsVersion(ctx, t, db, "terms-v1", "v1", true)
	tokens := identitypg.NewLoginTokenRepository(identitypg.NewDAO(db))
	token := newLoginToken(t, "concurrent-link", user.ID())
	if err := tokens.Create(ctx, token, "link-secret"); err != nil {
		t.Fatal(err)
	}
	uc, err := commands.NewConsumeMagicLink(identitypg.NewUnitOfWork(db, testEmailProtector{}, nil, id.UUIDGenerator{}), cryptography.RandomTokenGenerator{}, id.UUIDGenerator{}, clock.SystemClock{}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for range 2 {
		go func() { <-start; _, err := uc.Execute(ctx, "link-secret", "", ""); results <- err }()
	}
	close(start)
	first, second := <-results, <-results
	if !(first == nil && errors.Is(second, domain.ErrLoginTokenAlreadyConsumed) || second == nil && errors.Is(first, domain.ErrLoginTokenAlreadyConsumed)) {
		t.Fatalf("expected one success and one consumed-token error: %v, %v", first, second)
	}
	all, err := sessions.ListSessionsByUserID(ctx, user.ID())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 {
		t.Fatalf("expected one session, got %d", len(all))
	}
}

func TestConsumeMagicLinkRejectsExpiredInvalidatedAndMissingTokens(t *testing.T) {
	ctx := t.Context()
	sessions, db, _, user := setupSessionRepository(ctx, t)
	createTestTermsVersion(ctx, t, db, "terms-v1", "v1", true)
	tokens := identitypg.NewLoginTokenRepository(identitypg.NewDAO(db))
	token := newLoginToken(t, "expired-link", user.ID())
	if err := tokens.Create(ctx, token, "expired-secret"); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(ctx, "UPDATE login_tokens SET created_at = $2, expires_at = $3 WHERE id = $1", token.ID(), time.Now().Add(-2*time.Hour), time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	otherUser := createTestUser(ctx, t, db, "invalidated-user", "invalidated@example.com")
	invalidatedToken := newLoginToken(t, "invalidated-link", otherUser.ID())
	if err := tokens.Create(ctx, invalidatedToken, "invalidated-secret"); err != nil {
		t.Fatal(err)
	}
	if err := tokens.InvalidatePendingByUserID(ctx, otherUser.ID(), time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	uc, err := commands.NewConsumeMagicLink(identitypg.NewUnitOfWork(db, testEmailProtector{}, nil, id.UUIDGenerator{}), cryptography.RandomTokenGenerator{}, id.UUIDGenerator{}, clock.SystemClock{}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		secret string
		want   error
	}{
		{"expired-secret", domain.ErrLoginTokenExpired},
		{"invalidated-secret", domain.ErrLoginTokenInvalidated},
		{"missing", application.ErrLoginTokenNotFound},
	} {
		if got, err := uc.Execute(ctx, tt.secret, "", ""); got != nil || !errors.Is(err, tt.want) {
			t.Fatalf("%s: want %v, got %v", tt.secret, tt.want, err)
		}
	}
	all, err := sessions.ListSessionsByUserID(ctx, user.ID())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 0 {
		t.Fatal("invalid links must not issue sessions")
	}
	unchanged, err := tokens.FindByID(ctx, token.ID())
	if err != nil {
		t.Fatal(err)
	}
	if unchanged.IsConsumed() {
		t.Fatal("expired token must remain unconsumed")
	}
}
