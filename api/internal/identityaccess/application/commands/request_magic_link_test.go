package commands_test

import (
	"errors"
	"testing"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	identityports "github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/commands"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/events"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/policy"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

func activeTermsVersion(t *testing.T, id string, active bool) *domain.TermsVersion {
	t.Helper()
	terms, err := domain.NewTermsVersion(id, "v1-"+id, "Termos de Uso", "Texto dos termos "+id, time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC), active)
	if err != nil {
		t.Fatal(err)
	}
	return terms
}

func newMagicLinkDeps(users *FakeUserRepository, tokens *FakeLoginTokenRepository, terms *FakeTermsVersionRepository, outbox *FakeOutboxRepository) identityports.IdentityAccessUnitOfWork {
	if terms == nil {
		terms = &FakeTermsVersionRepository{}
	}
	return &FakeUnitOfWork{Inner: identityports.IdentityAccessUnitOfWorkRepositories{
		Users:          users,
		LoginTokens:    tokens,
		TermsVersions:  terms,
		EventPublisher: outbox,
	}}
}

func TestRequestMagicLinkUsesClockAndConfiguredTTL(t *testing.T) {
	user, err := domain.NewUser("user-1", "ana@example.com")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, time.January, 1, 10, 0, 0, 0, time.FixedZone("BRT", -3*60*60))
	users := &FakeUserRepository{
		ByID:    map[string]*domain.User{user.ID(): user},
		ByEmail: map[string]*domain.User{user.Email().String(): user},
	}
	tokens := &FakeLoginTokenRepository{}
	terms := &FakeTermsVersionRepository{ByID: map[string]*domain.TermsVersion{"terms-v1": activeTermsVersion(t, "terms-v1", true)}}
	outbox := &FakeOutboxRepository{}
	transactions := newMagicLinkDeps(users, tokens, terms, outbox)
	useCase, err := commands.NewRequestMagicLink(
		transactions,
		FakeLoginTokenGenerator{Token: "raw-token"},
		&FakeIDGenerator{IDs: []string{"ignored-user-id", "token-1", "event-1"}},
		FakeClock{NowTime: now},
		policy.DefaultMagicLinkPolicy,
		&FakeEmailRequestLimiter{Allowed: true},
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := useCase.Execute(t.Context(), user.Email(), "terms-v1"); err != nil {
		t.Fatal(err)
	}
	if tokens.Created == nil {
		t.Fatal("expected a persisted login token")
	}
	if tokens.Created.TermsVersionID() != "terms-v1" {
		t.Fatalf("expected terms version %q, got %q", "terms-v1", tokens.Created.TermsVersionID())
	}
	if len(outbox.Published) != 1 || outbox.Published[0].EventType() != events.MagicLinkRequested {
		t.Fatalf("expected magic link event, got %#v", outbox.Published)
	}
	if tokens.Created.ID() != "token-1" || tokens.CreatedSecret != "raw-token" {
		t.Fatalf("unexpected token: %+v", tokens.Created)
	}
	if outbox.Published[0].UserID() != user.ID() {
		t.Fatalf("expected event owner %q, got %q", user.ID(), outbox.Published[0].UserID())
	}
	if string(outbox.Published[0].Payload()) != `{"login_token_id":"token-1","token":"raw-token"}` {
		t.Fatalf("unexpected magic link payload: %s", outbox.Published[0].Payload())
	}
	if tokens.Created.ExpiresAt().Location() != time.UTC {
		t.Fatalf("expected UTC expiration, got %s", tokens.Created.ExpiresAt().Location())
	}
	wantExpiresAt := now.UTC().Add(15 * time.Minute)
	if !tokens.Created.ExpiresAt().Equal(wantExpiresAt) {
		t.Fatalf("expected expiration %s, got %s", wantExpiresAt, tokens.Created.ExpiresAt())
	}
	if len(terms.Acceptances) != 0 {
		t.Fatal("requesting a link must not record terms acceptance before confirmation")
	}
}

func TestNewRequestMagicLinkRejectsNonPositiveTTL(t *testing.T) {
	p := policy.DefaultMagicLinkPolicy
	p.TTL = 0
	_, err := commands.NewRequestMagicLink(nil, nil, nil, FakeClock{}, p, nil)
	if !errors.Is(err, application.ErrInvalidMagicLinkTTL) {
		t.Fatalf("expected invalid TTL error, got %v", err)
	}
}

func TestRequestMagicLinkRejectsInvalidOrInactiveTermsVersion(t *testing.T) {
	email, _ := domain.ParseEmail("ana@example.com")
	users := &FakeUserRepository{}
	tokens := &FakeLoginTokenRepository{}
	terms := &FakeTermsVersionRepository{ByID: map[string]*domain.TermsVersion{
		"terms-inactive": activeTermsVersion(t, "terms-inactive", false),
	}}
	outbox := &FakeOutboxRepository{}
	limiter := &FakeEmailRequestLimiter{Allowed: true}
	uc, err := commands.NewRequestMagicLink(
		newMagicLinkDeps(users, tokens, terms, outbox),
		FakeLoginTokenGenerator{},
		&FakeIDGenerator{IDs: []string{"user-1", "token-1"}},
		FakeClock{NowTime: time.Now()},
		policy.DefaultMagicLinkPolicy,
		limiter,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := uc.Execute(t.Context(), email, "   "); !errors.Is(err, domain.ErrInvalidTermsVersionID) {
		t.Fatalf("expected ErrInvalidTermsVersionID, got %v", err)
	}
	if limiter.Calls != 0 {
		t.Fatal("empty terms version must fail before consuming email quota")
	}
	if err := uc.Execute(t.Context(), email, "missing-terms"); !errors.Is(err, application.ErrTermsVersionNotFound) {
		t.Fatalf("expected ErrTermsVersionNotFound, got %v", err)
	}
	if err := uc.Execute(t.Context(), email, "terms-inactive"); !errors.Is(err, application.ErrTermsVersionInactive) {
		t.Fatalf("expected ErrTermsVersionInactive, got %v", err)
	}
	if users.CreateCalls != 0 || tokens.CreateCalls != 0 || len(outbox.Published) != 0 {
		t.Fatal("rejected terms version must not persist users, tokens, or events")
	}
}

func TestRequestMagicLinkUsesExistingUserAndInvalidatesPreviousTokens(t *testing.T) {
	existingUser, err := domain.NewUser("existing-user", "ana@example.com")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, time.January, 1, 10, 0, 0, 0, time.UTC)
	previousToken, err := domain.NewLoginToken("prev-token", existingUser.ID(), "terms-v1", now.Add(15*time.Minute), now)
	if err != nil {
		t.Fatal(err)
	}
	users := &FakeUserRepository{
		ByID:    map[string]*domain.User{existingUser.ID(): existingUser},
		ByEmail: map[string]*domain.User{existingUser.Email().String(): existingUser},
	}
	tokens := &FakeLoginTokenRepository{
		ByID:    map[string]*domain.LoginToken{previousToken.ID(): previousToken},
		ByToken: map[string]*domain.LoginToken{"prev-secret": previousToken},
	}
	terms := &FakeTermsVersionRepository{ByID: map[string]*domain.TermsVersion{"terms-v1": activeTermsVersion(t, "terms-v1", true)}}
	outbox := &FakeOutboxRepository{}
	useCase, err := commands.NewRequestMagicLink(
		newMagicLinkDeps(users, tokens, terms, outbox),
		FakeLoginTokenGenerator{Token: "new-secret"},
		&FakeIDGenerator{IDs: []string{"ignored-user-id", "token-2"}},
		FakeClock{NowTime: now.Add(time.Minute)},
		policy.DefaultMagicLinkPolicy,
		&FakeEmailRequestLimiter{Allowed: true},
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := useCase.Execute(t.Context(), existingUser.Email(), "terms-v1"); err != nil {
		t.Fatal(err)
	}
	if users.CreateCalls != 0 {
		t.Fatal("expected existing user not to be created again")
	}
	if !previousToken.IsInvalidated() {
		t.Fatal("previous pending token must be invalidated")
	}
	if tokens.Created == nil || tokens.Created.UserID() != existingUser.ID() || tokens.Created.IsInvalidated() {
		t.Fatalf("expected active new token for existing user %q, got %#v", existingUser.ID(), tokens.Created)
	}
}

func TestRequestMagicLinkDoesNotCreateUserFoundByPreviousLookupKey(t *testing.T) {
	existingUser, err := domain.NewUser("existing-user", "ana@example.com")
	if err != nil {
		t.Fatal(err)
	}
	users := &FakeUserRepository{
		ByID:    map[string]*domain.User{existingUser.ID(): existingUser},
		ByEmail: map[string]*domain.User{existingUser.Email().String(): existingUser},
	}
	tokens := &FakeLoginTokenRepository{}
	terms := &FakeTermsVersionRepository{ByID: map[string]*domain.TermsVersion{"terms-v1": activeTermsVersion(t, "terms-v1", true)}}
	outbox := &FakeOutboxRepository{}
	transactions := newMagicLinkDeps(users, tokens, terms, outbox)
	useCase, err := commands.NewRequestMagicLink(
		transactions,
		FakeLoginTokenGenerator{},
		&FakeIDGenerator{IDs: []string{"ignored-user-id", "token-1", "event-1"}},
		FakeClock{NowTime: time.Now()},
		policy.DefaultMagicLinkPolicy,
		&FakeEmailRequestLimiter{Allowed: true},
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := useCase.Execute(t.Context(), existingUser.Email(), "terms-v1"); err != nil {
		t.Fatal(err)
	}
	if users.CreateCalls != 0 {
		t.Fatal("expected existing user found by a previous lookup key not to be created again")
	}
	if tokens.Created == nil || tokens.Created.UserID() != existingUser.ID() {
		t.Fatalf("expected a token for existing user %q, got %#v", existingUser.ID(), tokens.Created)
	}
}

func TestRequestMagicLinkCreatesProvisionalUnconfirmedUser(t *testing.T) {
	email, err := domain.ParseEmail("novo@example.com")
	if err != nil {
		t.Fatal(err)
	}
	users := &FakeUserRepository{FindByEmailErr: application.ErrUserNotFound}
	tokens := &FakeLoginTokenRepository{}
	terms := &FakeTermsVersionRepository{ByID: map[string]*domain.TermsVersion{"terms-v1": activeTermsVersion(t, "terms-v1", true)}}
	outbox := &FakeOutboxRepository{}
	transactions := newMagicLinkDeps(users, tokens, terms, outbox)
	useCase, err := commands.NewRequestMagicLink(
		transactions,
		FakeLoginTokenGenerator{},
		&FakeIDGenerator{IDs: []string{"new-user", "token-1", "event-1"}},
		FakeClock{NowTime: time.Now()},
		policy.DefaultMagicLinkPolicy,
		&FakeEmailRequestLimiter{Allowed: true},
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := useCase.Execute(t.Context(), email, "terms-v1"); err != nil {
		t.Fatal(err)
	}
	if users.CreateCalls != 1 {
		t.Fatalf("expected one user creation, got %d", users.CreateCalls)
	}
	if users.Created[0].IsConfirmed() {
		t.Fatal("newly created user must remain unconfirmed before consuming link")
	}
	if tokens.Created == nil || tokens.Created.UserID() != "new-user" || tokens.Created.TermsVersionID() != "terms-v1" {
		t.Fatalf("expected a token for the new user, got %#v", tokens.Created)
	}
}

func TestMagicLinkQuotaAppliesWithoutHTTP(t *testing.T) {
	email, _ := domain.ParseEmail("ana@example.com")
	for _, test := range []struct {
		name       string
		allowed    bool
		limiterErr error
		want       error
	}{
		{name: "quota exhausted", want: application.ErrEmailRateLimitExceeded},
		{name: "quota unavailable", limiterErr: errors.New("cache unavailable"), want: application.ErrEmailRateLimitUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			limiter := &FakeEmailRequestLimiter{Allowed: test.allowed, Err: test.limiterErr}
			uow := &FakeUnitOfWork{}
			uc, err := commands.NewRequestMagicLink(uow, FakeLoginTokenGenerator{}, &FakeIDGenerator{}, FakeClock{}, policy.DefaultMagicLinkPolicy, limiter)
			if err != nil {
				t.Fatal(err)
			}
			if err := uc.Execute(t.Context(), email, "terms-v1"); !errors.Is(err, test.want) {
				t.Fatalf("want %v, got %v", test.want, err)
			}
			if uow.Calls != 0 {
				t.Fatal("quota failure started a transaction")
			}
		})
	}
	if _, err := commands.NewRequestMagicLink(nil, nil, nil, FakeClock{}, policy.DefaultMagicLinkPolicy, nil); !errors.Is(err, application.ErrEmailRateLimitUnavailable) {
		t.Fatal(err)
	}
}
