package backup

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/deliciousbuding/metapi-go/store"
)

type magpiePlanCredential struct {
	SourceID   int64
	ProviderID string
	Name       string
	Secret     string
	Protocols  int
	Weight     int
	Enabled    bool
}

func magpieProviderKeys(p MagpieSourceProvider) []MagpieSourceKey {
	var out []MagpieSourceKey
	if p.Key != "" {
		out = append(out, MagpieSourceKey{Name: p.KeyName, Key: p.Key, Protocol: p.KeyProtocol, Weight: p.KeyWeight})
	}
	for _, key := range p.Keys {
		if key.Key != "" {
			out = append(out, key)
		}
	}
	return out
}

func magpieKeyProtocol(protocol string, channelMask int) (int, bool) {
	protocol = strings.ToLower(strings.TrimSpace(protocol))
	if protocol == "" {
		return channelMask, true
	}
	bit := map[string]int{
		"chat": store.DirectProtocolChat, "responses": store.DirectProtocolResponses,
		"anthropic": store.DirectProtocolMessages, "gemini": store.DirectProtocolGemini,
	}[protocol]
	if bit == 0 || channelMask&bit == 0 {
		return 0, false
	}
	return bit, true
}

func magpieCredentialServes(credential magpiePlanCredential, model string, accountModels map[string][]string) bool {
	allowed := accountModels[magpieKeyFingerprint(credential.Secret)]
	if len(allowed) == 0 {
		return true
	}
	for _, pattern := range allowed {
		if pattern == model || magpieGlobMatch(pattern, model) {
			return true
		}
	}
	return false
}

func uniqueCredentialName(name string, index int, used map[string]int) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = fmt.Sprintf("key-%d", index+1)
	}
	if used[name] == 0 {
		used[name] = 1
		return name
	}
	for suffix := index + 1; ; suffix++ {
		candidate := fmt.Sprintf("%s#%d", name, suffix)
		if used[candidate] == 0 {
			used[candidate] = 1
			return candidate
		}
	}
}

func magpieKeyFingerprint(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:5])
}
