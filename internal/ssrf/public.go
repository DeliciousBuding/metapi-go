package ssrf

import (
	"net/netip"
	"strings"
)

// Public-only target policy.
//
// The site policy (site.go) deliberately keeps loopback / RFC1918 / ULA
// connectivity because operators run upstreams on private networks. Outbound
// targets that a session or a non-operator input controls — notification
// channels, SMTP, catalog sources — must not reach those ranges at all: they
// are server-side fetches to an address the caller chose, which is the SSRF
// primitive. NewPublicOnlyDialContext resolves once, rejects any non-public
// answer, and dials the pinned IP, so a hostname cannot pass validation and
// then resolve privately at dial time.

// RFC 6598 shared address space is private to the provider network.
var cgnatPrefix = netip.MustParsePrefix("100.64.0.0/10")

// IsUnsafePublicAddr reports whether addr is outside the global unicast range
// accepted for user/admin-controlled outbound traffic: unspecified, loopback,
// RFC1918, ULA (fc00::/7, which also covers GCP's fd20:ce::254 metadata
// endpoint), link-local, multicast, CGNAT (100.64.0.0/10, including Alibaba
// Cloud IMDS 100.100.100.200), NAT64 translation prefixes (64:ff9b::/96,
// 64:ff9b:1::/48), and the whole 0.0.0.0/8 "this network" block.
// IsUnspecified alone only matches 0.0.0.0; addresses such as 0.1.2.3
// are routed to the local stack on some kernels.
func IsUnsafePublicAddr(addr netip.Addr) bool {
	addr = addr.WithZone("").Unmap()
	return IsForbiddenSiteAddr(addr) || addr.IsLoopback() || addr.IsPrivate() || cgnatPrefix.Contains(addr)
}

// IsForbiddenPublicHost applies the hostname-level half of the public-only
// policy before DNS. Literal IPs are classified by IsUnsafePublicAddr;
// localhost aliases and zone-qualified literals are always rejected.
func IsForbiddenPublicHost(host string) bool {
	host = normalizePolicyHost(host)
	if host == "" || strings.Contains(host, "%") {
		return true
	}
	lower := strings.ToLower(host)
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") {
		return true
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return IsUnsafePublicAddr(addr)
	}
	return isMetadataHostname(host)
}

// NewPublicOnlyDialContext returns a DNS-pinning DialContext that only dials
// public addresses. Pass nil for resolver/dial to use the process defaults;
// tests inject fakes.
func NewPublicOnlyDialContext(resolver NetIPResolver, dial DialContextFunc) DialContextFunc {
	return newGuardedDialContext("outbound", resolver, dial, IsForbiddenPublicHost, IsUnsafePublicAddr)
}
