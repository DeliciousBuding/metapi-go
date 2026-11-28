package auth

import (
	"log/slog"
	"strings"

	"github.com/deliciousbuding/metapi-go/config"
)

// toPolicyFromView derives a DownstreamRoutingPolicy from a managed key view.
// Managed keys default to DenyAllWhenEmpty=true (deny all models when no
// patterns/routes are configured).
func toPolicyFromView(v *managedKeyView) DownstreamRoutingPolicy {
	return DownstreamRoutingPolicy{
		UserRouteIDs:           v.UserRouteIDs,
		AccessPolicy:           v.AccessPolicy,
		SupportedModels:        normalizeStringSlice(v.SupportedModels),
		AllowedRouteIDs:        normalizeInt64Slice(v.AllowedRouteIDs),
		SiteWeightMultipliers:  normalizeSiteWeightMap(v.SiteWeightMultipliers),
		KeyWeight:              v.KeyWeight,
		ExcludedSiteIDs:        normalizeInt64Slice(v.ExcludedSiteIDs),
		ExcludedCredentialRefs: normalizeExcludedRefs(v.ExcludedCredentialRefs),
		AllowedSiteIDs:         normalizeInt64Slice(v.AllowedSiteIDs),
		AllowedCredentialRefs:  normalizeExcludedRefs(v.AllowedCredentialRefs),
		DenyAllWhenEmpty:       true, // managed keys default to deny-all
	}
}

// splitIPList splits a TEXT blob of newline/comma-separated IP/CIDR entries
// into a clean []string (empty/whitespace entries dropped). Mirrors the format
// the admin UI stores; the policy compiler validates the resulting entries.
func splitIPList(raw *string) []string {
	if raw == nil {
		return nil
	}
	s := strings.TrimSpace(*raw)
	if s == "" {
		return nil
	}
	s = strings.ReplaceAll(s, "\r", "\n")
	parts := strings.Split(s, "\n")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		// Allow comma-separated within a single line too.
		for _, entry := range strings.Split(p, ",") {
			entry = strings.TrimSpace(entry)
			if entry != "" {
				out = append(out, entry)
			}
		}
	}
	if len(out) == 0 {
		return []string{s} // Nonblank separators alone are a malformed restriction.
	}
	return out
}

// CheckDownstreamKeyIP reports whether a managed key permits a client IP.
func CheckDownstreamKeyIP(key *managedKeyView, clientIP string) (bool, string) {
	if key == nil {
		return true, ""
	}
	if entries := splitIPList(key.IPBlocklist); len(entries) > 0 {
		policy, err := config.CompileIPAllowlist(entries)
		if err != nil {
			slog.Error("invalid downstream IP blocklist; denying access", "keyID", key.ID, "reason", err)
			return false, "ip_blocked"
		}
		if strings.TrimSpace(clientIP) == "" || policy.Allows(clientIP) {
			return false, "ip_blocked"
		}
	}
	if entries := splitIPList(key.IPAllowlist); len(entries) > 0 {
		policy, err := config.CompileIPAllowlist(entries)
		if err != nil {
			slog.Error("invalid downstream IP allowlist; denying access", "keyID", key.ID, "reason", err)
		}
		if !policy.Allows(clientIP) {
			return false, "ip_not_allowed"
		}
	}
	return true, ""
}

func normalizeStringSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func normalizeInt64Slice(s []int64) []int64 {
	if s == nil {
		return []int64{}
	}
	return s
}

func normalizeSiteWeightMap(m map[int64]float64) map[int64]float64 {
	if m == nil {
		return map[int64]float64{}
	}
	return m
}

func normalizeExcludedRefs(r []ExcludedCredentialRef) []ExcludedCredentialRef {
	if r == nil {
		return []ExcludedCredentialRef{}
	}
	return r
}
