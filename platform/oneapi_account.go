package platform

import (
	"context"
	"fmt"
	"strings"
)

// Login POSTs /api/user/login and accepts either a legacy data.access_token
// or a captured session cookie. one-api v0.6.10 returns success:true with an
// EMPTY data.access_token and authenticates via a Set-Cookie session cookie,
// so the cookie header becomes the stored credential. Mirrors
// NewApiAdapter.Login (same fetchLoginResponse + hasUsableSessionCookie flow).
func (o *OneApiAdapter) Login(ctx context.Context, baseURL, username, password string, platformUserId *int, proxy *ProxyConfig) (*LoginResult, error) {
	answer, err := fetchLoginResponse(ctx, baseURL, username, password, proxy)
	if err != nil {
		return &LoginResult{Success: false, Message: err.Error()}, nil
	}
	data, _ := getMap(answer.Parsed, "data")
	result, _ := answer.sessionLoginResult(username, data)
	return result, nil
}

// GetUserInfo: GET /api/user/self with Bearer auth first; session-cookie
// credentials fall back to a Cookie header (one-api v0.6.10 login).
func (o *OneApiAdapter) GetUserInfo(ctx context.Context, baseURL, accessToken string, platformUserId *int, proxy *ProxyConfig) (*UserInfo, error) {
	data, _ := o.selfData(ctx, baseURL, accessToken, proxy)
	if data == nil {
		return nil, nil
	}
	return parseUserInfo(data), nil
}

// VerifyToken mirrors BaseAdapter.VerifyToken but dispatches to the
// cookie-aware overrides above. BaseAdapter.VerifyToken calls its own
// Bearer-only GetUserInfo/GetBalance (Go static dispatch on the embedded
// receiver), which would reject session-cookie credentials stored by the
// v0.6.10 login; this override routes through o.GetUserInfo/o.GetBalance
// instead.
func (o *OneApiAdapter) VerifyToken(ctx context.Context, baseURL, token string, platformUserId *int, proxy *ProxyConfig) (*TokenVerifyResult, error) {
	return verifySessionOrAPIKey(ctx, o, baseURL, token, platformUserId, proxy)
}

// Checkin: POST /api/user/checkin. Bearer auth first; session-cookie
// credentials (one-api v0.6.10 login) fall back to a Cookie header.
func (o *OneApiAdapter) Checkin(ctx context.Context, baseURL, accessToken string, platformUserId *int, proxy *ProxyConfig) (*CheckinResult, error) {
	headers := authBearerHeaders(accessToken)
	resp, err := fetchJSON(ctx, baseURL+"/api/user/checkin", "POST", nil, headers, proxy)
	if err == nil {
		if success, _ := getBool(resp, "success"); success {
			return checkinResultFromResponse(resp, "Check-in successful", "Check-in failed"), nil
		}
		if !isCookieCredential(accessToken) {
			// Report the upstream business message (e.g. "already checked in").
			return checkinResultFromResponse(resp, "Check-in successful", "Check-in failed"), nil
		}
	} else if !isCookieCredential(accessToken) {
		return &CheckinResult{Success: false, Message: err.Error()}, nil
	}

	// The Bearer attempt is always rejected for cookie-shaped credentials;
	// retry with the session cookie as the Cookie header.
	cookieResp, cookieErr := fetchJSON(ctx, baseURL+"/api/user/checkin", "POST", nil, map[string]string{"Cookie": strings.TrimSpace(accessToken)}, proxy)
	if cookieErr == nil {
		return checkinResultFromResponse(cookieResp, "Check-in successful", "Check-in failed"), nil
	}
	if err != nil {
		return &CheckinResult{Success: false, Message: err.Error()}, nil
	}
	return &CheckinResult{Success: false, Message: cookieErr.Error()}, nil
}

// GetBalance: quota=total, balance=quota-used, divisor=500000. Bearer auth
// first; session-cookie credentials fall back to a Cookie header.
//
// A failed fetch is an error, mirroring NewApiAdapter.GetBalance below in this
// package: service/balance stores whatever struct comes back as the account's
// balance and drives runtime health, the token-expired alert and the auto-relogin
// retry from err != nil. Returning a zero BalanceInfo with a nil error therefore
// wrote balance=0 over the real one and skipped all three. #1244 fixed the same
// shape in veloera and done-hub; one-api and the one-hub adapter that embeds it
// were the last two holding it.
func (o *OneApiAdapter) GetBalance(ctx context.Context, baseURL, accessToken string, platformUserId *int, proxy *ProxyConfig) (*BalanceInfo, error) {
	data, failure := o.selfData(ctx, baseURL, accessToken, proxy)
	return balanceFromSelfData(data, failure, false)
}

func (o *OneApiAdapter) selfData(ctx context.Context, baseURL, token string, proxy *ProxyConfig) (map[string]interface{}, string) {
	data, failure := fetchBearerSelfData(ctx, baseURL, authBearerHeaders(token), proxy)
	if data != nil || !isCookieCredential(token) {
		return data, failure
	}
	data, err := o.fetchSelfByCookie(ctx, baseURL, token, proxy)
	if err != nil && failure == "" {
		failure = err.Error()
	}
	return data, failure
}

// fetchSelfByCookie fetches /api/user/self with the credential sent as a
// Cookie header. Minimal mirror of NewApiAdapter.fetchUserSelfByCookie without
// the New-Api-User header injection (one-api does not use that header).
func (o *OneApiAdapter) fetchSelfByCookie(ctx context.Context, baseURL, credential string, proxy *ProxyConfig) (map[string]interface{}, error) {
	resp, err := fetchJSON(ctx, baseURL+"/api/user/self", "GET", nil, map[string]string{"Cookie": strings.TrimSpace(credential)}, proxy)
	if err != nil {
		return nil, err
	}
	if success, _ := getBool(resp, "success"); !success {
		return nil, fmt.Errorf("cookie session rejected")
	}
	data, ok := getMap(resp, "data")
	if !ok {
		return nil, fmt.Errorf("cookie session response missing data")
	}
	return data, nil
}

// isCookieCredential reports whether a stored credential is a session-cookie
// header (e.g. "session=abc123") rather than a Bearer token (sk- key, JWT).
// A cookie header contains at least one name=value pair with no whitespace
// before '='; the name must not contain '.' so JWT segments (which only carry
// '=' as base64 padding) do not classify as cookies.
func isCookieCredential(credential string) bool {
	value := strings.TrimSpace(stripBearerPrefix(credential))
	if value == "" {
		return false
	}
	for _, pair := range strings.Split(value, ";") {
		trimmed := strings.TrimSpace(pair)
		eq := strings.Index(trimmed, "=")
		if eq <= 0 || eq == len(trimmed)-1 {
			continue
		}
		if strings.ContainsAny(trimmed[:eq], " \t.") {
			continue
		}
		return true
	}
	return false
}
