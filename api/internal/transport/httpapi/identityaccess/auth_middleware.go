package identityaccess

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/application"
	"github.com/eduardoaugustolb/versum/api/internal/identityaccess/domain"
)

type SessionAuthenticator interface {
	Execute(ctx context.Context, secret string) (*domain.Session, error)
}

type AuthenticatedSession struct {
	UserID    string
	SessionID string
	FamilyID  string
	Secret    string
}

type authenticatedSessionContextKey struct{}

func sessionFromContext(ctx context.Context) (AuthenticatedSession, bool) {
	sess, ok := ctx.Value(authenticatedSessionContextKey{}).(AuthenticatedSession)
	return sess, ok
}

func requireSessionMiddleware(authenticator SessionAuthenticator, cookieCfg SessionCookieConfig) func(http.Handler) http.Handler {
	cookieCfg = cookieCfg.withDefaults()
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if authenticator == nil {
				slog.ErrorContext(r.Context(), "session authenticator not configured", "code", "authenticator_unconfigured")
				http.Error(w, "service unavailable", http.StatusServiceUnavailable)
				return
			}
			cookie, err := r.Cookie(cookieCfg.Name)
			if err != nil || cookie == nil || cookie.Value == "" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			session, err := authenticator.Execute(r.Context(), cookie.Value)
			if err != nil {
				if isInvalidCredentialError(err) {
					clearSessionCookie(w, cookieCfg)
					http.Error(w, "unauthorized", http.StatusUnauthorized)
					return
				}
				// Database or infrastructure failure must never grant access.
				slog.ErrorContext(r.Context(), "session authentication failed", "code", "session_auth_unavailable")
				http.Error(w, "service unavailable", http.StatusServiceUnavailable)
				return
			}
			ctx := context.WithValue(r.Context(), authenticatedSessionContextKey{}, AuthenticatedSession{
				UserID:    session.UserID(),
				SessionID: session.ID(),
				FamilyID:  session.FamilyID(),
				Secret:    cookie.Value,
			})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func isInvalidCredentialError(err error) bool {
	return errors.Is(err, application.ErrInvalidSessionSecret) ||
		errors.Is(err, application.ErrSessionNotFound) ||
		errors.Is(err, application.ErrSessionExpired) ||
		errors.Is(err, application.ErrUserNotFound) ||
		errors.Is(err, application.ErrUserNotConfirmed) ||
		errors.Is(err, domain.ErrSessionReused) ||
		errors.Is(err, domain.ErrInvalidSessionState)
}
