package platform

import (
	"context"
	"fmt"
	"strings"
)

// GetUserGroups: GET /api/user_group_map, fallback /api/user/self/groups.
func (o *OneApiAdapter) GetUserGroups(ctx context.Context, baseURL, accessToken string, platformUserId *int, proxy *ProxyConfig) ([]string, error) {
	endpoints := []string{"/api/user_group_map", "/api/user/self/groups"}
	groups, failure := fetchGroupEndpoints(ctx, baseURL, endpoints, authBearerHeaders(accessToken), proxy)
	if len(groups) > 0 {
		return groups, nil
	}
	if failure != "" {
		return nil, fmt.Errorf("%s", failure)
	}
	return []string{"default"}, nil
}

func fetchGroupEndpoints(ctx context.Context, baseURL string, endpoints []string, headers map[string]string, proxy *ProxyConfig) ([]string, string) {
	cookie := headers["Cookie"] != ""
	var firstFailure string
	for _, endpoint := range endpoints {
		resp, err := fetchJSON(ctx, baseURL+endpoint, "GET", nil, headers, proxy)
		if err != nil {
			if !cookie && firstFailure == "" {
				firstFailure = err.Error()
			}
			continue
		}
		if success, _ := getBool(resp, "success"); !success {
			if firstFailure == "" {
				firstFailure = resolveGroupFetchErrorMessage(resp)
			}
			// New API's cookie fallback also accepts a group map in this envelope.
			if !cookie {
				continue
			}
		}
		if groups := extractGroupKeys(resp); len(groups) > 0 {
			return dedupeStrings(groups), ""
		}
	}
	return nil, firstFailure
}

func resolveGroupFetchErrorMessage(payload map[string]interface{}) string {
	msg, _ := getString(payload, "message")
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return "failed to fetch groups"
	}
	// UX rewrite only — does not mark accounts.status. Prefer auth-related
	// classes; avoid rewriting pure billing/model/validation messages.
	if IsAuthRelatedUpstreamError(0, msg) || IsTokenExpiredError(0, msg) {
		return "账号会话可能已过期，请重新登录后再拉取分组"
	}
	// Keep a few historical session phrases that classify as auth.
	lower := strings.ToLower(msg)
	if strings.Contains(lower, "未登录") ||
		strings.Contains(lower, "not login") ||
		strings.Contains(lower, "not logged") ||
		strings.Contains(lower, "unauthorized") ||
		strings.Contains(lower, "forbidden") ||
		strings.Contains(lower, "invalid token") ||
		strings.Contains(lower, "access token") {
		// Exclude non-auth classes already handled by classifier above; if we
		// still land here, rewrite only when not clearly billing/model/validation.
		switch ClassifyUpstreamError(0, msg) {
		case ClassBilling, ClassModel, ClassValidation, ClassTransient:
			return msg
		default:
			return "账号会话可能已过期，请重新登录后再拉取分组"
		}
	}
	return msg
}

func extractGroupKeys(payload map[string]interface{}) []string {
	source := payload
	if data, ok := getMap(payload, "data"); ok {
		source = data
	}

	if source == nil {
		return nil
	}

	excluded := map[string]bool{
		"success": true, "message": true, "code": true, "data": true, "error": true,
	}

	keys := make([]string, 0, len(source))
	for k := range source {
		if !excluded[strings.ToLower(k)] && strings.TrimSpace(k) != "" {
			keys = append(keys, strings.TrimSpace(k))
		}
	}
	return keys
}

func dedupeStrings(items []string) []string {
	seen := make(map[string]bool)
	result := make([]string, 0, len(items))
	for _, item := range items {
		t := strings.TrimSpace(item)
		if t != "" && !seen[t] {
			seen[t] = true
			result = append(result, t)
		}
	}
	return result
}
