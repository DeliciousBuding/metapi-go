package config

import (
	"fmt"
	"net/netip"
	"strings"
)

// NormalizeIP normalizes an IP address string:
// - "::ffff:x.x.x.x" → "x.x.x.x" (IPv4-mapped IPv6 → pure IPv4)
// - "::1" → "127.0.0.1" (IPv6 loopback)
// - Other values are trimmed and returned as-is.
//
// Mirrors TS normalizeIp() exactly.
func NormalizeIP(raw string) string {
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

// IPAllowlist is immutable after compilation. Its zero value denies every IP.
type IPAllowlist struct {
	unrestricted bool
	prefixes     []netip.Prefix
}

func CompileIPAllowlist(entries []string) (IPAllowlist, error) {
	policy := IPAllowlist{unrestricted: len(entries) == 0}
	for i, entry := range entries {
		entry = strings.TrimSpace(entry)
		if addr, err := netip.ParseAddr(entry); err == nil && addr.Zone() == "" {
			addr = addr.Unmap()
			if addr.Is6() && addr.IsLoopback() {
				addr = netip.AddrFrom4([4]byte{127, 0, 0, 1})
			}
			policy.prefixes = append(policy.prefixes, netip.PrefixFrom(addr, addr.BitLen()))
			continue
		}
		if prefix, err := netip.ParsePrefix(entry); err == nil && prefix.Addr().Is4() {
			policy.prefixes = append(policy.prefixes, prefix)
			continue
		}
		return IPAllowlist{}, fmt.Errorf("entry %d must be an exact IP or IPv4 CIDR", i+1)
	}
	return policy, nil
}

func (p IPAllowlist) Allows(ip string) bool {
	if p.unrestricted {
		return true
	}
	addr, err := netip.ParseAddr(NormalizeIP(ip))
	if err != nil {
		return false
	}
	for _, prefix := range p.prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// ParseAdminIPAllowlist accepts JSON arrays and the legacy CSV string form.
func ParseAdminIPAllowlist(value any) ([]string, error) {
	var entries []string
	switch v := value.(type) {
	case []any:
		for i, item := range v {
			s, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("adminIpAllowlist entry %d must be a string", i+1)
			}
			entries = append(entries, s)
		}
	case string:
		if strings.TrimSpace(v) != "" {
			entries = strings.Split(v, ",")
		}
	default:
		return nil, fmt.Errorf("adminIpAllowlist must be an array of IP strings or a CSV string")
	}
	if _, err := CompileIPAllowlist(entries); err != nil {
		return nil, fmt.Errorf("adminIpAllowlist: %w", err)
	}
	list := make([]string, 0, len(entries))
	seen := map[string]bool{}
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if !seen[entry] {
			list = append(list, entry)
			seen[entry] = true
		}
	}
	return list, nil
}
