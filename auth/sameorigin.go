// metapi-go/auth — cross-site request guard for cookie-authenticated admin
// surfaces.
//
// The admin UI authenticates with a SameSite=Strict cookie, which blocks
// cross-site requests but not same-site ones: a sibling subdomain (or another
// service on the same host) is "same-site" and can still drive state-changing
// requests. Browsers send Origin on unsafe requests and Sec-Fetch-Site on all
// fetch/navigation requests, so comparing them closes the sibling-subdomain
// and same-host-other-port gaps without affecting non-browser clients
// (curl/scripts send neither header).
package auth

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/deliciousbuding/metapi-go/internal/trustedproxy"
)

// SameOriginGuard rejects state-changing requests whose declaring origin does
// not match the trusted request scheme and host. allowedOrigins is an explicit list of extra
// origins (scheme://host[:port]) accepted for deployments that front the API
// with a different public host; comparison is exact on the serialized origin.
func SameOriginGuard(allowedOrigins []string) func(http.Handler) http.Handler {
	allowed := make(map[string]bool, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		if normalized, ok := normalizeOrigin(origin); ok {
			allowed[normalized] = true
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				next.ServeHTTP(w, r)
				return
			}

			if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
				if !originAllowed(origin, r, allowed) {
					if isHTTPSProxySchemeMismatch(origin, r) {
						writeReverseProxyOriginRejected(w)
					} else {
						writeCrossSiteRejected(w)
					}
					return
				}
				next.ServeHTTP(w, r)
				return
			}

			// No Origin: browsers still declare same-site vs same-origin via
			// Fetch Metadata. Reject same-site (sibling subdomain, another port
			// on the same registrable domain); older browsers omit the header
			// and fall through to the SameSite=Strict cookie as before.
			switch strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))) {
			case "cross-site", "same-site":
				writeCrossSiteRejected(w)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func originAllowed(origin string, r *http.Request, allowed map[string]bool) bool {
	scheme := "http"
	if trustedproxy.IsHTTPS(r) {
		scheme = "https"
	}
	return strings.EqualFold(origin, scheme+"://"+r.Host) || allowed[strings.ToLower(origin)]
}

// isHTTPSProxySchemeMismatch detects the common reverse-proxy misconfiguration
// where browsers connect over HTTPS (sending Origin: https://<Host>) while the
// container listens on plain HTTP without TRUSTED_PROXY_CIDRS trusting the proxy.
func isHTTPSProxySchemeMismatch(origin string, r *http.Request) bool {
	return !trustedproxy.IsHTTPS(r) && strings.EqualFold(origin, "https://"+r.Host)
}

func normalizeOrigin(raw string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", false
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") {
		return "", false
	}
	return strings.ToLower(parsed.Scheme + "://" + parsed.Host), true
}

func writeCrossSiteRejected(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write([]byte(`{"error":"Cross-site request rejected","errorCode":"authCrossSiteRejected"}`))
}

func writeReverseProxyOriginRejected(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write([]byte(`{"error":"Cross-site request rejected: origin uses https while the server sees http; behind an HTTPS reverse proxy, set TRUSTED_PROXY_CIDRS or ADMIN_CORS_ALLOWED_ORIGINS","errorCode":"authCrossSiteRejected"}`))
}
