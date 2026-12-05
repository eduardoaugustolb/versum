package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"

	miniredis "github.com/alicebob/miniredis/v2"
	redisadapter "github.com/eduardoaugustolb/versum/api/internal/cache/redis"
	identityhttp "github.com/eduardoaugustolb/versum/api/internal/transport/httpapi/identityaccess"
	redisclient "github.com/redis/go-redis/v9"
)

type captureSlogHandler struct {
	mu      sync.Mutex
	records []string
}

func (h *captureSlogHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *captureSlogHandler) Handle(_ context.Context, r slog.Record) error {
	var b strings.Builder
	b.WriteString(r.Message)
	r.Attrs(func(a slog.Attr) bool {
		b.WriteByte(' ')
		b.WriteString(a.Key)
		b.WriteByte('=')
		b.WriteString(a.Value.String())
		return true
	})
	h.mu.Lock()
	h.records = append(h.records, b.String())
	h.mu.Unlock()
	return nil
}
func (h *captureSlogHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *captureSlogHandler) WithGroup(string) slog.Handler      { return h }

func TestAuthHTTPInputHardeningAndCharset(t *testing.T) {
	_, handler := newIdentityAccessHandler(t)

	// Accepts application/json with UTF-8 charset parameter.
	for _, ct := range []string{"application/json; charset=utf-8", "application/json; charset=UTF-8"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/auth/magic-link", strings.NewReader(`{"email":"ana@example.com","terms_version_id":"terms-v1"}`))
		req.Header.Set("Content-Type", ct)
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("content-type %q: expected 200, got %d: %s", ct, rec.Code, rec.Body.String())
		}
	}

	// Rejects non-UTF-8 charset.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/auth/magic-link", strings.NewReader(`{"email":"ana@example.com","terms_version_id":"terms-v1"}`))
	req.Header.Set("Content-Type", "application/json; charset=latin-1")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("latin-1 charset: expected 400, got %d", rec.Code)
	}

	// Rejects concatenated JSON documents.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/auth/magic-link", strings.NewReader(`{"email":"ana@example.com","terms_version_id":"terms-v1"}{"extra":1}`))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("concatenated json: expected 400, got %d", rec.Code)
	}

	// Rejects oversized body (> 16 KiB) with 413.
	oversized := `{"email":"ana@example.com","terms_version_id":"` + strings.Repeat("a", 20<<10) + `"}`
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/auth/magic-link", strings.NewReader(oversized))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body: expected 413, got %d", rec.Code)
	}
}

func TestTrustedProxyRateLimitingIgnoresForgedHeaders(t *testing.T) {
	server := miniredis.RunT(t)
	client := redisclient.NewClient(&redisclient.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })

	h := newIdentityHarness(
		t,
		redisadapter.NewRedisCache(client),
		[]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
		nil,
		identityhttp.SessionCookieConfig{},
	)

	// Untrusted direct peer spoofing X-Forwarded-For gets rate-limited by peer IP.
	for i := 1; i <= 10; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/auth/magic-link", strings.NewReader(`{"email":"user`+string(rune('a'+i))+`@example.com","terms_version_id":"terms-v1"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", "203.0.113."+string(rune('0'+i)))
		req.RemoteAddr = "198.51.100.77:12345"
		h.handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("direct %d: expected 200, got %d", i, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/auth/magic-link", strings.NewReader(`{"email":"another@example.com","terms_version_id":"terms-v1"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", "203.0.113.99")
	req.RemoteAddr = "198.51.100.77:12345"
	h.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("forged xff from untrusted peer bypassed rate limit: got %d", rec.Code)
	}

	// Trusted proxy forwards real client IP in X-Forwarded-For independently of proxy peer.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/auth/magic-link", strings.NewReader(`{"email":"trusted@example.com","terms_version_id":"terms-v1"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", "203.0.113.200")
	req.RemoteAddr = "10.0.0.5:443"
	h.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("trusted proxy client: expected 200, got %d", rec.Code)
	}
}

func TestSessionCookieAttributesCSRFAccessIsolationAndDBFailureClosed(t *testing.T) {
	server := miniredis.RunT(t)
	client := redisclient.NewClient(&redisclient.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })

	h := newIdentityHarness(
		t,
		redisadapter.NewRedisCache(client),
		nil,
		[]string{"https://app.example.com"},
		identityhttp.SessionCookieConfig{Domain: "app.example.com", Secure: true, SameSite: http.SameSiteLaxMode},
	)

	// Unauthenticated private routes are blocked while public catalog remains open.
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, "/books", http.StatusOK},
		{http.MethodGet, "/books/gn/chapters/1", http.StatusOK},
		{http.MethodGet, "/me", http.StatusUnauthorized},
		{http.MethodGet, "/me/export", http.StatusUnauthorized},
		{http.MethodGet, "/auth/sessions", http.StatusUnauthorized},
		{http.MethodPost, "/auth/logout", http.StatusUnauthorized},
	} {
		rec := httptest.NewRecorder()
		h.handler.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != tc.want {
			t.Fatalf("%s %s: expected %d, got %d", tc.method, tc.path, tc.want, rec.Code)
		}
	}

	// Request & consume magic link.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/auth/magic-link", strings.NewReader(`{"email":"ana@example.com","terms_version_id":"terms-v1"}`))
	req.Header.Set("Content-Type", "application/json")
	h.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("magic-link: %d", rec.Code)
	}
	if rec.Header().Get("Referrer-Policy") != "no-referrer" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("missing security headers on /auth: %+v", rec.Header())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/auth/magic-link/consume", strings.NewReader(`{"token":"raw-token-1"}`))
	req.Header.Set("Content-Type", "application/json")
	h.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("consume: %d %s", rec.Code, rec.Body.String())
	}
	var consumeBody map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &consumeBody); err != nil {
		t.Fatal(err)
	}
	if _, hasSecret := consumeBody["secret"]; hasSecret {
		t.Fatal("web session secret must not be exposed in JSON")
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected 1 session cookie, got %d", len(cookies))
	}
	sessionCookie := cookies[0]
	if sessionCookie.Name != identityhttp.DefaultSessionCookieName || !sessionCookie.HttpOnly || !sessionCookie.Secure || sessionCookie.SameSite != http.SameSiteLaxMode || sessionCookie.Path != "/" || sessionCookie.Domain != "app.example.com" {
		t.Fatalf("unexpected cookie attributes: %+v", sessionCookie)
	}

	// CSRF: cross-site or disallowed origin on cookie-authenticated mutation returns 403.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	req.AddCookie(sessionCookie)
	req.Header.Set("Origin", "https://evil.example.net")
	h.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("disallowed origin: expected 403, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	req.AddCookie(sessionCookie)
	req.Header.Set("Origin", "https://app.example.com")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	h.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-site fetch: expected 403, got %d", rec.Code)
	}

	// Database outage during session authentication must return 503 (never grant access).
	h.sessions.findSecErr = errors.New("db outage")
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/me", nil)
	req.AddCookie(sessionCookie)
	h.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("db failure during auth: expected 503, got %d", rec.Code)
	}
	h.sessions.findSecErr = nil

	// Allowed Origin succeeds on GET /me and POST /auth/logout clears cookie.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/me", nil)
	req.AddCookie(sessionCookie)
	h.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /me: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	req.AddCookie(sessionCookie)
	req.Header.Set("Origin", "https://app.example.com")
	h.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout: expected 204, got %d", rec.Code)
	}
	cleared := rec.Result().Cookies()
	if len(cleared) != 1 || cleared[0].MaxAge >= 0 || cleared[0].Value != "" {
		t.Fatalf("expected cleared session cookie on logout, got %+v", cleared)
	}
}

func TestLogsAndResponsesSanitizeSecretsAndPII(t *testing.T) {
	server := miniredis.RunT(t)
	client := redisclient.NewClient(&redisclient.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })

	capture := &captureSlogHandler{}
	prev := slog.Default()
	slog.SetDefault(slog.New(capture))
	t.Cleanup(func() { slog.SetDefault(prev) })

	h := newIdentityHarness(t, redisadapter.NewRedisCache(client), nil, nil, identityhttp.SessionCookieConfig{})
	synthEmail := "synth-secret-email@example.com"
	synthToken := "synth-magic-token-999"
	synthCookie := "synth-session-cookie-999"

	// Trigger DB error containing synthetic PII in magic-link request, consume error, and auth DB failure.
	h.users.findErr = errors.New("pg error for " + synthEmail + " token=" + synthToken)
	rec1 := httptest.NewRecorder()
	req1 := httptest.NewRequest(http.MethodPost, "/auth/magic-link", bytes.NewBufferString(`{"email":"`+synthEmail+`","terms_version_id":"terms-v1"}`))
	req1.Header.Set("Content-Type", "application/json")
	h.handler.ServeHTTP(rec1, req1)

	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/auth/magic-link/consume", bytes.NewBufferString(`{"token":"`+synthToken+`"}`))
	req2.Header.Set("Content-Type", "application/json")
	h.handler.ServeHTTP(rec2, req2)

	h.sessions.findSecErr = errors.New("pg error cookie=" + synthCookie)
	rec3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodGet, "/me", nil)
	req3.AddCookie(&http.Cookie{Name: identityhttp.DefaultSessionCookieName, Value: synthCookie})
	h.handler.ServeHTTP(rec3, req3)

	allLogs := strings.Join(capture.records, "\n")
	allBodies := rec1.Body.String() + "\n" + rec2.Body.String() + "\n" + rec3.Body.String()
	for _, secret := range []string{synthEmail, synthToken, synthCookie} {
		if strings.Contains(allLogs, secret) {
			t.Fatalf("log leaked secret %q in:\n%s", secret, allLogs)
		}
		if strings.Contains(allBodies, secret) {
			t.Fatalf("response leaked secret %q in:\n%s", secret, allBodies)
		}
	}
}
