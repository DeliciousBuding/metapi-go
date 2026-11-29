package oauth

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/deliciousbuding/metapi-go/config"
)

// ---- Token Exchange ----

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

	token, err := exchangeGoogleToken(context.Background(), antigravityTokenURL, "antigravity", form, input.ProxyURL)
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

	token, err := exchangeGoogleToken(ctx, antigravityTokenURL, "antigravity", form, input.ProxyURL)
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
