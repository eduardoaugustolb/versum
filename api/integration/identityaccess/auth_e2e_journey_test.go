package identityaccess_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/eduardoaugustolb/versum/api/integration/testdb"
	redisadapter "github.com/eduardoaugustolb/versum/api/internal/cache/redis"
	"github.com/eduardoaugustolb/versum/api/internal/clock"
	"github.com/eduardoaugustolb/versum/api/internal/config"
	"github.com/eduardoaugustolb/versum/api/internal/cryptography/keyring"
	"github.com/eduardoaugustolb/versum/api/internal/database/postgres"
	resendemail "github.com/eduardoaugustolb/versum/api/internal/email/resend"
	"github.com/eduardoaugustolb/versum/api/internal/health"
	"github.com/eduardoaugustolb/versum/api/internal/id"
	identitycache "github.com/eduardoaugustolb/versum/api/internal/identityaccess/adapters/cache"
	identitycrypto "github.com/eduardoaugustolb/versum/api/internal/identityaccess/adapters/cryptography"
	identitypg "github.com/eduardoaugustolb/versum/api/internal/identityaccess/adapters/postgres"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/commands"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/events"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/policy"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
	outboxcrypto "github.com/eduardoaugustolb/versum/api/internal/outboxevent/adapters/cryptography"
	outboxpg "github.com/eduardoaugustolb/versum/api/internal/outboxevent/adapters/postgres"
	outboxapp "github.com/eduardoaugustolb/versum/api/internal/outboxevent/application"
	outboxdomain "github.com/eduardoaugustolb/versum/api/internal/outboxevent/domain"
	"github.com/eduardoaugustolb/versum/api/internal/transport/httpapi"
	identityhttp "github.com/eduardoaugustolb/versum/api/internal/transport/httpapi/identityaccess"
	redisclient "github.com/redis/go-redis/v9"
)

type capturedEmail struct {
	To   string `json:"to_first"`
	Text string `json:"text"`
}

func extractTokenFromText(t *testing.T, text string) string {
	t.Helper()
	re := regexp.MustCompile(`token=([^\s]+)`)
	match := re.FindStringSubmatch(text)
	if len(match) != 2 {
		t.Fatalf("token query param not found in email text:\n%s", text)
	}
	decoded, err := url.QueryUnescape(match[1])
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}

func TestFullHTTPPostgresWorkerResendSessionAndRightsJourney(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	db := postgres.NewPgxExecutor(pool)
	repo := identitypg.NewTermsVersionRepository(identitypg.NewDAO(db))
	terms, err := domain.NewTermsVersion("terms-v1", "v1", "Terms v1", "Terms text for the integration test.", time.Now(), true)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := commands.PublishTermsVersion(ctx, repo, terms); err != nil {
			t.Fatalf("publishing terms: %v", err)
		}
	}
	changed, err := domain.NewTermsVersion(terms.ID(), terms.Version(), terms.Title(), "Updated text.", time.Now(), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := commands.PublishTermsVersion(ctx, repo, changed); !errors.Is(err, application.ErrTermsVersionAlreadyExists) {
		t.Fatalf("publishing changed content with the same ID: %v", err)
	}

	redisServer := miniredis.RunT(t)
	redisClient := redisclient.NewClient(&redisclient.Options{Addr: redisServer.Addr()})
	t.Cleanup(func() { _ = redisClient.Close() })
	cacheStore := redisadapter.NewRedisCache(redisClient)

	var emailMu sync.Mutex
	var sentEmails []capturedEmail
	resendServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			To   []string `json:"to"`
			Text string   `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		emailMu.Lock()
		sentEmails = append(sentEmails, capturedEmail{To: body.To[0], Text: body.Text})
		emailMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"msg-1"}`))
	}))
	defer resendServer.Close()

	keys := keyring.NewKeyRingStatic(config.Config{
		EncryptionKeyVersion: 1,
		EncryptionKey:        bytes.Repeat([]byte{1}, 32),
		LookupKeyVersion:     1,
		LookupKey:            bytes.Repeat([]byte{2}, 32),
	})
	emailProtector := identitycrypto.NewAESGCMEmailProtector(keys)
	payloadProtector := outboxcrypto.NewAESGCMPayloadProtector(keys)
	uow := identitypg.NewUnitOfWork(db, emailProtector, payloadProtector, id.UUIDGenerator{})
	tokGen := identitycrypto.RandomTokenGenerator{}
	idGen := id.UUIDGenerator{}
	clk := clock.SystemClock{}

	limiter, err := identitycache.NewEmailRequestLimiter(cacheStore, identitycache.RateLimitHMACKey{
		Version: 1,
		Secret:  []byte("e2e-rate-limit-hmac-secret-key"),
	})
	if err != nil {
		t.Fatal(err)
	}
	reqMagic, _ := commands.NewRequestMagicLink(uow, tokGen, idGen, clk, policy.DefaultMagicLinkPolicy, limiter)
	consumeMagic, _ := commands.NewConsumeMagicLink(uow, tokGen, idGen, clk, time.Hour)
	reqEC, _ := commands.NewRequestEmailChange(uow, tokGen, idGen, clk, 15*time.Minute)

	handler := httpapi.NewHandler(httpapi.Dependencies{
		Health: health.NewCheckHealth(),
		Cache:  cacheStore,
		IdentityAccess: httpapi.IdentityAccessDependencies{
			RequestMagicLink:    reqMagic,
			ConsumeMagicLink:    consumeMagic,
			AuthenticateSession: commands.NewAuthenticateSession(uow, clk),
			RotateSession:       commands.NewRotateSession(uow, tokGen, idGen, clk),
			ListSessions:        commands.NewListSessions(uow, clk),
			RevokeSessionByID:   commands.NewRevokeSessionByID(uow, clk),
			RevokeSessionFamily: commands.NewRevokeSessionFamily(uow, clk),
			RevokeAllSessions:   commands.NewRevokeAllSessions(uow, clk),
			ExportAccountData:   commands.NewExportAccountData(uow, clk),
			RequestEmailChange:  reqEC,
			ConfirmEmailChange:  commands.NewConfirmEmailChange(uow, clk),
			DeleteUser:          commands.NewDeleteUser(uow, clk),
			Cache:               cacheStore,
			Clock:               clk,
			AllowedOrigins:      []string{"https://app.example.com"},
			SessionCookie:       identityhttp.SessionCookieConfig{Secure: true},
		},
	})

	sender, err := resendemail.NewResendSenderWithBaseURL("test-key", "no-reply@example.com", resendServer.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	identityDAO := identitypg.NewDAO(db)
	magicHandler, err := events.NewMagicLinkRequestedHandler(sender, identitypg.NewLoginTokenRepository(identityDAO), identitypg.NewUserRepository(identityDAO, emailProtector), clk, "https://app.example.com/access/confirm")
	if err != nil {
		t.Fatal(err)
	}
	emailChangeHandler, err := events.NewEmailChangeRequestedHandler(sender, identitypg.NewEmailChangeTokenRepository(identityDAO, emailProtector), clk, "https://app.example.com/email-change/confirm")
	if err != nil {
		t.Fatal(err)
	}
	delivery := outboxpg.NewEventDeliveryRepository(outboxpg.NewDAO(db), payloadProtector, idGen)
	processor, err := outboxapp.NewEventProcessor(delivery, clk, map[outboxdomain.EventType]outboxapp.EventHandler{
		outboxdomain.EventType(events.MagicLinkRequested):   magicHandler,
		outboxdomain.EventType(events.EmailChangeRequested): emailChangeHandler,
	}, outboxapp.EventProcessorOptions{
		LeaseDuration: time.Minute,
		HandleTimeout: 10 * time.Second,
		RetryDelay:    time.Second,
		MaxAttempts:   3,
	})
	if err != nil {
		t.Fatal(err)
	}

	reqSeq := 0
	doJSON := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		reqSeq++
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.RemoteAddr = fmt.Sprintf("198.51.100.%d:40000", reqSeq)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if method != http.MethodGet {
			req.Header.Set("Origin", "https://app.example.com")
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		handler.ServeHTTP(rec, req)
		return rec
	}

	drainOutbox := func() {
		t.Helper()
		for {
			processed, err := processor.ProcessNext(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if !processed {
				return
			}
		}
	}

	// 1. User A requests magic link -> worker delivers via synthetic Resend -> User A consumes -> /me & /me/export work.
	if rec := doJSON(http.MethodPost, "/auth/magic-link", `{"email":"usera@example.com","terms_version_id":"terms-v1"}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("request magic link: %d %s", rec.Code, rec.Body.String())
	}
	drainOutbox()
	emailMu.Lock()
	tokenA1 := extractTokenFromText(t, sentEmails[len(sentEmails)-1].Text)
	emailMu.Unlock()

	rec := doJSON(http.MethodPost, "/auth/magic-link/consume", `{"token":"`+tokenA1+`"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("consume magic link: %d %s", rec.Code, rec.Body.String())
	}
	cookieA1 := rec.Result().Cookies()[0]

	if rec := doJSON(http.MethodGet, "/me", "", cookieA1); rec.Code != http.StatusOK {
		t.Fatalf("GET /me: %d %s", rec.Code, rec.Body.String())
	}
	recCurr := doJSON(http.MethodGet, "/auth/sessions/current", "", cookieA1)
	if recCurr.Code != http.StatusOK || bytes.Contains(recCurr.Body.Bytes(), []byte(cookieA1.Value)) {
		t.Fatalf("GET /auth/sessions/current: %d %s", recCurr.Code, recCurr.Body.String())
	}
	recList := doJSON(http.MethodGet, "/auth/sessions", "", cookieA1)
	if recList.Code != http.StatusOK || !bytes.Contains(recList.Body.Bytes(), []byte(`"is_current":true`)) || bytes.Contains(recList.Body.Bytes(), []byte(cookieA1.Value)) {
		t.Fatalf("GET /auth/sessions: %d %s", recList.Code, recList.Body.String())
	}
	recExport := doJSON(http.MethodGet, "/me/export", "", cookieA1)
	if recExport.Code != http.StatusOK || !bytes.Contains(recExport.Body.Bytes(), []byte(terms.Content())) {
		t.Fatalf("GET /me/export missing recoverable terms: %d %s", recExport.Code, recExport.Body.String())
	}

	// 2. Rotate session -> substituted cookieA1 triggers family revocation -> new cookieA2 is also revoked.
	recRot := doJSON(http.MethodPost, "/auth/sessions/rotate", "", cookieA1)
	if recRot.Code != http.StatusOK {
		t.Fatalf("rotate: %d %s", recRot.Code, recRot.Body.String())
	}
	cookieA2 := recRot.Result().Cookies()[0]
	if rec := doJSON(http.MethodGet, "/me", "", cookieA1); rec.Code != http.StatusUnauthorized {
		t.Fatalf("reusing substituted cookie must return 401, got %d", rec.Code)
	}
	if rec := doJSON(http.MethodGet, "/me", "", cookieA2); rec.Code != http.StatusUnauthorized {
		t.Fatalf("family revocation must invalidate successor cookieA2, got %d", rec.Code)
	}

	// 3. Log in User A on two devices, plus User B, verify session isolation and logout vs logout-all.
	_ = doJSON(http.MethodPost, "/auth/magic-link", `{"email":"usera@example.com","terms_version_id":"terms-v1"}`, nil)
	drainOutbox()
	emailMu.Lock()
	tokDev1 := extractTokenFromText(t, sentEmails[len(sentEmails)-1].Text)
	emailMu.Unlock()
	cookieDev1 := doJSON(http.MethodPost, "/auth/magic-link/consume", `{"token":"`+tokDev1+`"}`, nil).Result().Cookies()[0]

	_ = doJSON(http.MethodPost, "/auth/magic-link", `{"email":"usera@example.com","terms_version_id":"terms-v1"}`, nil)
	drainOutbox()
	emailMu.Lock()
	tokDev2 := extractTokenFromText(t, sentEmails[len(sentEmails)-1].Text)
	emailMu.Unlock()
	recDev2 := doJSON(http.MethodPost, "/auth/magic-link/consume", `{"token":"`+tokDev2+`"}`, nil)
	cookieDev2 := recDev2.Result().Cookies()[0]
	var dev2Info struct {
		SessionID string `json:"session_id"`
	}
	_ = json.Unmarshal(recDev2.Body.Bytes(), &dev2Info)

	_ = doJSON(http.MethodPost, "/auth/magic-link", `{"email":"userb@example.com","terms_version_id":"terms-v1"}`, nil)
	drainOutbox()
	emailMu.Lock()
	tokUserB := extractTokenFromText(t, sentEmails[len(sentEmails)-1].Text)
	emailMu.Unlock()
	cookieB := doJSON(http.MethodPost, "/auth/magic-link/consume", `{"token":"`+tokUserB+`"}`, nil).Result().Cookies()[0]

	// User B cannot revoke User A's session.
	if rec := doJSON(http.MethodDelete, "/auth/sessions/"+dev2Info.SessionID, "", cookieB); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-user session revocation: expected 404, got %d", rec.Code)
	}
	// Logout only revokes cookieDev1 family, leaving cookieDev2 active.
	if rec := doJSON(http.MethodPost, "/auth/logout", "", cookieDev1); rec.Code != http.StatusNoContent {
		t.Fatalf("logout: %d", rec.Code)
	}
	if rec := doJSON(http.MethodGet, "/me", "", cookieDev2); rec.Code != http.StatusOK {
		t.Fatalf("device 2 must stay logged in after device 1 family logout, got %d", rec.Code)
	}
	// Open another family for User A, then verify /auth/logout-all revokes all active families.
	_ = doJSON(http.MethodPost, "/auth/magic-link", `{"email":"usera@example.com","terms_version_id":"terms-v1"}`, nil)
	drainOutbox()
	emailMu.Lock()
	tokDev3 := extractTokenFromText(t, sentEmails[len(sentEmails)-1].Text)
	emailMu.Unlock()
	cookieDev3 := doJSON(http.MethodPost, "/auth/magic-link/consume", `{"token":"`+tokDev3+`"}`, nil).Result().Cookies()[0]
	if rec := doJSON(http.MethodPost, "/auth/logout-all", "", cookieDev3); rec.Code != http.StatusNoContent {
		t.Fatalf("logout-all: %d", rec.Code)
	}
	if rec := doJSON(http.MethodGet, "/me", "", cookieDev2); rec.Code != http.StatusUnauthorized {
		t.Fatalf("logout-all must revoke sibling family cookieDev2, got %d", rec.Code)
	}
	// Re-login User A for email-change step.
	_ = doJSON(http.MethodPost, "/auth/magic-link", `{"email":"usera@example.com","terms_version_id":"terms-v1"}`, nil)
	drainOutbox()
	emailMu.Lock()
	tokDev4 := extractTokenFromText(t, sentEmails[len(sentEmails)-1].Text)
	emailMu.Unlock()
	recDev4 := doJSON(http.MethodPost, "/auth/magic-link/consume", `{"token":"`+tokDev4+`"}`, nil)
	if recDev4.Code != http.StatusOK {
		t.Fatalf("consume tokDev4: %d %s", recDev4.Code, recDev4.Body.String())
	}
	cookieDev2 = recDev4.Result().Cookies()[0]

	// 4. Email change request -> worker sends to new email -> confirmation rotates email and revokes all sessions.
	if rec := doJSON(http.MethodPost, "/me/email-change", `{"email":"usera-new@example.com"}`, cookieDev2); rec.Code != http.StatusAccepted {
		t.Fatalf("request email change: %d %s", rec.Code, rec.Body.String())
	}
	drainOutbox()
	emailMu.Lock()
	lastEC := sentEmails[len(sentEmails)-1]
	emailMu.Unlock()
	if lastEC.To != "usera-new@example.com" {
		t.Fatalf("email change confirmation sent to %q, want usera-new@example.com", lastEC.To)
	}
	ecToken := extractTokenFromText(t, lastEC.Text)
	if rec := doJSON(http.MethodPost, "/auth/email-change/confirm", `{"token":"`+ecToken+`"}`, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("confirm email change: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(http.MethodGet, "/me", "", cookieDev2); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old session must be revoked after email change, got %d", rec.Code)
	}

	// 5. Re-login with new email, then test concurrent deletion after delivery:
	// User requests a second link, worker delivers it, User deletes account -> delivered link is unusable.
	_ = doJSON(http.MethodPost, "/auth/magic-link", `{"email":"usera-new@example.com","terms_version_id":"terms-v1"}`, nil)
	drainOutbox()
	emailMu.Lock()
	tokNew := extractTokenFromText(t, sentEmails[len(sentEmails)-1].Text)
	emailMu.Unlock()
	cookieNew := doJSON(http.MethodPost, "/auth/magic-link/consume", `{"token":"`+tokNew+`"}`, nil).Result().Cookies()[0]

	_ = doJSON(http.MethodPost, "/auth/magic-link", `{"email":"usera-new@example.com","terms_version_id":"terms-v1"}`, nil)
	drainOutbox()
	emailMu.Lock()
	deliveredBeforeDelete := extractTokenFromText(t, sentEmails[len(sentEmails)-1].Text)
	emailMu.Unlock()

	if rec := doJSON(http.MethodDelete, "/me", "", cookieNew); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE /me: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(http.MethodPost, "/auth/magic-link/consume", `{"token":"`+deliveredBeforeDelete+`"}`, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("link delivered before account deletion must fail with 401, got %d", rec.Code)
	}
}
