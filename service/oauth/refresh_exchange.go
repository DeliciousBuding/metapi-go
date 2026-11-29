package oauth

import (
	"context"
	"errors"
	"strings"

	"github.com/deliciousbuding/metapi-go/store"
)

// A managed account may recover a definitively rejected refresh token using
// its web session. Keep the original rejection when that exchange also fails.
func (r refreshExchange) refresh(ctx context.Context, family *store.CredentialRefreshFamily) (*TokenSet, error) {
	provider := string(r.def.Metadata.Provider)
	fresh, err := refreshFamilyWithRetry(ctx, family, provider, r.accessToken, func(exchangeCtx context.Context) (*TokenSet, error) {
		return r.def.RefreshAccessToken(exchangeCtx, r.input)
	})
	if err == nil || !errors.Is(err, errRefreshNotConsumed) || !IsNonRetryable(err) || r.def.RefreshWithSessionToken == nil || strings.TrimSpace(r.sessionToken) == "" {
		return fresh, err
	}
	if beginErr := family.Begin(ctx); beginErr != nil {
		return nil, ErrOAuthRefreshUncertain
	}
	recovered, sessionErr := r.def.RefreshWithSessionToken(ctx, SessionTokenInput{SessionToken: r.sessionToken, ProxyURL: r.input.ProxyURL})
	if sessionErr == nil {
		return recovered, nil
	}
	if failErr := family.Fail(ctx, true); failErr != nil {
		return nil, ErrOAuthRefreshUncertain
	}
	return nil, err
}

func safeAccountRefreshFailure(err error) error {
	if errors.Is(err, ErrOAuthRefreshUncertain) {
		return ErrOAuthRefreshUncertain
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	// Reuse the provider's existing classification, but never expose its body.
	// The fixed OAuth error vocabulary retains scheduler recovery semantics.
	if IsNonRetryable(err) {
		message := "OAuth refresh rejected"
		for _, code := range nonRetryableNeedles {
			if strings.Contains(strings.ToLower(err.Error()), code) {
				message += ": " + code
				break
			}
		}
		return &NonRetryableError{Message: message}
	}
	return errors.New("OAuth refresh failed")
}

func resolveAccountProxyURL(siteID int64, extraConfig *string) *string {
	proxyURL := GetProxyURLFromExtraConfig(extraConfig)
	if proxyURL != "" {
		return &proxyURL
	}
	return nil
}
