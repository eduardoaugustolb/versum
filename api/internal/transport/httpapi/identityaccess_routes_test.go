package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	miniredis "github.com/alicebob/miniredis/v2"
	"github.com/eduardoaugustolb/versum/api/internal/cache"
	redisadapter "github.com/eduardoaugustolb/versum/api/internal/cache/redis"
	catalogports "github.com/eduardoaugustolb/versum/api/internal/catalog/application"
	catalogqueries "github.com/eduardoaugustolb/versum/api/internal/catalog/application/queries"
	"github.com/eduardoaugustolb/versum/api/internal/clock"
	"github.com/eduardoaugustolb/versum/api/internal/health"
	identitycache "github.com/eduardoaugustolb/versum/api/internal/identityaccess/adapters/cache"
	identityapplication "github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	identitycommands "github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/commands"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/policy"
	identitydomain "github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
	outboxdomain "github.com/eduardoaugustolb/versum/api/internal/outboxevent/domain"
	"github.com/eduardoaugustolb/versum/api/internal/transport/httpapi"
	identityhttp "github.com/eduardoaugustolb/versum/api/internal/transport/httpapi/identityaccess"
	redisclient "github.com/redis/go-redis/v9"
)

type identityUserRepository struct {
	users      map[string]*identitydomain.User
	byEmail    map[string]*identitydomain.User
	created    []*identitydomain.User
	findIDErr  error
	findErr    error
	createErr  error
	deleteErr  error
}

func (r *identityUserRepository) DeleteUser(_ context.Context, id string) error {
	if r.deleteErr != nil {
		return r.deleteErr
	}
	user, ok := r.users[id]
	if !ok {
		return identityapplication.ErrUserNotFound
	}
	delete(r.users, id)
	delete(r.byEmail, user.Email().String())
	return nil
}

func (r *identityUserRepository) CreateUser(_ context.Context, user *identitydomain.User) error {
	if r.createErr != nil {
		return r.createErr
	}
	if r.users == nil {
		r.users = map[string]*identitydomain.User{}
	}
	if r.byEmail == nil {
		r.byEmail = map[string]*identitydomain.User{}
	}
	r.users[user.ID()] = user
	r.byEmail[user.Email().String()] = user
	r.created = append(r.created, user)
	return nil
}

func (r *identityUserRepository) FindUserByID(_ context.Context, id string) (*identitydomain.User, error) {
	if r.findIDErr != nil {
		return nil, r.findIDErr
	}
	if user, ok := r.users[id]; ok {
		return user, nil
	}
	return nil, identityapplication.ErrUserNotFound
}

func (r *identityUserRepository) FindUserByEmail(_ context.Context, email identitydomain.Email) (*identitydomain.User, error) {
	if r.findErr != nil {
		return nil, r.findErr
	}
	if user, ok := r.byEmail[email.String()]; ok {
		return user, nil
	}
	return nil, identityapplication.ErrUserNotFound
}

func (r *identityUserRepository) LockUserByID(_ context.Context, id string) error {
	if _, ok := r.users[id]; !ok {
		return identityapplication.ErrUserNotFound
	}
	return nil
}

func (r *identityUserRepository) ConfirmUser(_ context.Context, id string, confirmedAt time.Time) error {
	user, ok := r.users[id]
	if !ok {
		return identityapplication.ErrUserNotFound
	}
	return user.Confirm(confirmedAt)
}

func (r *identityUserRepository) UpdateUserEmail(_ context.Context, userID string, newEmail identitydomain.Email, _ time.Time) error {
	user, ok := r.users[userID]
	if !ok {
		return identityapplication.ErrUserNotFound
	}
	delete(r.byEmail, user.Email().String())
	var confirmedAt *time.Time
	if at, ok := user.ConfirmedAt(); ok {
		confirmedAt = &at
	}
	updated, err := identitydomain.RehydrateUser(user.ID(), newEmail.String(), confirmedAt)
	if err != nil {
		return err
	}
	r.users[userID] = updated
	r.byEmail[newEmail.String()] = updated
	return nil
}

func (r *identityUserRepository) ReencryptUserEmailsBatch(context.Context, int, int, time.Time) (int64, error) {
	return 0, nil
}
func (r *identityUserRepository) CountUsersWithOtherEncryptionKeyVersion(context.Context, int) (int64, error) {
	return 0, nil
}
func (r *identityUserRepository) PurgeAbandonedUnconfirmedUsers(context.Context, time.Time, time.Time, int) (int64, error) {
	return 0, nil
}

type identityLoginTokenRepository struct {
	tokens   []*identitydomain.LoginToken
	byID     map[string]*identitydomain.LoginToken
	bySecret map[string]*identitydomain.LoginToken
}

func (r *identityLoginTokenRepository) Create(_ context.Context, token *identitydomain.LoginToken, secret string) error {
	r.tokens = append(r.tokens, token)
	if r.byID == nil {
		r.byID = map[string]*identitydomain.LoginToken{}
	}
	if r.bySecret == nil {
		r.bySecret = map[string]*identitydomain.LoginToken{}
	}
	r.byID[token.ID()] = token
	r.bySecret[secret] = token
	return nil
}
func (r *identityLoginTokenRepository) FindByID(_ context.Context, id string) (*identitydomain.LoginToken, error) {
	if tok, ok := r.byID[id]; ok {
		return tok, nil
	}
	return nil, identityapplication.ErrLoginTokenNotFound
}
func (r *identityLoginTokenRepository) FindByToken(_ context.Context, secret string) (*identitydomain.LoginToken, error) {
	if tok, ok := r.bySecret[secret]; ok {
		return tok, nil
	}
	return nil, identityapplication.ErrLoginTokenNotFound
}
func (r *identityLoginTokenRepository) InvalidatePendingByUserID(_ context.Context, userID string, at time.Time) error {
	for _, token := range r.tokens {
		if token.UserID() == userID && !token.IsConsumed() && !token.IsInvalidated() {
			if err := token.Invalidate(at); err != nil {
				return err
			}
		}
	}
	return nil
}
func (r *identityLoginTokenRepository) Save(context.Context, *identitydomain.LoginToken) error {
	return nil
}
func (r *identityLoginTokenRepository) PurgeTerminalTokens(context.Context, time.Time, int) (int64, error) {
	return 0, nil
}

type identityEmailChangeTokenRepository struct {
	byID     map[string]*identitydomain.EmailChangeToken
	bySecret map[string]*identitydomain.EmailChangeToken
}

func (r *identityEmailChangeTokenRepository) Create(_ context.Context, tok *identitydomain.EmailChangeToken, secret string) error {
	if r.byID == nil {
		r.byID = map[string]*identitydomain.EmailChangeToken{}
	}
	if r.bySecret == nil {
		r.bySecret = map[string]*identitydomain.EmailChangeToken{}
	}
	r.byID[tok.ID()] = tok
	r.bySecret[secret] = tok
	return nil
}
func (r *identityEmailChangeTokenRepository) FindByID(_ context.Context, id string) (*identitydomain.EmailChangeToken, error) {
	if tok, ok := r.byID[id]; ok {
		return tok, nil
	}
	return nil, identityapplication.ErrEmailChangeTokenNotFound
}
func (r *identityEmailChangeTokenRepository) FindByToken(_ context.Context, secret string) (*identitydomain.EmailChangeToken, error) {
	if tok, ok := r.bySecret[secret]; ok {
		return tok, nil
	}
	return nil, identityapplication.ErrEmailChangeTokenNotFound
}
func (r *identityEmailChangeTokenRepository) InvalidatePendingByUserID(_ context.Context, userID string, at time.Time) error {
	for _, tok := range r.byID {
		if tok.UserID() == userID && !tok.IsConsumed() && !tok.IsInvalidated() {
			_ = tok.Invalidate(at)
		}
	}
	return nil
}
func (r *identityEmailChangeTokenRepository) Save(context.Context, *identitydomain.EmailChangeToken) error {
	return nil
}
func (r *identityEmailChangeTokenRepository) PurgeTerminalTokens(context.Context, time.Time, int) (int64, error) {
	return 0, nil
}

type identityTermsVersionRepository struct {
	versions    map[string]*identitydomain.TermsVersion
	acceptances []identityapplication.TermsAcceptance
}

func newIdentityTermsVersionRepository(t *testing.T) *identityTermsVersionRepository {
	t.Helper()
	publishedAt := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	active, err := identitydomain.NewTermsVersion("terms-v1", "v1", "Termos de uso", "Texto dos termos v1", publishedAt, true)
	if err != nil {
		t.Fatal(err)
	}
	inactive, err := identitydomain.NewTermsVersion("terms-inactive", "v0", "Termos antigos", "Texto antigo", publishedAt, false)
	if err != nil {
		t.Fatal(err)
	}
	return &identityTermsVersionRepository{
		versions: map[string]*identitydomain.TermsVersion{
			active.ID():   active,
			inactive.ID(): inactive,
		},
	}
}

func (r *identityTermsVersionRepository) Create(_ context.Context, version *identitydomain.TermsVersion) error {
	r.versions[version.ID()] = version
	return nil
}

func (r *identityTermsVersionRepository) FindByID(_ context.Context, id string) (*identitydomain.TermsVersion, error) {
	if version, ok := r.versions[id]; ok {
		return version, nil
	}
	return nil, identityapplication.ErrTermsVersionNotFound
}

func (r *identityTermsVersionRepository) RecordAcceptance(_ context.Context, userID, termsVersionID string, at time.Time) error {
	r.acceptances = append(r.acceptances, identityapplication.TermsAcceptance{
		UserID:         userID,
		TermsVersionID: termsVersionID,
		AcceptedAt:     at,
	})
	return nil
}

func (r *identityTermsVersionRepository) ListAcceptancesByUserID(_ context.Context, userID string) ([]identityapplication.TermsAcceptance, error) {
	var out []identityapplication.TermsAcceptance
	for _, a := range r.acceptances {
		if a.UserID == userID {
			out = append(out, a)
		}
	}
	return out, nil
}

type identitySessionRepository struct {
	byID       map[string]*identitydomain.Session
	bySecret   map[string]*identitydomain.Session
	findSecErr error
}

func (r *identitySessionRepository) CreateSession(_ context.Context, s *identitydomain.Session, secret string) error {
	if r.byID == nil {
		r.byID = map[string]*identitydomain.Session{}
	}
	if r.bySecret == nil {
		r.bySecret = map[string]*identitydomain.Session{}
	}
	r.byID[s.ID()] = s
	r.bySecret[secret] = s
	return nil
}
func (r *identitySessionRepository) FindSessionByID(_ context.Context, id string) (*identitydomain.Session, error) {
	if s, ok := r.byID[id]; ok {
		return s, nil
	}
	return nil, identityapplication.ErrSessionNotFound
}
func (r *identitySessionRepository) FindSessionBySecret(_ context.Context, secret string) (*identitydomain.Session, error) {
	if r.findSecErr != nil {
		return nil, r.findSecErr
	}
	if s, ok := r.bySecret[secret]; ok {
		return s, nil
	}
	return nil, identityapplication.ErrSessionNotFound
}
func (r *identitySessionRepository) ListSessionsByUserID(_ context.Context, userID string) ([]identitydomain.Session, error) {
	var out []identitydomain.Session
	for _, s := range r.byID {
		if s.UserID() == userID {
			out = append(out, *s)
		}
	}
	return out, nil
}
func (r *identitySessionRepository) RevokeSession(_ context.Context, id string, at *time.Time) error {
	if s, ok := r.byID[id]; ok && at != nil {
		return s.Revoke(*at)
	}
	return nil
}
func (r *identitySessionRepository) RevokeAllSessions(_ context.Context, userID string, at *time.Time) error {
	for _, s := range r.byID {
		if s.UserID() == userID && at != nil {
			_ = s.Revoke(*at)
		}
	}
	return nil
}
func (r *identitySessionRepository) LockSessionsByUserID(context.Context, string) error { return nil }
func (r *identitySessionRepository) SaveRotation(context.Context, *identitydomain.Session) error {
	return nil
}
func (r *identitySessionRepository) RevokeSessionFamily(_ context.Context, userID, familyID string, at time.Time) error {
	for _, s := range r.byID {
		if s.UserID() == userID && s.FamilyID() == familyID {
			_ = s.Revoke(at)
		}
	}
	return nil
}
func (r *identitySessionRepository) SaveUsage(context.Context, *identitydomain.Session) error {
	return nil
}
func (r *identitySessionRepository) PurgeTerminalSessions(context.Context, time.Time, int) (int64, error) {
	return 0, nil
}

type identityOutboxRepository struct {
	event *outboxdomain.Event
}

func (r *identityOutboxRepository) Publish(_ context.Context, event *outboxdomain.Event) error {
	r.event = event
	return nil
}
func (r *identityOutboxRepository) PublishMagicLinkRequested(context.Context, string, string, string) error {
	return nil
}
func (r *identityOutboxRepository) PublishEmailChangeRequested(context.Context, string, string, string) error {
	return nil
}

type identityUnitOfWork struct {
	repositories identityapplication.IdentityAccessUnitOfWorkRepositories
	called       bool
}

func (u *identityUnitOfWork) WithinTransaction(ctx context.Context, fn func(identityapplication.IdentityAccessUnitOfWorkRepositories) error) error {
	u.called = true
	return fn(u.repositories)
}

type identityTokenGenerator struct{ next int }

func (g *identityTokenGenerator) GenerateLoginToken() (string, error) {
	g.next++
	return fmt.Sprintf("raw-token-%d", g.next), nil
}
func (g *identityTokenGenerator) GenerateSessionSecret() (string, error) {
	g.next++
	return fmt.Sprintf("session-secret-%d", g.next), nil
}

type identityIDGenerator struct{ next int }

func (g *identityIDGenerator) Generate() string {
	g.next++
	return fmt.Sprintf("id-%d", g.next)
}

type identityClock struct{ now time.Time }

func (c identityClock) Now() time.Time {
	if c.now.IsZero() {
		return time.Date(2026, time.January, 1, 10, 0, 0, 0, time.UTC)
	}
	return c.now
}

var _ clock.Clock = identityClock{}

type identityHarness struct {
	users    *identityUserRepository
	tokens   *identityLoginTokenRepository
	ecTokens *identityEmailChangeTokenRepository
	sessions *identitySessionRepository
	terms    *identityTermsVersionRepository
	handler  http.Handler
}

func newIdentityAccessHandler(t *testing.T) (*httptest.ResponseRecorder, http.Handler) {
	t.Helper()
	redisServer := miniredis.RunT(t)
	redisClient := redisclient.NewClient(&redisclient.Options{Addr: redisServer.Addr()})
	t.Cleanup(func() { _ = redisClient.Close() })

	return identityAccessHandlerWithCache(t, redisadapter.NewRedisCache(redisClient))
}

func identityAccessHandlerWithCache(t *testing.T, store cache.Cache) (*httptest.ResponseRecorder, http.Handler) {
	t.Helper()
	h := newIdentityHarness(t, store, nil, nil, identityhttp.SessionCookieConfig{})
	return httptest.NewRecorder(), h.handler
}

func identityAccessHandlerWithDeps(t *testing.T, store cache.Cache) (*identityUserRepository, http.Handler, *identityLoginTokenRepository) {
	t.Helper()
	h := newIdentityHarness(t, store, nil, nil, identityhttp.SessionCookieConfig{})
	return h.users, h.handler, h.tokens
}

func newIdentityHarness(
	t *testing.T,
	store cache.Cache,
	trustedProxies []netip.Prefix,
	allowedOrigins []string,
	cookieCfg identityhttp.SessionCookieConfig,
) *identityHarness {
	t.Helper()
	users := &identityUserRepository{}
	tokens := &identityLoginTokenRepository{}
	ecTokens := &identityEmailChangeTokenRepository{}
	sessions := &identitySessionRepository{}
	terms := newIdentityTermsVersionRepository(t)
	outbox := &identityOutboxRepository{}
	uow := &identityUnitOfWork{repositories: identityapplication.IdentityAccessUnitOfWorkRepositories{
		Users:             users,
		LoginTokens:       tokens,
		EmailChangeTokens: ecTokens,
		Sessions:          sessions,
		TermsVersions:     terms,
		EventPublisher:    outbox,
	}}
	clk := identityClock{}
	tokGen := &identityTokenGenerator{}
	idGen := &identityIDGenerator{}
	limiter, err := identitycache.NewEmailRequestLimiter(store, identitycache.RateLimitHMACKey{
		Version: 1,
		Secret:  []byte("test-rate-limit-hmac-secret-key"),
	})
	if err != nil {
		t.Fatal(err)
	}
	reqMagic, err := identitycommands.NewRequestMagicLink(uow, tokGen, idGen, clk, policy.DefaultMagicLinkPolicy, limiter)
	if err != nil {
		t.Fatal(err)
	}
	consumeMagic, err := identitycommands.NewConsumeMagicLink(uow, tokGen, idGen, clk, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	reqEC, err := identitycommands.NewRequestEmailChange(uow, tokGen, idGen, clk, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	handler := httpapi.NewHandler(httpapi.Dependencies{
		Health: health.CheckHealth{},
		Catalog: httpapi.CatalogDependencies{
			ListBooks:  catalogqueries.NewListBooks(booksRepository{[]catalogports.BookDTO{{ID: "gn", Order: 1, Name: "Gênesis", Testament: "old", ChapterCount: 50}}}),
			GetChapter: catalogqueries.NewGetChapter(chaptersRepository{chapter: catalogports.ChapterDTO{BookID: "gn", BookName: "Gênesis", Number: 1}, found: true}),
		},
		Cache:          store,
		TrustedProxies: trustedProxies,
		IdentityAccess: httpapi.IdentityAccessDependencies{
			RequestMagicLink:    reqMagic,
			ConsumeMagicLink:    consumeMagic,
			AuthenticateSession: identitycommands.NewAuthenticateSession(uow, clk),
			RotateSession:       identitycommands.NewRotateSession(uow, tokGen, idGen, clk),
			ListSessions:        identitycommands.NewListSessions(uow, clk),
			RevokeSessionByID:   identitycommands.NewRevokeSessionByID(uow, clk),
			RevokeSessionFamily: identitycommands.NewRevokeSessionFamily(uow, clk),
			RevokeAllSessions:   identitycommands.NewRevokeAllSessions(uow, clk),
			ExportAccountData:   identitycommands.NewExportAccountData(uow, clk),
			RequestEmailChange:  reqEC,
			ConfirmEmailChange:  identitycommands.NewConfirmEmailChange(uow, clk),
			DeleteUser:          identitycommands.NewDeleteUser(uow, clk),
			Cache:               store,
			Clock:               clk,
			TrustedProxies:      trustedProxies,
			AllowedOrigins:      allowedOrigins,
			SessionCookie:       cookieCfg,
		},
	})
	return &identityHarness{
		users:    users,
		tokens:   tokens,
		ecTokens: ecTokens,
		sessions: sessions,
		terms:    terms,
		handler:  handler,
	}
}

func TestRequestMagicLinkEndpointRateLimitsRequestsFromSameAddress(t *testing.T) {
	_, handler := newIdentityAccessHandler(t)

	for requestNumber := 1; requestNumber <= 10; requestNumber++ {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/auth/magic-link", strings.NewReader(`{"email":"ana@example.com","terms_version_id":"terms-v1"}`))
		request.Header.Set("Content-Type", "application/json")
		request.RemoteAddr = "198.51.100.1:54321"
		handler.ServeHTTP(recorder, request)

		if recorder.Code != http.StatusOK {
			t.Fatalf("request %d: expected 200, got %d: %s", requestNumber, recorder.Code, recorder.Body.String())
		}
	}

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/auth/magic-link", strings.NewReader(`{"email":"ana@example.com","terms_version_id":"terms-v1"}`))
	request.Header.Set("Content-Type", "application/json")
	request.RemoteAddr = "198.51.100.1:54321"
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestRequestMagicLinkEndpointRateLimitsSameEmailAcrossAddresses(t *testing.T) {
	_, handler := newIdentityAccessHandler(t)

	for requestNumber := 1; requestNumber <= 10; requestNumber++ {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/auth/magic-link", strings.NewReader(`{"email":" ANA@EXAMPLE.COM ","terms_version_id":"terms-v1"}`))
		request.Header.Set("Content-Type", "application/json")
		request.RemoteAddr = fmt.Sprintf("198.51.100.%d:54321", requestNumber)
		handler.ServeHTTP(recorder, request)

		if recorder.Code != http.StatusOK {
			t.Fatalf("request %d: expected 200, got %d: %s", requestNumber, recorder.Code, recorder.Body.String())
		}
	}

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/auth/magic-link", strings.NewReader(`{"email":"ana@example.com","terms_version_id":"terms-v1"}`))
	request.Header.Set("Content-Type", "application/json")
	request.RemoteAddr = "198.51.100.11:54321"
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestRequestMagicLinkEndpoint(t *testing.T) {
	recorder, handler := newIdentityAccessHandler(t)
	request := httptest.NewRequest(http.MethodPost, "/auth/magic-link", strings.NewReader(`{"email":"ana@example.com","terms_version_id":"terms-v1"}`))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestRequestMagicLinkEndpointRejectsInvalidJSON(t *testing.T) {
	recorder, handler := newIdentityAccessHandler(t)
	request := httptest.NewRequest(http.MethodPost, "/auth/magic-link", strings.NewReader(`{"email":`))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", recorder.Code)
	}
}

func TestRequestMagicLinkEndpointRejectsInvalidEmail(t *testing.T) {
	recorder, handler := newIdentityAccessHandler(t)
	request := httptest.NewRequest(http.MethodPost, "/auth/magic-link", strings.NewReader(`{"email":"invalid","terms_version_id":"terms-v1"}`))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", recorder.Code)
	}
}

func TestRequestMagicLinkEndpointRejectsInvalidTermsVersionWithoutCreatingRecords(t *testing.T) {
	redisServer := miniredis.RunT(t)
	redisClient := redisclient.NewClient(&redisclient.Options{Addr: redisServer.Addr()})
	t.Cleanup(func() { _ = redisClient.Close() })

	users, handler, tokens := identityAccessHandlerWithDeps(t, redisadapter.NewRedisCache(redisClient))

	for _, body := range []string{
		`{"email":"ana@example.com"}`,
		`{"email":"ana@example.com","terms_version_id":"   "}`,
		`{"email":"ana@example.com","terms_version_id":"missing-terms"}`,
		`{"email":"ana@example.com","terms_version_id":"terms-inactive"}`,
	} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/auth/magic-link", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("body %s: expected 400, got %d: %s", body, recorder.Code, recorder.Body.String())
		}
	}
	if len(users.created) != 0 || len(tokens.tokens) != 0 {
		t.Fatal("invalid terms version must not create users or tokens")
	}
}

func TestRequestMagicLinkEndpointUniformResponseAcrossAccountStatesAndPublicCatalog(t *testing.T) {
	redisServer := miniredis.RunT(t)
	redisClient := redisclient.NewClient(&redisclient.Options{Addr: redisServer.Addr()})
	t.Cleanup(func() { _ = redisClient.Close() })

	users, handler, _ := identityAccessHandlerWithDeps(t, redisadapter.NewRedisCache(redisClient))
	confirmedUser, err := identitydomain.NewUser("confirmed-1", "confirmed@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := confirmedUser.Confirm(time.Date(2026, time.January, 1, 9, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	provisionalUser, err := identitydomain.NewUser("provisional-1", "provisional@example.com")
	if err != nil {
		t.Fatal(err)
	}
	_ = users.CreateUser(t.Context(), confirmedUser)
	_ = users.CreateUser(t.Context(), provisionalUser)

	for _, path := range []string{"/books", "/books/gn/chapters/1"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("public path %s: expected 200, got %d", path, rec.Code)
		}
	}

	var firstBody string
	for i, email := range []string{"new@example.com", "provisional@example.com", "confirmed@example.com"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/auth/magic-link", strings.NewReader(fmt.Sprintf(`{"email":%q,"terms_version_id":"terms-v1"}`, email)))
		req.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("email %s: expected 200, got %d: %s", email, rec.Code, rec.Body.String())
		}
		if i == 0 {
			firstBody = rec.Body.String()
		} else if rec.Body.String() != firstBody {
			t.Fatalf("response body differed across account states: %q vs %q", rec.Body.String(), firstBody)
		}
	}
}

func TestRequestMagicLinkEndpointRejectsInvalidContentType(t *testing.T) {
	recorder, handler := newIdentityAccessHandler(t)
	request := httptest.NewRequest(http.MethodPost, "/auth/magic-link", strings.NewReader(`{"email":"email@email.com","terms_version_id":"terms-v1"}`))
	request.Header.Set("Content-Type", "application/xml")
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", recorder.Code)
	}
}
