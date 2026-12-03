// Package identityaccess adapts identity and access use cases to HTTP endpoints.
package identityaccess

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/eduardoaugustolb/versum/api/internal/cache"
	"github.com/eduardoaugustolb/versum/api/internal/clock"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application/commands"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
	"github.com/eduardoaugustolb/versum/api/internal/transport/httpapi/middleware"
	"github.com/eduardoaugustolb/versum/api/internal/transport/httpapi/response"
	"github.com/eduardoaugustolb/versum/api/internal/transport/httpapi/routing"
)

type MagicLinkRequester interface {
	Execute(context.Context, domain.Email, string) error
}

type MagicLinkConsumer interface {
	Execute(ctx context.Context, token, ipAddress, userAgent string) (*commands.IssuedSession, error)
}

type SessionRotator interface {
	Execute(ctx context.Context, secret, ipAddress, userAgent string) (*commands.IssuedSession, error)
}

type SessionsLister interface {
	Execute(ctx context.Context, userID, currentSessionID string) ([]commands.SessionView, error)
}

type SessionByIDRevoker interface {
	Execute(ctx context.Context, userID, targetSessionID string) error
}

type SessionFamilyRevoker interface {
	Execute(ctx context.Context, secret string) error
}

type AllSessionsRevoker interface {
	Execute(ctx context.Context, userID string) error
}

type AccountDataExporter interface {
	Execute(ctx context.Context, userID, currentSessionID string) (*commands.AccountExport, error)
}

type EmailChangeRequester interface {
	Execute(ctx context.Context, userID string, newEmail domain.Email) error
}

type EmailChangeConfirmer interface {
	Execute(ctx context.Context, rawToken string) error
}

type UserDeleter interface {
	Execute(ctx context.Context, secret string) error
}

type Dependencies struct {
	RequestMagicLink    MagicLinkRequester
	ConsumeMagicLink    MagicLinkConsumer
	AuthenticateSession SessionAuthenticator
	RotateSession       SessionRotator
	ListSessions        SessionsLister
	RevokeSessionByID   SessionByIDRevoker
	RevokeSessionFamily SessionFamilyRevoker
	RevokeAllSessions   AllSessionsRevoker
	ExportAccountData   AccountDataExporter
	RequestEmailChange  EmailChangeRequester
	ConfirmEmailChange  EmailChangeConfirmer
	DeleteUser          UserDeleter
	Cache               cache.Cache
	Clock               clock.Clock
	TrustedProxies      []netip.Prefix
	AllowedOrigins      []string
	SessionCookie       SessionCookieConfig
}

type handler struct {
	deps       Dependencies
	cookieCfg  SessionCookieConfig
	ipResolver middleware.ClientIPResolver
	clock      clock.Clock
}

// RegisterRoutes registers identity, session, and data-subject rights endpoints.
func RegisterRoutes(router routing.Router, deps Dependencies) {
	if deps.Cache == nil {
		slog.Warn("identityaccess cache not configured, magic-link requests will fail")
	}
	clk := deps.Clock
	if clk == nil {
		clk = clock.SystemClock{}
	}
	h := handler{
		deps:       deps,
		cookieCfg:  deps.SessionCookie.withDefaults(),
		ipResolver: middleware.NewClientIPResolver(deps.TrustedProxies),
		clock:      clk,
	}
	ipRateLimit := middleware.NewRateLimit(
		func(_ *http.Request) string { return "identityaccess:magic-link:ip" },
		time.Minute,
		10,
		deps.Cache,
		false,
		deps.TrustedProxies...,
	)
	authSession := requireSessionMiddleware(deps.AuthenticateSession, h.cookieCfg)
	csrf := csrfOriginMiddleware(deps.AllowedOrigins)

	router.Route("/auth", func(router routing.Router) {
		router.Use(authSecurityHeaders)
		router.Group(func(pub routing.Router) {
			pub.Use(ipRateLimit.Execute)
			pub.Post("/magic-link", h.requestMagicLink)
			pub.Post("/magic-link/consume", h.consumeMagicLink)
			pub.Post("/email-change/confirm", h.confirmEmailChange)
		})
		router.Route("/sessions", func(r routing.Router) {
			r.Use(authSession)
			r.Use(csrf)
			r.Post("/rotate", h.rotateSession)
			r.Get("/current", h.currentSession)
			r.Get("/", h.listSessions)
			r.Delete("/{sessionId}", h.revokeSessionByID)
		})
		router.Route("/logout", func(r routing.Router) {
			r.Use(authSession)
			r.Use(csrf)
			r.Post("/", h.logout)
		})
		router.Route("/logout-all", func(r routing.Router) {
			r.Use(authSession)
			r.Use(csrf)
			r.Post("/", h.logoutAll)
		})
	})

	router.Route("/me", func(router routing.Router) {
		router.Use(authSecurityHeaders)
		router.Use(authSession)
		router.Use(csrf)
		router.Get("/", h.getAccount)
		router.Get("/export", h.exportAccount)
		router.Post("/email-change", h.requestEmailChange)
		router.Delete("/", h.deleteAccount)
	})
}

func (h handler) requestMagicLink(w http.ResponseWriter, request *http.Request) {
	var body struct {
		Email          string `json:"email"`
		TermsVersionID string `json:"terms_version_id"`
	}
	if err := decodeStrictJSON(w, request, &body); err != nil {
		writeDecodeError(w, err)
		return
	}
	email, err := domain.ParseEmail(body.Email)
	if err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	termsVersionID := strings.TrimSpace(body.TermsVersionID)
	if termsVersionID == "" {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}

	if h.deps.RequestMagicLink == nil {
		slog.ErrorContext(request.Context(), "request magic link use case not configured", "code", "usecase_unconfigured")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if err := h.deps.RequestMagicLink.Execute(request.Context(), email, termsVersionID); err != nil {
		if errors.Is(err, domain.ErrInvalidTermsVersionID) || errors.Is(err, application.ErrTermsVersionNotFound) || errors.Is(err, application.ErrTermsVersionInactive) {
			http.Error(w, "invalid terms version", http.StatusBadRequest)
			return
		}
		if errors.Is(err, application.ErrEmailRateLimitExceeded) {
			http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
			return
		}
		if errors.Is(err, application.ErrEmailRateLimitUnavailable) {
			http.Error(w, "service unavailable", http.StatusServiceUnavailable)
			return
		}
		slog.ErrorContext(request.Context(), "failed to request magic link", "code", "request_magic_link_failed")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (h handler) consumeMagicLink(w http.ResponseWriter, request *http.Request) {
	var body struct {
		Token string `json:"token"`
	}
	if err := decodeStrictJSON(w, request, &body); err != nil {
		writeDecodeError(w, err)
		return
	}
	token := strings.TrimSpace(body.Token)
	if token == "" {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	if h.deps.ConsumeMagicLink == nil {
		slog.ErrorContext(request.Context(), "consume magic link use case not configured", "code", "usecase_unconfigured")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	issued, err := h.deps.ConsumeMagicLink.Execute(request.Context(), token, h.clientIPForSession(request), sanitizeUserAgent(request.UserAgent()))
	if err != nil {
		if isInvalidLoginTokenError(err) {
			http.Error(w, "invalid or expired token", http.StatusUnauthorized)
			return
		}
		slog.ErrorContext(request.Context(), "failed to consume magic link", "code", "consume_magic_link_failed")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	setSessionCookie(w, h.cookieCfg, issued.Secret, issued.Session.ExpiresAt(), h.clock.Now().UTC())
	response.WriteJSON(w, request, http.StatusOK, issuedSessionResponse{
		SessionID: issued.Session.ID(),
		ExpiresAt: issued.Session.ExpiresAt(),
	})
}

func (h handler) rotateSession(w http.ResponseWriter, request *http.Request) {
	authSession, ok := sessionFromContext(request.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if h.deps.RotateSession == nil {
		slog.ErrorContext(request.Context(), "rotate session use case not configured", "code", "usecase_unconfigured")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	issued, err := h.deps.RotateSession.Execute(request.Context(), authSession.Secret, h.clientIPForSession(request), sanitizeUserAgent(request.UserAgent()))
	if err != nil {
		if isInvalidCredentialError(err) {
			clearSessionCookie(w, h.cookieCfg)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		slog.ErrorContext(request.Context(), "failed to rotate session", "code", "rotate_session_failed")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	setSessionCookie(w, h.cookieCfg, issued.Secret, issued.Session.ExpiresAt(), h.clock.Now().UTC())
	response.WriteJSON(w, request, http.StatusOK, issuedSessionResponse{
		SessionID: issued.Session.ID(),
		ExpiresAt: issued.Session.ExpiresAt(),
	})
}

func (h handler) currentSession(w http.ResponseWriter, request *http.Request) {
	authSession, ok := sessionFromContext(request.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if h.deps.ListSessions == nil {
		slog.ErrorContext(request.Context(), "list sessions use case not configured", "code", "usecase_unconfigured")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	views, err := h.deps.ListSessions.Execute(request.Context(), authSession.UserID, authSession.SessionID)
	if err != nil {
		slog.ErrorContext(request.Context(), "failed to get current session", "code", "current_session_failed")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	for _, view := range views {
		if view.ID == authSession.SessionID {
			response.WriteJSON(w, request, http.StatusOK, newSessionResponse(view))
			return
		}
	}
	http.Error(w, "unauthorized", http.StatusUnauthorized)
}

func (h handler) listSessions(w http.ResponseWriter, request *http.Request) {
	authSession, ok := sessionFromContext(request.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if h.deps.ListSessions == nil {
		slog.ErrorContext(request.Context(), "list sessions use case not configured", "code", "usecase_unconfigured")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	views, err := h.deps.ListSessions.Execute(request.Context(), authSession.UserID, authSession.SessionID)
	if err != nil {
		slog.ErrorContext(request.Context(), "failed to list sessions", "code", "list_sessions_failed")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	items := make([]sessionResponse, 0, len(views))
	for _, view := range views {
		items = append(items, newSessionResponse(view))
	}
	response.WriteJSON(w, request, http.StatusOK, items)
}

func (h handler) revokeSessionByID(w http.ResponseWriter, request *http.Request) {
	authSession, ok := sessionFromContext(request.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	targetID := strings.TrimSpace(request.PathValue("sessionId"))
	if targetID == "" {
		http.Error(w, "invalid session id", http.StatusBadRequest)
		return
	}
	if h.deps.RevokeSessionByID == nil {
		slog.ErrorContext(request.Context(), "revoke session use case not configured", "code", "usecase_unconfigured")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if err := h.deps.RevokeSessionByID.Execute(request.Context(), authSession.UserID, targetID); err != nil {
		if errors.Is(err, application.ErrSessionNotFound) {
			http.Error(w, "session not found", http.StatusNotFound)
			return
		}
		if errors.Is(err, domain.ErrInvalidSessionID) {
			http.Error(w, "invalid session id", http.StatusBadRequest)
			return
		}
		slog.ErrorContext(request.Context(), "failed to revoke session", "code", "revoke_session_failed")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if targetID == authSession.SessionID {
		clearSessionCookie(w, h.cookieCfg)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h handler) logout(w http.ResponseWriter, request *http.Request) {
	authSession, ok := sessionFromContext(request.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if h.deps.RevokeSessionFamily == nil {
		slog.ErrorContext(request.Context(), "revoke session family use case not configured", "code", "usecase_unconfigured")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if err := h.deps.RevokeSessionFamily.Execute(request.Context(), authSession.Secret); err != nil {
		if isInvalidCredentialError(err) {
			clearSessionCookie(w, h.cookieCfg)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		slog.ErrorContext(request.Context(), "failed to logout", "code", "logout_failed")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	clearSessionCookie(w, h.cookieCfg)
	w.WriteHeader(http.StatusNoContent)
}

func (h handler) logoutAll(w http.ResponseWriter, request *http.Request) {
	authSession, ok := sessionFromContext(request.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if h.deps.RevokeAllSessions == nil {
		slog.ErrorContext(request.Context(), "revoke all sessions use case not configured", "code", "usecase_unconfigured")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if err := h.deps.RevokeAllSessions.Execute(request.Context(), authSession.UserID); err != nil {
		slog.ErrorContext(request.Context(), "failed to logout all sessions", "code", "logout_all_failed")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	clearSessionCookie(w, h.cookieCfg)
	w.WriteHeader(http.StatusNoContent)
}

func (h handler) getAccount(w http.ResponseWriter, request *http.Request) {
	authSession, ok := sessionFromContext(request.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if h.deps.ExportAccountData == nil {
		slog.ErrorContext(request.Context(), "export account use case not configured", "code", "usecase_unconfigured")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	export, err := h.deps.ExportAccountData.Execute(request.Context(), authSession.UserID, authSession.SessionID)
	if err != nil {
		slog.ErrorContext(request.Context(), "failed to load account", "code", "get_account_failed")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	response.WriteJSON(w, request, http.StatusOK, accountSummaryResponse{
		ID:          export.Account.ID,
		Email:       export.Account.Email,
		ConfirmedAt: export.Account.ConfirmedAt,
	})
}

func (h handler) exportAccount(w http.ResponseWriter, request *http.Request) {
	authSession, ok := sessionFromContext(request.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if h.deps.ExportAccountData == nil {
		slog.ErrorContext(request.Context(), "export account use case not configured", "code", "usecase_unconfigured")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	export, err := h.deps.ExportAccountData.Execute(request.Context(), authSession.UserID, authSession.SessionID)
	if err != nil {
		slog.ErrorContext(request.Context(), "failed to export account", "code", "export_account_failed")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	response.WriteJSON(w, request, http.StatusOK, newAccountExportResponse(export))
}

func (h handler) requestEmailChange(w http.ResponseWriter, request *http.Request) {
	authSession, ok := sessionFromContext(request.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var body struct {
		Email string `json:"email"`
	}
	if err := decodeStrictJSON(w, request, &body); err != nil {
		writeDecodeError(w, err)
		return
	}
	newEmail, err := domain.ParseEmail(body.Email)
	if err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	if h.deps.RequestEmailChange == nil {
		slog.ErrorContext(request.Context(), "request email change use case not configured", "code", "usecase_unconfigured")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if err := h.deps.RequestEmailChange.Execute(request.Context(), authSession.UserID, newEmail); err != nil {
		switch {
		case errors.Is(err, application.ErrEmailAlreadyInUse):
			http.Error(w, "email unavailable", http.StatusConflict)
		case errors.Is(err, application.ErrEmailUnchanged):
			http.Error(w, "invalid body", http.StatusBadRequest)
		case errors.Is(err, application.ErrUserNotConfirmed):
			http.Error(w, "forbidden", http.StatusForbidden)
		default:
			slog.ErrorContext(request.Context(), "failed to request email change", "code", "request_email_change_failed")
			http.Error(w, "internal server error", http.StatusInternalServerError)
		}
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h handler) confirmEmailChange(w http.ResponseWriter, request *http.Request) {
	var body struct {
		Token string `json:"token"`
	}
	if err := decodeStrictJSON(w, request, &body); err != nil {
		writeDecodeError(w, err)
		return
	}
	token := strings.TrimSpace(body.Token)
	if token == "" {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	if h.deps.ConfirmEmailChange == nil {
		slog.ErrorContext(request.Context(), "confirm email change use case not configured", "code", "usecase_unconfigured")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if err := h.deps.ConfirmEmailChange.Execute(request.Context(), token); err != nil {
		switch {
		case isInvalidEmailChangeTokenError(err):
			http.Error(w, "invalid or expired token", http.StatusUnauthorized)
		case errors.Is(err, application.ErrEmailAlreadyInUse):
			http.Error(w, "email unavailable", http.StatusConflict)
		default:
			slog.ErrorContext(request.Context(), "failed to confirm email change", "code", "confirm_email_change_failed")
			http.Error(w, "internal server error", http.StatusInternalServerError)
		}
		return
	}
	clearSessionCookie(w, h.cookieCfg)
	w.WriteHeader(http.StatusNoContent)
}

func (h handler) deleteAccount(w http.ResponseWriter, request *http.Request) {
	authSession, ok := sessionFromContext(request.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if h.deps.DeleteUser == nil {
		slog.ErrorContext(request.Context(), "delete user use case not configured", "code", "usecase_unconfigured")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if err := h.deps.DeleteUser.Execute(request.Context(), authSession.Secret); err != nil {
		if isInvalidCredentialError(err) {
			clearSessionCookie(w, h.cookieCfg)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		slog.ErrorContext(request.Context(), "failed to delete account", "code", "delete_account_failed")
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	clearSessionCookie(w, h.cookieCfg)
	w.WriteHeader(http.StatusNoContent)
}

func (h handler) clientIPForSession(r *http.Request) string {
	raw := h.ipResolver.Resolve(r)
	if addr, err := netip.ParseAddr(raw); err == nil && addr.IsValid() {
		return addr.String()
	}
	return ""
}

func sanitizeUserAgent(raw string) string {
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c < 0x20 || c == 0x7f {
			continue
		}
		b.WriteByte(c)
		if b.Len() >= 1024 {
			break
		}
	}
	return b.String()
}

func isInvalidLoginTokenError(err error) bool {
	return errors.Is(err, application.ErrInvalidLoginTokenSecret) ||
		errors.Is(err, application.ErrLoginTokenNotFound) ||
		errors.Is(err, domain.ErrLoginTokenAlreadyConsumed) ||
		errors.Is(err, domain.ErrLoginTokenInvalidated) ||
		errors.Is(err, domain.ErrLoginTokenExpired) ||
		errors.Is(err, domain.ErrInvalidLoginTokenID)
}

func isInvalidEmailChangeTokenError(err error) bool {
	return errors.Is(err, application.ErrInvalidEmailChangeTokenSecret) ||
		errors.Is(err, application.ErrEmailChangeTokenNotFound) ||
		errors.Is(err, domain.ErrEmailChangeTokenAlreadyConsumed) ||
		errors.Is(err, domain.ErrEmailChangeTokenInvalidated) ||
		errors.Is(err, domain.ErrEmailChangeTokenExpired)
}
