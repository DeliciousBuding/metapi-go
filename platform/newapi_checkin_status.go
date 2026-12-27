package platform

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// CheckinUnconfirmed marks a submission whose effect cannot yet be verified.
// The runner must not replay it based on a nested transport error.
const CheckinUnconfirmed = "check-in not confirmed"

func isNewAPIPAT(token string) bool {
	return strings.HasPrefix(stripBearerPrefix(token), "nap_")
}

// NewAPIDashboardPAT recognizes the scoped dashboard credential when a user
// pastes it into a site form. The prefix has no meaning on other platforms.
func NewAPIDashboardPAT(platformName, token string) string {
	switch NormalizePlatformAlias(platformName) {
	case "new-api", "anyrouter":
		if isNewAPIPAT(token) {
			return stripBearerPrefix(token)
		}
	}
	return ""
}

// The profile identifies the account before any wallet write. Only a read may
// select a credential shape. The status checks and POST use that same identity.
func (n *NewApiAdapter) dashboardProfile(ctx context.Context, baseURL, token string, expected *int, proxy *ProxyConfig) (map[string]any, map[string]string, *int, error) {
	headers := n.authHeaders(token, expected)
	if !isNewAPIPAT(token) && hasUsableSessionCookie(token) {
		headers = n.cookieHeaders(token, expected)
	}
	answer, err := fetchNewAPIV1SessionJSON(ctx, baseURL+"/api/user/self", http.MethodGet, nil, headers, proxy)
	if err != nil {
		if answer.Status == http.StatusUnauthorized {
			return nil, nil, nil, fmt.Errorf("dashboard Access Token rejected (%w)", err)
		}
		return nil, nil, nil, fmt.Errorf("dashboard profile verification failed (%w); check profile:read", err)
	}
	data := successfulData(answer.Parsed)
	id, ok := getFloat(data, "id")
	if !ok || id <= 0 || float64(int(id)) != id {
		return nil, nil, nil, fmt.Errorf("missing or invalid platform user ID")
	}
	uid := int(id)
	if expected != nil && *expected != uid {
		return nil, nil, nil, fmt.Errorf("platform user ID does not match the authenticated account")
	}
	for key, value := range n.userIDHeaders(&uid) {
		headers[key] = value
	}
	return data, headers, &uid, nil
}

// Use the upstream's current month and day boundary. A missing or malformed
// flag is unknown, never permission to submit.
func newAPICheckedToday(ctx context.Context, endpoint string, headers map[string]string, proxy *ProxyConfig) (bool, error) {
	answer, err := fetchNewAPIV1SessionJSON(ctx, endpoint, http.MethodGet, nil, headers, proxy)
	if err != nil {
		if IsUnsupportedCheckinMessage(extractResponseMessage(answer.Parsed)) {
			return false, fmt.Errorf("%s", DefaultCheckinUnsupportedMessage)
		}
		return false, fmt.Errorf("could not read check-in status (%w); check wallet:read", err)
	}
	data := successfulData(answer.Parsed)
	if _, present := data["enabled"]; present {
		enabled, ok := getBool(data, "enabled")
		if !ok {
			return false, fmt.Errorf("invalid check-in status: expected boolean enabled")
		}
		if !enabled {
			return false, fmt.Errorf("check-in feature is not enabled")
		}
	}
	stats, _ := getMap(data, "stats")
	checked, ok := getBool(stats, "checked_in_today")
	if !ok {
		return false, fmt.Errorf("invalid check-in status: missing boolean checked_in_today")
	}
	return checked, nil
}

// Multiple local accounts (including AnyRouter aliases) can share a wallet.
// Use the verified upstream ID and deployment path, never the local account
// name or a credential. Only the submitting connection can report a reward.
var dashboardCheckins sync.Map

type dashboardUser struct {
	origin, path string
	id           int
}

func (n *NewApiAdapter) standardCheckin(ctx context.Context, baseURL, token string, userID *int, proxy *ProxyConfig) *CheckinResult {
	baseURL = normalizePlatformBaseURL(baseURL)
	u, err := url.Parse(baseURL)
	if err != nil || u.Host == "" {
		return &CheckinResult{Message: "invalid dashboard URL"}
	}
	_, headers, verified, err := n.dashboardProfile(ctx, baseURL, token, userID, proxy)
	if err != nil {
		return &CheckinResult{Message: err.Error()}
	}
	key := dashboardUser{u.Scheme + "://" + normalizeOriginHostPort(u.Scheme, u.Host), u.EscapedPath(), *verified}
	if _, busy := dashboardCheckins.LoadOrStore(key, struct{}{}); busy {
		return &CheckinResult{InProgress: true, Message: "checkin already in progress for this dashboard user"}
	}
	defer dashboardCheckins.Delete(key)
	endpoint := baseURL + "/api/user/checkin"
	checked, err := newAPICheckedToday(ctx, endpoint, headers, proxy)
	if err != nil {
		return &CheckinResult{Message: err.Error()}
	}
	if checked {
		return &CheckinResult{Success: true, Message: "already checked in today"}
	}

	// Even a lost POST response may have credited the wallet. Read back before
	// deciding, and never let a duplicate message override an unconfirmed day.
	submitted, submitErr := fetchNewAPIV1SessionJSON(ctx, endpoint, http.MethodPost, nil, headers, proxy)
	checked, err = newAPICheckedToday(ctx, endpoint, headers, proxy)
	if err != nil {
		return &CheckinResult{Message: CheckinUnconfirmed + ": daily status unavailable"}
	}
	msg := extractResponseMessage(submitted.Parsed)
	if !checked {
		if IsManualVerificationRequiredMessage(msg) {
			return &CheckinResult{Message: "Turnstile manual verification required"}
		}
		if IsUnsupportedCheckinMessage(msg) {
			return &CheckinResult{Message: DefaultCheckinUnsupportedMessage}
		}
		if submitErr != nil {
			if submitted.Status == http.StatusForbidden {
				return &CheckinResult{Message: "check-in denied by site; check wallet:write"}
			}
			return &CheckinResult{Message: fmt.Sprintf("%s (%v)", CheckinUnconfirmed, submitErr)}
		}
		return &CheckinResult{Message: CheckinUnconfirmed + " by daily status"}
	}
	if IsAlreadyCheckedInMessage(msg) {
		return &CheckinResult{Success: true, Message: "already checked in today"}
	}
	if submitErr != nil {
		return &CheckinResult{Success: true, Message: "check-in confirmed by daily status"}
	}
	return newAPICheckinResultFromResponse(submitted.Parsed, "checkin success", "checkin failed")
}
