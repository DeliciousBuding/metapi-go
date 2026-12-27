package platform

import (
	"context"
	"math"
	"strconv"
	"strings"
)

func (n *NewApiAdapter) Checkin(ctx context.Context, baseURL, accessToken string, platformUserId *int, proxy *ProxyConfig) (*CheckinResult, error) {
	if isNewAPIPAT(accessToken) {
		return n.standardCheckin(ctx, baseURL, accessToken, platformUserId, proxy), nil
	}
	resolvedUserID := n.resolveUserID(ctx, baseURL, accessToken, platformUserId, proxy)

	var firstFailureMessage string

	tryCheckin := func(headers map[string]string) *CheckinResult {
		cookie := headers["Cookie"]
		if cookie != "" {
			// sign_in accepts only the cookie and XMLHttpRequest marker.
			signInHeaders := map[string]string{"Cookie": cookie, "X-Requested-With": "XMLHttpRequest"}
			resp, _ := fetchJSON(ctx, baseURL+"/api/user/sign_in", "POST", map[string]interface{}{}, signInHeaders, proxy)
			if success, _ := getBool(resp, "success"); success {
				return newAPICheckinResultFromResponse(resp, "checked in", "checked in failed")
			}
		}
		resp, err := fetchJSON(ctx, baseURL+"/api/user/checkin", "POST", nil, headers, proxy)
		if err == nil {
			if success, _ := getBool(resp, "success"); success {
				return newAPICheckinResultFromResponse(resp, "checkin success", "checkin failed")
			}
			if firstFailureMessage == "" {
				firstFailureMessage = extractResponseMessage(resp)
			}
		} else if cookie == "" {
			firstFailureMessage = err.Error()
		}
		if cookie == "" && firstFailureMessage != "" && !shouldFallbackToCookieCheckin(firstFailureMessage) {
			return &CheckinResult{Success: false, Message: firstFailureMessage}
		}
		return nil
	}
	for headers := range n.authThenCookies(accessToken, resolvedUserID, nil) {
		if result := tryCheckin(headers); result != nil {
			return result, nil
		}
	}
	altCookieUserID := n.probeAlternateUserIDByCookie(ctx, baseURL, accessToken, resolvedUserID, proxy)
	if altCookieUserID != nil {
		for headers := range n.cookieHeaderCandidates(accessToken, altCookieUserID) {
			if result := tryCheckin(headers); result != nil {
				return result, nil
			}
		}
	}

	if IsCheckinEndpointAbsent(firstFailureMessage) {
		cookieSessionMsg := n.detectCookieSessionFailure(ctx, baseURL, accessToken, []*int{resolvedUserID, altCookieUserID}, proxy)
		if cookieSessionMsg != "" {
			return &CheckinResult{Success: false, Message: cookieSessionMsg}, nil
		}
	}

	if firstFailureMessage == "" {
		firstFailureMessage = "checkin failed"
	}
	return &CheckinResult{Success: false, Message: firstFailureMessage}, nil
}

// newAPICheckinResultFromResponse normalizes the native New API award into
// the same monetary units as GetBalance. quota_awarded is the integer quota
// actually credited by this check-in, not the account's remaining quota.
func newAPICheckinResultFromResponse(resp map[string]interface{}, successMsg, failureMsg string) *CheckinResult {
	result := checkinResultFromResponse(resp, successMsg, failureMsg)
	if result.Success {
		if data, ok := getMap(resp, "data"); ok {
			if quota, ok := getFloat(data, "quota_awarded"); ok && quota >= 0 && !math.IsInf(quota, 0) && math.Trunc(quota) == quota {
				// Keep explicit zero distinct from an absent reward. Decimal
				// formatting also prevents 1 quota from becoming "2e-06",
				// which a decorated-reward text parser could read as 2.
				result.Reward = strconv.FormatFloat(quota/500000, 'f', -1, 64)
			}
		}
	}
	return result
}

func (n *NewApiAdapter) detectCookieSessionFailure(ctx context.Context, baseURL, accessToken string, candidateUserIDs []*int, proxy *ProxyConfig) string {
	for _, userID := range candidateUserIDs {
		if userID == nil {
			continue
		}
		resp, err := n.fetchUserSelfByCookie(ctx, baseURL, accessToken, userID, proxy)
		if err != nil || resp == nil {
			continue
		}
		if msg := extractResponseMessage(resp); isCookieSessionFailureMessage(msg) {
			return msg
		}
	}
	return ""
}

func shouldFallbackToCookieCheckin(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "unexpected token") ||
		strings.Contains(lower, "not valid json") ||
		strings.Contains(lower, "<html") ||
		strings.Contains(lower, "new-api-user") ||
		strings.Contains(lower, "access token") ||
		strings.Contains(lower, "unauthorized") ||
		strings.Contains(lower, "forbidden") ||
		strings.Contains(lower, "not login") ||
		strings.Contains(lower, "not logged") ||
		strings.Contains(lower, "invalid url") ||
		(strings.Contains(lower, "http 404") && strings.Contains(lower, "/api/user/checkin")) ||
		strings.Contains(lower, "未登录") ||
		strings.Contains(lower, "未提供")
}

func isCookieSessionFailureMessage(msg string) bool {
	// Session/cookie retry heuristic only — never marks accounts.status.
	// Non-auth classes (billing/model/validation/transient) must not look like
	// cookie session failures just because they mention "expired" or "token".
	switch ClassifyUpstreamError(0, msg) {
	case ClassExpired, ClassAuth:
		return true
	case ClassBilling, ClassModel, ClassValidation, ClassTransient:
		return false
	}
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "access token") ||
		strings.Contains(lower, "unauthorized") ||
		strings.Contains(lower, "forbidden") ||
		strings.Contains(lower, "new-api-user") ||
		strings.Contains(lower, "user id") ||
		strings.Contains(lower, "invalid token") ||
		strings.Contains(lower, "无权") ||
		strings.Contains(lower, "未登录") ||
		strings.Contains(lower, "未提供") ||
		strings.Contains(lower, "未授权") ||
		strings.Contains(lower, "not login") ||
		strings.Contains(lower, "not logged")
}

// --- GetBalance ---

func (n *NewApiAdapter) GetBalance(ctx context.Context, baseURL, accessToken string, platformUserId *int, proxy *ProxyConfig) (*BalanceInfo, error) {
	resolvedUserID := n.resolveUserID(ctx, baseURL, accessToken, platformUserId, proxy)

	data, failure := fetchBearerSelfData(ctx, baseURL, n.authHeaders(accessToken, resolvedUserID), proxy)
	if data == nil {
		data, _ = n.userSelfDataByCookie(ctx, baseURL, accessToken, resolvedUserID, proxy)
	}
	return balanceFromSelfData(data, failure, true)
}
