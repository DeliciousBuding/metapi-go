// Browser write protection for admin and user sessions. SameSite cookies
// alone don't distinguish sibling subdomains or different ports.
package auth

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/deliciousbuding/metapi-go/internal/trustedproxy"
)

// SameOriginGuard checks browser writes against this host and any explicitly
// allowed origins. User routes never inherit admin CORS exceptions.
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

			origin := strings.TrimSpace(r.Header.Get("Origin"))
			site := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
			if len(r.Header.Values("Origin")) > 1 || len(r.Header.Values("Sec-Fetch-Site")) > 1 {
				writeCrossSiteRejected(w)
				return
			}
			if allowed[strings.ToLower(origin)] {
				next.ServeHTTP(w, r)
				return
			}
			// A conflicting Fetch Metadata signal takes precedence even when
			// the supplied Origin matches the internal HTTP listener.
			switch site {
			case "", "none", "same-origin":
			default:
				writeCrossSiteRejected(w)
				return
			}
			if origin != "" && !originAllowed(origin, site, r) {
				if site != "none" && !trustedproxy.IsHTTPS(r) && isHTTPSOrigin(origin, r) {
					writeReverseProxyOriginRejected(w)
				} else {
					writeCrossSiteRejected(w)
				}
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func originAllowed(origin, site string, r *http.Request) bool {
	if trustedproxy.IsHTTPS(r) {
		return isHTTPSOrigin(origin, r)
	}
	if strings.EqualFold(origin, "http://"+r.Host) {
		return true
	}
	// Browsers control Sec-Fetch-Site. It can confirm an HTTPS page is
	// writing to its own host and port across a TLS terminator. It cannot
	// overwrite a trusted protocol or authorize any forwarding headers.
	return site == "same-origin" && isHTTPSOrigin(origin, r) && trustedproxy.ForwardedProto(r) == ""
}

func isHTTPSOrigin(origin string, r *http.Request) bool {
	return r.Host != "" && strings.EqualFold(origin, "https://"+r.Host)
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
	writeJSON(w, http.StatusForbidden, jsonErrorWithCode("Cross-site request rejected", ErrorCodeAuthCrossSiteRejected))
}

func writeReverseProxyOriginRejected(w http.ResponseWriter) {
	writeJSON(w, http.StatusForbidden, map[string]string{
		"error":     "HTTPS origin received over HTTP. Preserve Host, forward X-Forwarded-Proto and set TRUSTED_PROXY_CIDRS to the actual proxy peer. ADMIN_CORS_ALLOWED_ORIGINS only applies to admin routes.",
		"errorCode": ErrorCodeAuthCrossSiteRejected,
		"reason":    "httpsProxySchemeMismatch",
	})
}
