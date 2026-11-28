package oauth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/deliciousbuding/metapi-go/config"
)

// ---- Token Exchange ----

type antigravityOAuthTokenPayload struct {
	AccessToken  string      `json:"access_token"`
	RefreshToken string      `json:"refresh_token"`
	TokenType    string      `json:"token_type"`
	ExpiresIn    interface{} `json:"expires_in"`
	Scope        string      `json:"scope"`
	Expiry       string      `json:"expiry"`
}

func postAntigravityToken(form url.Values, proxyURL *string) (*TokenSet, error) {
	return postAntigravityTokenContext(context.Background(), form, proxyURL)
}

func postAntigravityTokenContext(ctx context.Context, form url.Values, proxyURL *string) (*TokenSet, error) {
	refresh := form.Get("grant_type") == "refresh_token"
	req, err := http.NewRequestWithContext(ctx, "POST", antigravityTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, refreshPreparationFailure(refresh, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := doRefreshHTTP(req, proxyURL, refresh)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		respBody := readOAuthErrorResponseBody(resp.Body)
		return nil, refreshHTTPFailure(ctx, refresh, resp.StatusCode, respBody, fmt.Errorf("%s", string(respBody)))
	}

	respBody, err := readOAuthJSONResponseBody(resp.Body)
	if err != nil {
		return nil, successfulRefreshResponseError(refresh, "response read failed", err)
	}

	var payload antigravityOAuthTokenPayload
	if err := json.Unmarshal(respBody, &payload); err != nil {
		return nil, successfulRefreshResponseError(refresh, "invalid payload", fmt.Errorf("antigravity token exchange returned invalid payload"))
	}

	accessToken := strings.TrimSpace(payload.AccessToken)
	if accessToken == "" {
		return nil, successfulRefreshResponseError(refresh, "missing access token", fmt.Errorf("antigravity token exchange response missing access token"))
	}

	providerData := make(map[string]interface{})
	if tt := strings.TrimSpace(payload.TokenType); tt != "" {
		providerData["tokenType"] = tt
	}
	if sc := strings.TrimSpace(payload.Scope); sc != "" {
		providerData["scope"] = sc
	}

	return &TokenSet{
		AccessToken:    accessToken,
		RefreshToken:   strings.TrimSpace(payload.RefreshToken),
		TokenExpiresAt: parseTokenExpiresAt(payload.ExpiresIn, payload.Expiry),
		ProviderData:   providerData,
	}, nil
}

func requireAntigravityClientSecret() (string, error) {
	cfg := config.GetSafe()
	if cfg == nil || strings.TrimSpace(cfg.AntigravityClientSecret) == "" {
		return "", fmt.Errorf("ANTIGRAVITY_CLIENT_SECRET is not configured")
	}
	return strings.TrimSpace(cfg.AntigravityClientSecret), nil
}

func exchangeAntigravityAuthorizationCode(ctx context.Context, input ExchangeCodeInput) (*TokenSet, error) {
	clientSecret, err := requireAntigravityClientSecret()
	if err != nil {
		return nil, err
	}
	form := url.Values{}
	form.Set("code", input.Code)
	form.Set("client_id", antigravityClientID)
	form.Set("client_secret", clientSecret)
	form.Set("redirect_uri", input.RedirectURI)
	form.Set("grant_type", "authorization_code")

	token, err := postAntigravityToken(form, input.ProxyURL)
	if err != nil {
		return nil, err
	}

	email, _ := fetchAntigravityUserEmail(token.AccessToken, input.ProxyURL)
	projectID, _ := fetchAntigravityProjectID(ctx, token.AccessToken, input.ProxyURL)

	return &TokenSet{
		AccessToken:    token.AccessToken,
		RefreshToken:   token.RefreshToken,
		TokenExpiresAt: token.TokenExpiresAt,
		Email:          email,
		AccountKey:     email,
		AccountID:      email,
		ProjectID:      projectID,
		ProviderData:   token.ProviderData,
	}, nil
}

// ---- Token Refresh ----

func refreshAntigravityAccessToken(ctx context.Context, input RefreshTokenInput) (*TokenSet, error) {
	if input.ClientID != "" && input.ClientID != antigravityClientID {
		return nil, refreshNotConsumed(fmt.Errorf("unsupported Antigravity OAuth client"))
	}
	clientSecret, err := requireAntigravityClientSecret()
	if err != nil {
		return nil, refreshNotConsumed(err)
	}
	form := url.Values{}
	form.Set("client_id", antigravityClientID)
	form.Set("client_secret", clientSecret)
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", input.RefreshToken)

	token, err := postAntigravityTokenContext(ctx, form, input.ProxyURL)
	if err != nil {
		return nil, err
	}

	// A direct imported credential already has its project identity. Refresh
	// only its token; optional account discovery must not add network calls.
	if input.OAuth != nil && input.OAuth.ProjectID != "" && input.ClientID == antigravityClientID {
		token.ProjectID = input.OAuth.ProjectID
		return token, nil
	}
	email, _ := fetchAntigravityUserEmail(token.AccessToken, input.ProxyURL)

	var projectID string
	if input.OAuth != nil && input.OAuth.ProjectID != "" {
		projectID = input.OAuth.ProjectID
	} else {
		projectID, _ = fetchAntigravityProjectID(ctx, token.AccessToken, input.ProxyURL)
	}

	return &TokenSet{
		AccessToken:    token.AccessToken,
		RefreshToken:   token.RefreshToken,
		TokenExpiresAt: token.TokenExpiresAt,
		Email:          email,
		AccountKey:     email,
		AccountID:      email,
		ProjectID:      projectID,
		ProviderData:   token.ProviderData,
	}, nil
}
