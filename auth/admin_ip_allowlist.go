package auth

import (
	"net"
	"net/http"
	"strings"

	"github.com/deliciousbuding/metapi-go/config"
)

// ---------------------------------------------------------------------------
// IP extraction and normalization.
// ---------------------------------------------------------------------------

// extractClientIP extracts the client IP from RemoteAddr. Forwarded headers are
// intentionally ignored here; router.TrustedRealIP rewrites RemoteAddr only
// when the direct peer matches an explicitly configured trusted proxy CIDR.
func extractClientIP(r *http.Request) string {
	return config.NormalizeIP(stripPort(r.RemoteAddr))
}

// ClientIP returns the normalized client IP used by downstream IP policies.
// Exported for session loops that authorize beyond the HTTP middleware (the
// Responses WebSocket transport has no per-message *http.Request), so both
// paths derive the IP identically.
func ClientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	return extractClientIP(r)
}

func stripPort(addr string) string {
	if host, _, err := net.SplitHostPort(addr); err == nil {
		return host
	}
	return strings.Trim(addr, "[]")
}
