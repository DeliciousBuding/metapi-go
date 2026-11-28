package router

import (
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/internal/trustedproxy"
)

// TrustedRealIP reads X-Forwarded-For / X-Real-IP only from explicitly
// configured proxy CIDRs, and resolves the client by walking the forwarded
// chain from the right, skipping the hops that belong to those CIDRs. Direct
// clients cannot spoof rate-limit or admin allowlist identity by sending
// forwarded headers themselves.
func TrustedRealIP(cfg *config.Config) func(http.Handler) http.Handler {
	var prefixes []netip.Prefix
	if cfg != nil {
		prefixes = parseTrustedProxyPrefixes(cfg.TrustedProxyCidrs)
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if len(prefixes) > 0 && isTrustedProxyPeer(r.RemoteAddr, prefixes) {
				// Downstream consumers (cookie Secure, exported base URLs)
				// use this marker to decide whether X-Forwarded-* may be
				// believed; direct clients never get it (audit L26/L27).
				r = r.WithContext(trustedproxy.WithTrust(r.Context()))
				if ip := forwardedClientIP(r, prefixes); ip != "" {
					r.RemoteAddr = ip
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func parseTrustedProxyPrefixes(raw []string) []netip.Prefix {
	prefixes := make([]netip.Prefix, 0, len(raw))
	for _, item := range raw {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(item))
		if err == nil {
			prefixes = append(prefixes, prefix)
		}
	}
	return prefixes
}

func isTrustedProxyPeer(remoteAddr string, prefixes []netip.Prefix) bool {
	addr, ok := remoteAddrIP(remoteAddr)
	if !ok {
		return false
	}
	return addrInPrefixes(addr, prefixes)
}

// remoteAddrIP extracts the peer address from http.Request.RemoteAddr, which
// carries "host:port" for IPv4 and "[host]:port" for IPv6.
func remoteAddrIP(remoteAddr string) (netip.Addr, bool) {
	host := remoteAddr
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func addrInPrefixes(addr netip.Addr, prefixes []netip.Prefix) bool {
	for _, prefix := range prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// forwardedClientIP resolves the client address out of the forwarded headers of
// a request that already passed the trusted-peer gate.
//
// Reverse proxies append to X-Forwarded-For (nginx: proxy_set_header
// X-Forwarded-For $proxy_add_x_forwarded_for), so the chain reads
// [values the client injected..., real client, proxy hops...] and its left-most
// entry is attacker controlled input. It is therefore walked from the right the
// way nginx real_ip_recursive and RFC 7239 consumers do: entries inside
// TRUSTED_PROXY_CIDRS are hops and get skipped, and the first entry outside them
// is the client.
func forwardedClientIP(r *http.Request, prefixes []netip.Prefix) string {
	chain := forwardedAddrChain(r.Header.Values("X-Forwarded-For"))
	if len(chain) == 0 {
		// X-Forwarded-For carried no address at all: keep the single-value
		// fallback, still behind the trusted-peer gate.
		return normalizeForwardedIP(r.Header.Get("X-Real-IP"))
	}
	// The direct peer terminates the chain; the caller already proved it is a
	// trusted proxy, so it is one more hop to skip rather than the client.
	if peer, ok := remoteAddrIP(r.RemoteAddr); ok {
		chain = append(chain, peer)
	}
	for i := len(chain) - 1; i >= 0; i-- {
		if !addrInPrefixes(chain[i], prefixes) {
			return chain[i].String()
		}
	}
	// Every hop is trusted, e.g. internal proxies in front of an internal client.
	// Return the left-most entry instead of nothing so per-IP rate limits keep a
	// stable key rather than collapsing every such caller into one bucket.
	return chain[0].String()
}

// forwardedAddrChain expands every X-Forwarded-For header into the hop list it
// describes, keeping wire order: proxies append, so header order followed by
// in-header order runs from the original client to the closest proxy. Entries
// that are not addresses are dropped.
func forwardedAddrChain(values []string) []netip.Addr {
	chain := make([]netip.Addr, 0, len(values)+1)
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			if addr := parseForwardedAddr(part); addr.IsValid() {
				chain = append(chain, addr)
			}
		}
	}
	return chain
}

func normalizeForwardedIP(raw string) string {
	if addr := parseForwardedAddr(raw); addr.IsValid() {
		return addr.String()
	}
	return ""
}

// parseForwardedAddr parses one forwarded-header entry, tolerating the bracketed
// IPv6 form some proxies emit, and unmaps IPv4-mapped addresses so chain entries
// match TRUSTED_PROXY_CIDRS exactly the way the peer does.
func parseForwardedAddr(raw string) netip.Addr {
	raw = strings.Trim(strings.TrimSpace(raw), "[]")
	if raw == "" {
		return netip.Addr{}
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return netip.Addr{}
	}
	return addr.Unmap()
}
