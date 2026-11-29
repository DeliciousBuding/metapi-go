package platform

import (
	"context"
	"strings"
)

// OneHubAdapter extends OneApiAdapter with title-first detect and /api/available_model fallback.
type OneHubAdapter struct {
	*OneApiAdapter
}

// Detect: URL keyword match "onehub" or "one-hub" (case-insensitive, title-first platform).
func (o *OneHubAdapter) Detect(ctx context.Context, url string) (bool, error) {
	lower := strings.ToLower(url)
	return strings.Contains(lower, "onehub") || strings.Contains(lower, "one-hub"), nil
}

// GetModels: try /v1/models (OneApi), fall back to /api/available_model.
//
// The embedded one-api ladder already reports its failures; this wrapper used to
// drop that error and then swallow its own fallback's failure too, so one-hub
// answered "no models" for a site nobody reached.
func (o *OneHubAdapter) GetModels(ctx context.Context, baseURL string, apiToken string, platformUserId *int, proxy *ProxyConfig) ([]string, error) {
	lad := &modelFetchLadder{}

	models, err := o.OneApiAdapter.GetModels(ctx, baseURL, apiToken, platformUserId, proxy)
	if err != nil {
		lad.fail(err.Error())
	} else {
		lad.answer()
		if len(models) > 0 {
			return models, nil
		}
	}

	// Fallback: /api/available_model
	headers := authBearerHeaders(apiToken)
	resp, fetchErr := fetchJSON(ctx, baseURL+"/api/available_model", "GET", nil, headers, proxy)
	if fetchErr != nil {
		lad.fail(fetchErr.Error())
		return lad.result()
	}
	lad.answer()

	if keys := oneHubObjectKeys(resp); len(keys) > 0 {
		return normalizeModelIDs(keys), nil
	}
	return lad.result()
}

// GetUserGroups: /api/user_group_map with data-object keys, fallback to OneApi's implementation.
func (o *OneHubAdapter) GetUserGroups(ctx context.Context, baseURL, accessToken string, platformUserId *int, proxy *ProxyConfig) ([]string, error) {
	headers := authBearerHeaders(accessToken)
	resp, err := fetchJSON(ctx, baseURL+"/api/user_group_map", "GET", nil, headers, proxy)
	if err == nil {
		if keys := oneHubObjectKeys(resp); len(keys) > 0 {
			return dedupeStrings(keys), nil
		}
	}

	// Fallback to OneApi's implementation
	return o.OneApiAdapter.GetUserGroups(ctx, baseURL, accessToken, platformUserId, proxy)
}

func oneHubObjectKeys(resp map[string]interface{}) []string {
	if data, ok := getMap(resp, "data"); ok {
		resp = data
	}
	keys := make([]string, 0, len(resp))
	for key := range resp {
		if key = strings.TrimSpace(key); key != "" {
			keys = append(keys, key)
		}
	}
	return keys
}
