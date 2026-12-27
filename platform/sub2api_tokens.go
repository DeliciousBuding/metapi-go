package platform

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
)

type sub2apiKeyItem struct {
	id int
	ApiTokenInfo
}

func (s *Sub2ApiAdapter) GetAPITokens(ctx context.Context, baseURL, accessToken string, platformUserId *int, proxy *ProxyConfig) ([]ApiTokenInfo, error) {
	tokens, _, err := s.GetAPITokensComplete(ctx, baseURL, accessToken, platformUserId, proxy)
	return tokens, err
}

// GetAPITokensComplete reports whether a stable total accounts for every key.
// Legacy listings without a total can still supply keys for sync and discovery.
func (s *Sub2ApiAdapter) GetAPITokensComplete(ctx context.Context, baseURL, accessToken string, platformUserId *int, proxy *ProxyConfig) ([]ApiTokenInfo, bool, error) {
	listing, err := s.listAPIKeys(ctx, normalizeBaseURL(baseURL), accessToken, proxy)
	if err != nil {
		return nil, false, err
	}

	result := make([]ApiTokenInfo, len(listing.items))
	for i, item := range listing.items {
		result[i] = item.ApiTokenInfo
	}
	return result, listing.complete, nil
}

// GetAPIToken: returns first enabled token.
func (s *Sub2ApiAdapter) GetAPIToken(ctx context.Context, baseURL, accessToken string, platformUserId *int, proxy *ProxyConfig) (*string, error) {
	tokens, err := s.GetAPITokens(ctx, baseURL, accessToken, platformUserId, proxy)
	if err != nil {
		// Propagate: GetAPITokens now distinguishes "the upstream answered with no
		// tokens" (nil, nil below) from "we could not ask". Returning nil, nil here
		// re-hid the failure one level up, which is why the empty answer survived.
		return nil, err
	}
	return pickKeyForGroup(tokens, ""), nil
}

// pickKeyForGroup selects the first enabled key whose TokenGroup matches the
// user's group. Falls back to first-enabled when the group is empty, no keys
// match, or all group-matched keys are disabled. Returns nil when there are
// no keys at all.
func pickKeyForGroup(tokens []ApiTokenInfo, group string) *string {
	if len(tokens) == 0 {
		return nil
	}
	if strings.TrimSpace(group) != "" {
		for _, t := range tokens {
			if !t.Enabled {
				continue
			}
			if strings.TrimSpace(t.TokenGroup) == strings.TrimSpace(group) {
				k := t.Key
				return &k
			}
		}
	}
	for _, t := range tokens {
		if t.Enabled {
			k := t.Key
			return &k
		}
	}
	k := tokens[0].Key
	return &k
}

// CreateAPIToken: POST /api/v1/keys + POST /api/v1/api-keys.
func (s *Sub2ApiAdapter) CreateAPIToken(ctx context.Context, baseURL, accessToken string, platformUserId *int, options *CreateAPITokenOptions, proxy *ProxyConfig) (bool, error) {
	normalized := normalizeBaseURL(baseURL)

	payload := map[string]interface{}{}
	if options != nil && strings.TrimSpace(options.Name) != "" {
		payload["name"] = strings.TrimSpace(options.Name)
	} else {
		payload["name"] = "metapi"
	}

	if options != nil {
		if groupID, err := parseGroupID(options.Group); err == nil && groupID > 0 {
			payload["group_id"] = groupID
		}
		if expiresInDays := s.resolveExpiresInDays(options.ExpiredTime); expiresInDays > 0 {
			payload["expires_in_days"] = expiresInDays
		}
		if !options.UnlimitedQuota && options.RemainQuota > 0 {
			payload["quota"] = math.Max(0, options.RemainQuota)
		}
	}

	// Only an unsupported route warrants trying the other version. A timeout
	// or malformed response can follow an already committed write.
	headers := authBearerHeaders(accessToken)
	ctx = WithoutRequestRedirects(ctx)
	endpoint := sub2apiKeysPath
	resp, err := fetchJSON(ctx, normalized+endpoint, http.MethodPost, payload, headers, proxy)
	if err != nil && (strings.HasPrefix(err.Error(), "HTTP 404:") || strings.HasPrefix(err.Error(), "HTTP 405:")) {
		endpoint = sub2apiAltKeysPath
		resp, err = fetchJSON(ctx, normalized+endpoint, http.MethodPost, payload, headers, proxy)
	}
	if err == nil {
		err = s.parseSub2ApiEnvelope(resp, endpoint)
	}
	if err != nil {
		return false, fmt.Errorf("create upstream key: %w", err)
	}
	return true, nil
}

// DeleteAPIToken sends a single DELETE to the endpoint that supplied the ID.
func (s *Sub2ApiAdapter) DeleteAPIToken(ctx context.Context, baseURL, accessToken, tokenKey string, platformUserId *int, proxy *ProxyConfig) error {
	targetKey := normalizeTokenKeyForCompare(tokenKey)
	if targetKey == "" {
		return nil
	}

	normalized := normalizeBaseURL(baseURL)
	listing, err := s.listAPIKeys(ctx, normalized, accessToken, proxy)
	if err != nil {
		return err
	}

	for _, item := range listing.items {
		if normalizeTokenKeyForCompare(item.Key) != targetKey {
			continue
		}
		endpoint := fmt.Sprintf("%s/%d", listing.endpoint, item.id)
		resp, err := fetchJSON(WithoutRequestRedirects(ctx), normalized+endpoint, http.MethodDelete, nil, authBearerHeaders(accessToken), proxy)
		if err == nil {
			err = s.parseSub2ApiEnvelope(resp, endpoint)
		}
		if err != nil {
			return fmt.Errorf("delete upstream key %d: %w", item.id, err)
		}
		return nil
	}
	if !listing.complete {
		return fmt.Errorf("cannot confirm upstream key absence: incomplete listing")
	}
	return nil
}

func (s *Sub2ApiAdapter) resolveExpiresInDays(expiredTime int64) int {
	if expiredTime <= 0 {
		return 0
	}

	var expiresAtMs int64
	if expiredTime > 10_000_000_000 {
		expiresAtMs = expiredTime
	} else {
		expiresAtMs = expiredTime * 1000
	}

	deltaMs := expiresAtMs - time.Now().UnixMilli()
	days := int(math.Max(1, math.Ceil(float64(deltaMs)/float64(24*60*60*1000))))
	if days > 3650 {
		days = 3650
	}
	return days
}

func parseSub2APIKey(m map[string]any) (sub2apiKeyItem, error) {
	id, ok := getFloat(m, "id")
	if !ok || id <= 0 || id > 1<<53-1 || id != float64(int(id)) {
		return sub2apiKeyItem{}, fmt.Errorf("invalid key id")
	}
	key, _ := getString(m, "key")
	key = strings.TrimSpace(key)
	if key == "" {
		return sub2apiKeyItem{}, fmt.Errorf("missing key")
	}
	name, _ := getString(m, "name")
	name = strings.TrimSpace(name)
	if name == "" {
		name = fmt.Sprintf("token-%d", int(id))
	}

	enabled := true
	switch v := m["status"].(type) {
	case bool:
		enabled = v
	case float64:
		enabled = v == 1
	case string:
		lower := strings.ToLower(strings.TrimSpace(v))
		enabled = lower != "inactive" && lower != "disabled" && lower != "false" && lower != "0" && lower != "off"
	}

	tokenGroup := ""
	if gid, ok := m["group_id"].(float64); ok && gid > 0 {
		tokenGroup = fmt.Sprintf("%d", int(gid))
	} else if g, ok := getString(m, "group_name"); ok {
		tokenGroup = g
	} else if g, ok := getString(m, "group"); ok {
		tokenGroup = g
	}

	return sub2apiKeyItem{
		id:           int(id),
		ApiTokenInfo: ApiTokenInfo{Name: name, Key: key, Enabled: enabled, TokenGroup: tokenGroup},
	}, nil
}

func parseGroupID(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, fmt.Errorf("empty")
	}
	var id int
	_, err := fmt.Sscanf(raw, "%d", &id)
	return id, err
}
