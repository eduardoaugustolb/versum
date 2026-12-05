package middleware

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// ClientIPResolver extracts the client IP from a request while honoring
// X-Forwarded-For only when the immediate peer belongs to a trusted proxy CIDR.
type ClientIPResolver struct {
	trusted []netip.Prefix
}

func NewClientIPResolver(trusted []netip.Prefix) ClientIPResolver {
	copied := make([]netip.Prefix, len(trusted))
	copy(copied, trusted)
	return ClientIPResolver{trusted: copied}
}

func (r ClientIPResolver) Resolve(req *http.Request) string {
	peerRaw := req.RemoteAddr
	if host, _, err := net.SplitHostPort(peerRaw); err == nil {
		peerRaw = host
	}
	peerAddr, err := netip.ParseAddr(strings.TrimSpace(peerRaw))
	if err != nil || !peerAddr.IsValid() {
		return peerRaw
	}
	if !r.isTrusted(peerAddr) {
		return peerAddr.String()
	}

	xff := req.Header.Get("X-Forwarded-For")
	if strings.TrimSpace(xff) == "" {
		return peerAddr.String()
	}

	parts := strings.Split(xff, ",")
	for i := len(parts) - 1; i >= 0; i-- {
		candidate := strings.TrimSpace(parts[i])
		addr, err := netip.ParseAddr(candidate)
		if err != nil || !addr.IsValid() {
			return peerAddr.String()
		}
		if !r.isTrusted(addr) {
			return addr.String()
		}
	}
	return peerAddr.String()
}

func (r ClientIPResolver) isTrusted(addr netip.Addr) bool {
	for _, prefix := range r.trusted {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}
