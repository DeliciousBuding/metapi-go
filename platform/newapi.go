package platform

import (
	"context"
	"strings"
)

// NewApiAdapter handles NewAPI platforms with full cookie fallback, shield challenge,
// user-ID probing, and 7-header injection. Serves as the base for AnyRouterAdapter.
type NewApiAdapter struct {
	*BaseAdapter
}

// Detect probes GET /api/status and checks success===true and that
// data.system_name's value names a NewAPI fork. one-api v0.6.10 also ships
// system_name (default "One API"), so mere presence of the key misdetects
// one-api as new-api; the value-based check keeps the two apart.
// Known NewAPI fork aliases (vo-api/super-api/rix-api/neo-api) short-circuit
// via URL keyword so shield/WAF-fronted deployments whose /api/status probe is
// blocked still get detected.
// Operators who rename SYSTEM_NAME to something unrelated degrade to manual
// platform selection — acceptable for an auto-detect heuristic.
func (n *NewApiAdapter) Detect(ctx context.Context, url string) (bool, error) {
	lower := strings.ToLower(url)
	for _, kw := range []string{"vo-api", "super-api", "rix-api", "neo-api"} {
		if strings.Contains(lower, kw) {
			return true, nil
		}
	}

	data := probeOneAPIStatus(ctx, url)
	systemName, hasSystemName := getString(data, "system_name")
	if !hasSystemName {
		return false, nil
	}
	folded := strings.ToLower(systemName)
	return strings.Contains(folded, "newapi") || strings.Contains(folded, "new api"), nil
}

func (n *NewApiAdapter) GetUserInfo(ctx context.Context, baseURL, accessToken string, platformUserId *int, proxy *ProxyConfig) (*UserInfo, error) {
	data, _ := fetchBearerSelfData(ctx, baseURL, authBearerHeaders(accessToken), proxy)
	if data == nil {
		data, _ = n.userSelfDataByCookie(ctx, baseURL, accessToken, platformUserId, proxy)
	}
	if data == nil {
		return nil, nil
	}
	return parseUserInfo(data), nil
}

func (n *NewApiAdapter) VerifyToken(ctx context.Context, baseURL, token string, platformUserId *int, proxy *ProxyConfig) (*TokenVerifyResult, error) {
	// A scoped dashboard PAT is not a relay key. Key inventory and reveal
	// are separate grants, checked by token sync after the account is saved.
	if isNewAPIPAT(token) {
		data, _, id, err := n.dashboardProfile(ctx, baseURL, token, platformUserId, proxy)
		if err != nil {
			return nil, err
		}
		balance := parseOneApiStyleBalance(data, 500000, true)
		return &TokenVerifyResult{TokenType: "session", UserInfo: parseUserInfo(data), PlatformUserID: id, Balance: &balance}, nil
	}

	// Try API key path first (/v1/models). nil ladder: here a rung that produces
	// nothing is a signal to try the next credential shape, not a failure to report.
	openAIModels := n.getOpenAIModels(ctx, baseURL, token, proxy, nil)
	if len(openAIModels) > 0 {
		return &TokenVerifyResult{TokenType: "apikey", Models: openAIModels}, nil
	}

	// Try Bearer direct
	resp, err := fetchJSON(ctx, baseURL+"/api/user/self", "GET", nil, n.authHeaders(token, platformUserId), proxy)
	if data := successfulData(resp); data != nil {
		return n.verifiedSession(ctx, baseURL, token, data, getIntPtr(data, "id"), proxy)
	}

	// Both a JSON message and a transport error can request the New-Api-User header.
	message, _ := getString(resp, "message")
	if err != nil {
		message = err.Error()
	}
	if platformUserId == nil && strings.Contains(strings.ToLower(message), "new-api-user") {
		result, err := n.verifyWithUserIDHeader(ctx, baseURL, token, proxy)
		if err != nil || result != nil {
			return result, err
		}
	}
	if data, userID := n.userSelfDataByCookie(ctx, baseURL, token, platformUserId, proxy); data != nil {
		return n.verifiedSession(ctx, baseURL, token, data, userID, proxy)
	}
	return &TokenVerifyResult{TokenType: "unknown"}, nil
}

// verifyWithUserIDHeader retries /api/user/self with the New-Api-User header.
// Used when a site reports "New-Api-User header not provided" (as HTTP 200 with
// a message or as HTTP 401). Returns nil when the retry does not yield a
// verified session.
func (n *NewApiAdapter) verifyWithUserIDHeader(ctx context.Context, baseURL, token string, proxy *ProxyConfig) (*TokenVerifyResult, error) {
	userID := n.probeUserID(ctx, baseURL, token, proxy)
	if userID == nil {
		return nil, nil
	}
	resp, err := fetchJSON(ctx, baseURL+"/api/user/self", "GET", nil, n.authHeaders(token, userID), proxy)
	if err != nil {
		return nil, nil
	}
	data := successfulData(resp)
	if data == nil {
		return nil, nil
	}
	return n.verifiedSession(ctx, baseURL, token, data, userID, proxy)
}

func (n *NewApiAdapter) verifiedSession(ctx context.Context, baseURL, token string, data map[string]interface{}, userID *int, proxy *ProxyConfig) (*TokenVerifyResult, error) {
	userInfo := parseUserInfo(data)
	balance := parseOneApiStyleBalance(data, 500000, true)
	apiToken, apiTokenErr := n.getAPITokenWithUser(ctx, baseURL, token, userID, proxy)
	if apiTokenErr != nil {
		return nil, apiTokenErr
	}
	apiTokenStr := ""
	if apiToken != nil {
		apiTokenStr = *apiToken
	}
	return &TokenVerifyResult{
		TokenType: "session",
		UserInfo:  userInfo,
		Balance:   &balance,
		APIToken:  apiTokenStr,
	}, nil
}

func (n *NewApiAdapter) GetSiteAnnouncements(ctx context.Context, baseURL, accessToken string, platformUserId *int, proxy *ProxyConfig) ([]SiteAnnouncement, error) {
	return fetchNoticeAnnouncements(ctx, baseURL, proxy)
}
