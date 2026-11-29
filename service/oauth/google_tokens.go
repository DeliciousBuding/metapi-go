package oauth

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

type googleTokenPayload struct {
	AccessToken  string      `json:"access_token"`
	RefreshToken string      `json:"refresh_token"`
	TokenType    string      `json:"token_type"`
	ExpiresIn    interface{} `json:"expires_in"`
	Scope        string      `json:"scope"`
	Expiry       string      `json:"expiry"`
}

func exchangeGoogleToken(ctx context.Context, endpoint, provider string, form url.Values, proxyURL *string) (*TokenSet, error) {
	refresh := form.Get("grant_type") == "refresh_token"
	body, err := (tokenEndpoint{url: endpoint}).postForm(ctx, form, proxyURL)
	if err != nil {
		return nil, err
	}
	var payload googleTokenPayload
	if err := decodeOAuthToken(body, &payload, refresh, provider); err != nil {
		return nil, err
	}
	accessToken := strings.TrimSpace(payload.AccessToken)
	if accessToken == "" {
		return nil, successfulRefreshResponseError(refresh, "missing access token", fmt.Errorf("%s token exchange response missing access token", provider))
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
