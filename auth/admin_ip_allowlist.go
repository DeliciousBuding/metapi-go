package auth

import (
	"net/http"
	"net/netip"
	"strings"
)

// ---------------------------------------------------------------------------
// IP extraction and normalization.
// ---------------------------------------------------------------------------

// extractClientIP extracts the client IP from RemoteAddr. Forwarded headers are
// intentionally ignored here; router.TrustedRealIP rewrites RemoteAddr only
// when the direct peer matches an explicitly configured trusted proxy CIDR.
func extractClientIP(r *http.Request) string {
	return normalizeIP(stripPort(r.RemoteAddr))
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

// stripPort removes the port suffix from an "IP:port" string.
// If there is no colon, returns the string as-is.
// For IPv6 addresses like "[::1]:1234", strips the brackets and port.
func stripPort(addr string) string {
	// Handle IPv6 bracket notation: [::1]:1234
	if strings.HasPrefix(addr, "[") {
		if idx := strings.LastIndex(addr, "]"); idx >= 0 {
			return addr[1:idx]
		}
		return addr
	}
	// IPv4: 1.2.3.4:1234
	if idx := strings.LastIndexByte(addr, ':'); idx >= 0 {
		return addr[:idx]
	}
	return addr
}

// normalizeIP normalizes an IP address string:
// - "::ffff:x.x.x.x" → "x.x.x.x" (IPv4-mapped IPv6 → pure IPv4)
// - "::1" → "127.0.0.1" (IPv6 loopback)
// - Other values are trimmed and returned as-is.
//
// Mirrors TS normalizeIp() exactly.
func normalizeIP(raw string) string {
	ip := strings.TrimSpace(raw)
	if ip == "" {
		return ""
	}
	if strings.HasPrefix(ip, "::ffff:") {
		return strings.TrimSpace(ip[len("::ffff:"):])
	}
	if ip == "::1" {
		return "127.0.0.1"
	}
	return ip
}

// ---------------------------------------------------------------------------
// IP allowlist parsing and matching.
// ---------------------------------------------------------------------------

// parsedAllowlistEntry represents a single parsed allowlist entry.
type parsedAllowlistEntry struct {
	kind       string // "exact" or "cidr"
	exactIP    string // normalized IP string for exact match
	cidrPrefix netip.Prefix
}

// parseAllowlist converts a list of raw allowlist strings into parsed entries.
// Invalid entries are silently skipped (matches TS parseAllowlistEntry → null).
// Use parseAllowlistWithDiagnostics when you need to surface skipped entries
// (e.g. startup warnings for a misconfigured ADMIN_IP_ALLOWLIST).
func parseAllowlist(entries []string) []parsedAllowlistEntry {
	parsed, _ := parseAllowlistWithDiagnostics(entries)
	return parsed
}

// parseAllowlistWithDiagnostics mirrors parseAllowlist but also returns the
// raw entries that were non-empty yet could not be parsed into an exact IP or
// IPv4 CIDR. Callers (e.g. AdminAuth) log these so operators notice a typo'd
// allowlist instead of believing the restriction is active. Whitespace-only
// entries are intentionally not reported — they are no-ops, not misconfig.
func parseAllowlistWithDiagnostics(entries []string) ([]parsedAllowlistEntry, []string) {
	result := make([]parsedAllowlistEntry, 0, len(entries))
	var invalid []string
	for _, raw := range entries {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}

		slashIdx := strings.IndexByte(entry, '/')
		if slashIdx < 0 {
			// Exact IP match
			normalized := normalizeIP(entry)
			if normalized == "" {
				invalid = append(invalid, entry)
				continue
			}
			// Validate it's a real IP (or at least non-empty after normalization)
			if _, err := netip.ParseAddr(normalized); err != nil {
				invalid = append(invalid, entry)
				continue
			}
			result = append(result, parsedAllowlistEntry{
				kind:    "exact",
				exactIP: normalized,
			})
			continue
		}

		// CIDR match — only supports IPv4 CIDR (matches TS behavior)
		// Check for multiple slashes (invalid)
		if strings.IndexByte(entry[slashIdx+1:], '/') >= 0 {
			invalid = append(invalid, entry)
			continue
		}

		networkIP := normalizeIP(entry[:slashIdx])
		prefixText := strings.TrimSpace(entry[slashIdx+1:])

		// Must be a valid IPv4 address and a numeric prefix
		addr, err := netip.ParseAddr(networkIP)
		if err != nil || !addr.Is4() {
			invalid = append(invalid, entry)
			continue
		}

		// Build the CIDR string and parse
		prefix, err := netip.ParsePrefix(networkIP + "/" + prefixText)
		if err != nil {
			invalid = append(invalid, entry)
			continue
		}

		// TS only supports prefix 0-32 for IPv4
		if !prefix.Addr().Is4() {
			invalid = append(invalid, entry)
			continue
		}

		result = append(result, parsedAllowlistEntry{
			kind:       "cidr",
			cidrPrefix: prefix,
		})
	}
	return result, invalid
}

// isIPAllowed checks whether the given client IP is allowed by the allowlist.
// An empty allowlist means ALL IPs are allowed.
//
// Matching logic mirrors TS isIpAllowed():
// - exact entries: compare normalized IP strings
// - CIDR entries: only match IPv4 clients; pure IPv6 clients cannot pass CIDR checks
func isIPAllowed(clientIP string, allowlist []parsedAllowlistEntry) bool {
	if len(allowlist) == 0 {
		return true // empty allowlist = allow all
	}

	normalized := normalizeIP(clientIP)
	if normalized == "" {
		return false
	}

	clientAddr, clientParseErr := netip.ParseAddr(normalized)
	clientIsAddr := clientParseErr == nil

	for _, entry := range allowlist {
		switch entry.kind {
		case "exact":
			if entry.exactIP == normalized {
				return true
			}
		case "cidr":
			// CIDR entries only match IPv4 clients (matches TS: parseIpv4Value for CIDR)
			if !clientIsAddr || !clientAddr.Is4() {
				continue
			}
			if entry.cidrPrefix.Contains(clientAddr) {
				return true
			}
		}
	}
	return false
}
