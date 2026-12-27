package platform

import (
	"context"
	"fmt"
	"strings"
)

func (n *NewApiAdapter) GetModels(ctx context.Context, baseURL, token string, platformUserId *int, proxy *ProxyConfig) ([]string, error) {
	// Four rungs, and every one of them used to swallow its failure into the next,
	// ending in `[]string{}, nil`. That made "the site turned /v1/models off",
	// "the credential is dead", "this credential has no dashboard" and "this
	// account really has no models" the same answer, and the caller can only
	// classify the last one (#1232 is a report about exactly that ambiguity).
	lad := &modelFetchLadder{}

	if !isNewAPIPAT(token) {
		if openAIModels := n.getOpenAIModels(ctx, baseURL, token, proxy, lad); len(openAIModels) > 0 {
			return openAIModels, nil
		}
	}

	userID := n.resolveUserID(ctx, baseURL, token, platformUserId, proxy)

	// New API's /api/user/models route is UserAuth, which authenticates the
	// Authorization bearer directly and does not require New-Api-User. Try it
	// even when user-ID discovery did not answer; older forks that do require
	// the header still get it when platformUserId/discovery supplied one.
	for headers := range n.authThenCookies(token, userID, nil) {
		if models := fetchUserModels(ctx, baseURL, headers, proxy, lad); len(models) > 0 {
			return models, nil
		}
	}

	// Alternate userID cookie fallback
	altID := n.probeAlternateUserIDByCookie(ctx, baseURL, token, userID, proxy)
	if altID != nil {
		for headers := range n.cookieHeaderCandidates(token, altID) {
			if models := fetchUserModels(ctx, baseURL, headers, proxy, lad); len(models) > 0 {
				return models, nil
			}
		}
	}

	return lad.result()
}

func (n *NewApiAdapter) getOpenAIModels(ctx context.Context, baseURL, token string, proxy *ProxyConfig, lad *modelFetchLadder) []string {
	// Try /v1/models
	resp, err := fetchJSON(ctx, baseURL+"/v1/models", "GET", nil, authBearerHeaders(token), proxy)
	if err != nil {
		lad.fail(safeModelDiscoveryReason(err.Error()))
		return nil
	}

	models, answered, reason := parseOpenAIModelsResponse(resp)
	if !answered {
		lad.fail(reason)
		return nil
	}
	lad.answer()
	return models
}

func fetchUserModels(ctx context.Context, baseURL string, headers map[string]string, proxy *ProxyConfig, lad *modelFetchLadder) []string {
	resp, err := fetchJSON(ctx, baseURL+"/api/user/models", "GET", nil, headers, proxy)
	if err != nil {
		lad.fail(safeModelDiscoveryReason(err.Error()))
		return nil
	}

	models, answered, reason := parseUserModelsResponse(resp)
	if !answered {
		lad.fail(reason)
		return nil
	}
	lad.answer()
	return models
}

func parseOpenAIModelsResponse(resp map[string]interface{}) ([]string, bool, string) {
	if reason := explicitModelListFailure(resp); reason != "" {
		return nil, false, reason
	}
	data, ok := resp["data"].([]interface{})
	if !ok {
		return nil, false, "upstream returned an invalid model-list response"
	}
	models := make([]string, 0, len(data))
	for _, item := range data {
		model, ok := item.(map[string]interface{})
		if !ok {
			return nil, false, "upstream returned an invalid model-list response"
		}
		id, ok := model["id"].(string)
		if !ok {
			return nil, false, "upstream returned an invalid model-list response"
		}
		if strings.TrimSpace(id) != "" {
			models = append(models, id)
		}
	}
	return normalizeModelIDs(models), true, ""
}

func parseUserModelsResponse(resp map[string]interface{}) ([]string, bool, string) {
	if reason := explicitModelListFailure(resp); reason != "" {
		return nil, false, reason
	}

	if data, ok := resp["data"].([]interface{}); ok {
		models := make([]string, 0, len(data))
		for _, item := range data {
			model, ok := item.(string)
			if !ok {
				return nil, false, "upstream returned an invalid model-list response"
			}
			if strings.TrimSpace(model) != "" {
				models = append(models, model)
			}
		}
		return normalizeModelIDs(models), true, ""
	}

	if data, ok := getMap(resp, "data"); ok {
		models := make([]string, 0, len(data))
		for model := range data {
			if strings.TrimSpace(model) != "" {
				models = append(models, model)
			}
		}
		return normalizeModelIDs(models), true, ""
	}

	return nil, false, "upstream returned an invalid model-list response"
}

func explicitModelListFailure(resp map[string]interface{}) string {
	if success, ok := getBool(resp, "success"); ok && !success {
		return safeModelDiscoveryReason(extractResponseMessage(resp))
	}
	if raw, ok := resp["error"]; ok && raw != nil {
		return safeModelDiscoveryReason(extractResponseMessage(resp))
	}
	return ""
}

func safeModelDiscoveryReason(reason string) string {
	if strings.TrimSpace(reason) == "" {
		return "upstream rejected the model-list request"
	}
	if explained := ExplainUpstreamFailure(0, reason); explained != "" {
		return explained
	}
	return "upstream rejected the model-list request"
}

// --- GetUserGroups ---

func (n *NewApiAdapter) GetUserGroups(ctx context.Context, baseURL, accessToken string, platformUserId *int, proxy *ProxyConfig) ([]string, error) {
	resolvedUserID := n.resolveUserID(ctx, baseURL, accessToken, platformUserId, proxy)

	var terminalError string

	endpoints := []string{"/api/user/self/groups", "/api/user_group_map"}
	probeCookieID := func() *int { return n.probeUserIDByCookie(ctx, baseURL, accessToken, proxy) }
	for headers := range n.authThenCookies(accessToken, resolvedUserID, probeCookieID) {
		groups, failure := fetchGroupEndpoints(ctx, baseURL, endpoints, headers, proxy)
		if len(groups) > 0 {
			return groups, nil
		}
		if terminalError == "" {
			terminalError = failure
		}
	}

	if terminalError != "" {
		return nil, fmt.Errorf("%s", terminalError)
	}

	return []string{"default"}, nil
}
