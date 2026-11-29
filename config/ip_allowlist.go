package config

import (
	"fmt"
	"net/netip"
	"strings"
)

// NormalizeIP returns a canonical spelling for an unscoped client address.
func NormalizeIP(raw string) string {
	ip := strings.TrimSpace(raw)
	if addr, ok := parseClientIP(ip); ok {
		return addr.String()
	}
	return ip
}

func parseClientIP(ip string) (netip.Addr, bool) {
	if addr, err := netip.ParseAddr(ip); err == nil && addr.Zone() == "" {
		return canonicalClientIP(addr), true
	}
	// Older clients put whitespace between the mapped prefix and dotted IPv4.
	if tail, ok := strings.CutPrefix(ip, "::ffff:"); ok {
		if v4, err := netip.ParseAddr(strings.TrimSpace(tail)); err == nil && v4.Is4() {
			return v4, true
		}
	}
	return netip.Addr{}, false
}

func canonicalClientIP(addr netip.Addr) netip.Addr {
	addr = addr.Unmap()
	if addr.Is6() && addr.IsLoopback() {
		return netip.AddrFrom4([4]byte{127, 0, 0, 1})
	}
	return addr
}

// IPAllowlist is immutable after compilation. Its zero value denies every IP.
type IPAllowlist struct {
	unrestricted bool
	prefixes     []netip.Prefix
}

func CompileIPAllowlist(entries []string) (IPAllowlist, error) {
	policy := IPAllowlist{unrestricted: len(entries) == 0}
	seen := make(map[netip.Prefix]struct{}, len(entries))
	for i, entry := range entries {
		entry = strings.TrimSpace(entry)
		var prefix netip.Prefix
		if addr, err := netip.ParseAddr(entry); err == nil && addr.Zone() == "" {
			addr = canonicalClientIP(addr)
			prefix = netip.PrefixFrom(addr, addr.BitLen())
		} else if cidr, err := netip.ParsePrefix(entry); err == nil && cidr.Addr().Is4() {
			prefix = cidr.Masked()
		} else {
			return IPAllowlist{}, fmt.Errorf("entry %d must be an exact IP or IPv4 CIDR", i+1)
		}
		if _, exists := seen[prefix]; !exists {
			seen[prefix] = struct{}{}
			policy.prefixes = append(policy.prefixes, prefix)
		}
	}
	return policy, nil
}

func (p IPAllowlist) Allows(ip string) bool {
	if p.unrestricted {
		return true
	}
	addr, ok := parseClientIP(strings.TrimSpace(ip))
	if !ok {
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
