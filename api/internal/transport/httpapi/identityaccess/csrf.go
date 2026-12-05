package identityaccess

import (
	"net/http"
	"net/url"
	"strings"
)

func csrfOriginMiddleware(allowedOrigins []string) func(http.Handler) http.Handler {
	allowed := make(map[string]struct{}, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		allowed[strings.ToLower(strings.TrimSpace(origin))] = struct{}{}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				next.ServeHTTP(w, r)
				return
			}
			if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			origin := extractRequestOrigin(r)
			if len(allowed) > 0 {
				if _, ok := allowed[origin]; !ok {
					http.Error(w, "forbidden", http.StatusForbidden)
					return
				}
			} else if origin != "" {
				// Without explicit allowlist, still reject browser cross-origin requests.
				u, err := url.Parse(origin)
				if err != nil || !strings.EqualFold(u.Host, r.Host) {
					http.Error(w, "forbidden", http.StatusForbidden)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func extractRequestOrigin(r *http.Request) string {
	if raw := strings.TrimSpace(r.Header.Get("Origin")); raw != "" {
		return normalizeOrigin(raw)
	}
	if raw := strings.TrimSpace(r.Header.Get("Referer")); raw != "" {
		return normalizeOrigin(raw)
	}
	return ""
}

func normalizeOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u == nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
}
