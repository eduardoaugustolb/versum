package identityaccess

import (
	"net/http"
	"time"
)

const DefaultSessionCookieName = "versum_session"

type SessionCookieConfig struct {
	Name     string
	Path     string
	Domain   string
	Secure   bool
	SameSite http.SameSite
}

func (c SessionCookieConfig) withDefaults() SessionCookieConfig {
	if c.Name == "" {
		c.Name = DefaultSessionCookieName
	}
	if c.Path == "" {
		c.Path = "/"
	}
	if c.SameSite == 0 {
		c.SameSite = http.SameSiteLaxMode
	}
	return c
}

func setSessionCookie(w http.ResponseWriter, cfg SessionCookieConfig, secret string, expiresAt, now time.Time) {
	cfg = cfg.withDefaults()
	maxAge := int(expiresAt.Sub(now).Seconds())
	if maxAge < 0 {
		maxAge = 0
	}
	http.SetCookie(w, &http.Cookie{
		Name:     cfg.Name,
		Value:    secret,
		Path:     cfg.Path,
		Domain:   cfg.Domain,
		Expires:  expiresAt.UTC(),
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   cfg.Secure,
		SameSite: cfg.SameSite,
	})
}

func clearSessionCookie(w http.ResponseWriter, cfg SessionCookieConfig) {
	cfg = cfg.withDefaults()
	http.SetCookie(w, &http.Cookie{
		Name:     cfg.Name,
		Value:    "",
		Path:     cfg.Path,
		Domain:   cfg.Domain,
		Expires:  time.Unix(0, 0).UTC(),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   cfg.Secure,
		SameSite: cfg.SameSite,
	})
}
