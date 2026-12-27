package platform

import (
	"context"
	"errors"
	"fmt"
)

var (
	errNewAPITokenListingUnavailable = errors.New("new-api token listing unavailable")

	// ErrNewAPITokenListingCompletenessUnproven means the legacy listing
	// answered but did not expose a total that can prove the snapshot complete.
	// Callers may still use the tokens for synchronization, but must not use
	// their absence to converge the default relay credential.
	ErrNewAPITokenListingCompletenessUnproven = errors.New("new-api token listing completeness unproven")
)

func (n *NewApiAdapter) GetAPIToken(ctx context.Context, baseURL, accessToken string, platformUserId *int, proxy *ProxyConfig) (*string, error) {
	tokens, err := n.GetAPITokens(ctx, baseURL, accessToken, platformUserId, proxy)
	if err != nil {
		return nil, err
	}
	return findFirstEnabledToken(tokens), nil
}

func (n *NewApiAdapter) GetAPITokens(ctx context.Context, baseURL, accessToken string, platformUserId *int, proxy *ProxyConfig) ([]ApiTokenInfo, error) {
	tokens, _, err := n.getAPITokensWithUserComplete(ctx, baseURL, accessToken, platformUserId, proxy)
	if errors.Is(err, ErrNewAPITokenListingCompletenessUnproven) {
		return tokens, nil
	}
	return tokens, err
}

// GetAPITokensComplete is the explicit completeness contract consumed by the
// token-sync convergence path. A legacy flat response without a total is
// returned with ErrNewAPITokenListingCompletenessUnproven so callers can sync
// the tokens but must not converge the default from their absence.
func (n *NewApiAdapter) GetAPITokensComplete(ctx context.Context, baseURL, accessToken string, platformUserId *int, proxy *ProxyConfig) ([]ApiTokenInfo, bool, error) {
	return n.getAPITokensWithUserComplete(ctx, baseURL, accessToken, platformUserId, proxy)
}

func (n *NewApiAdapter) getAPITokenWithUser(ctx context.Context, baseURL, accessToken string, userID *int, proxy *ProxyConfig) (*string, error) {
	tokens, _, err := n.getAPITokensWithUserComplete(ctx, baseURL, accessToken, userID, proxy)
	if errors.Is(err, ErrNewAPITokenListingCompletenessUnproven) {
		err = nil
	}
	if err != nil {
		if errors.Is(err, errNewAPITokenListingUnavailable) {
			return nil, nil
		}
		return nil, err
	}
	if len(tokens) == 0 {
		return nil, nil
	}
	return findFirstEnabledToken(tokens), nil
}

func (n *NewApiAdapter) getAPITokensWithUserComplete(ctx context.Context, baseURL, accessToken string, userID *int, proxy *ProxyConfig) ([]ApiTokenInfo, bool, error) {
	var lastCookieErr error
	for headers := range n.authThenCookies(accessToken, userID, nil) {
		tokens, started, complete, err := n.fetchNewAPITokens(ctx, baseURL, headers, proxy)
		// Once a page answers, the snapshot and any later error belong to this identity.
		if started || err == nil || isNewAPIPAT(accessToken) {
			return tokens, complete, err
		}
		if headers["Cookie"] != "" {
			lastCookieErr = err
		}
	}
	if lastCookieErr != nil {
		return nil, false, fmt.Errorf("%w: %v", errNewAPITokenListingUnavailable, lastCookieErr)
	}
	// An empty credential has no cookie candidates. Preserve its incomplete, nil snapshot.
	return nil, false, nil
}

func (n *NewApiAdapter) fetchNewAPITokens(ctx context.Context, baseURL string, headers map[string]string, proxy *ProxyConfig) ([]ApiTokenInfo, bool, bool, error) {
	items, started, complete, err := n.fetchNewAPITokenItems(ctx, baseURL, headers, proxy)
	if err != nil && !errors.Is(err, ErrNewAPITokenListingCompletenessUnproven) {
		return nil, started, false, err
	}
	normalized, err := n.normalizeListedTokens(ctx, baseURL, items, headers, proxy)
	if err != nil {
		return nil, true, false, err
	}
	if complete {
		return normalized, true, true, nil
	}
	return normalized, true, false, ErrNewAPITokenListingCompletenessUnproven
}
