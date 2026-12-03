package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/eduardoaugustolb/versum/api/internal/transport/httpapi/middleware"
)

func TestClientIPResolver(t *testing.T) {
	resolver := middleware.NewClientIPResolver([]netip.Prefix{
		netip.MustParsePrefix("127.0.0.1/32"),
		netip.MustParsePrefix("10.0.0.0/8"),
	})

	tests := []struct {
		name       string
		remoteAddr string
		xff        string
		want       string
	}{
		{
			name:       "direct connection ignores forged xff",
			remoteAddr: "198.51.100.9:44321",
			xff:        "203.0.113.5",
			want:       "198.51.100.9",
		},
		{
			name:       "trusted proxy uses xff client",
			remoteAddr: "127.0.0.1:50000",
			xff:        "203.0.113.5",
			want:       "203.0.113.5",
		},
		{
			name:       "trusted proxy chain skips trusted hops right to left",
			remoteAddr: "10.1.2.3:8080",
			xff:        "198.51.100.99, 203.0.113.7, 10.0.0.4",
			want:       "203.0.113.7",
		},
		{
			name:       "malformed xff falls back to peer",
			remoteAddr: "127.0.0.1:50000",
			xff:        "not-an-ip",
			want:       "127.0.0.1",
		},
		{
			name:       "missing xff from trusted proxy uses peer",
			remoteAddr: "127.0.0.1:50000",
			xff:        "",
			want:       "127.0.0.1",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tc.remoteAddr
			if tc.xff != "" {
				req.Header.Set("X-Forwarded-For", tc.xff)
			}
			if got := resolver.Resolve(req); got != tc.want {
				t.Fatalf("Resolve() = %q, want %q", got, tc.want)
			}
		})
	}
}
