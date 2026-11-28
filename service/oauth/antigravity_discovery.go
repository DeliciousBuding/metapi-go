package oauth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type antigravityLoadCodeAssistPayload struct {
	CloudaicompanionProject interface{} `json:"cloudaicompanionProject"`
	AllowedTiers            interface{} `json:"allowedTiers"`
}

// ---- Onboarding ----

func buildAntigravityMetadata() geminiInternalMetadata {
	return geminiInternalMetadata{
		IDEType:    "ANTIGRAVITY",
		Platform:   "PLATFORM_UNSPECIFIED",
		PluginType: "GEMINI",
	}
}

func extractAntigravityProjectID(value interface{}) string {
	return extractGeminiProjectID(value)
}

func extractAntigravityDefaultTierID(payload *antigravityLoadCodeAssistPayload) string {
	tiers, ok := payload.AllowedTiers.([]interface{})
	if !ok {
		return "legacy-tier"
	}
	for _, rawTier := range tiers {
		tier, ok := rawTier.(map[string]interface{})
		if !ok {
			continue
		}
		if isDefault, _ := tier["isDefault"].(bool); isDefault {
			if id, ok := tier["id"].(string); ok {
				trimmed := strings.TrimSpace(id)
				if trimmed != "" {
					return trimmed
				}
			}
		}
	}
	return "legacy-tier"
}

func callAntigravityInternalAPI(ctx context.Context, accessToken, method string, body map[string]interface{}, proxyURL *string) (map[string]interface{}, error) {
	bodyBytes, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		fmt.Sprintf("%s/%s:%s", antigravityUpstreamBaseURL, antigravityInternalAPIVersion, method),
		bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", antigravityUserAgent)
	req.Header.Set("X-Goog-Api-Client", antigravityGoogleAPIClient)
	req.Header.Set("Client-Metadata", antigravityClientMetadata)

	resp, err := doHTTP(req, proxyURL, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, nil
	}

	var result map[string]interface{}
	respBody, err := readOAuthJSONResponseBody(resp.Body)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(respBody, &result)
	return result, nil
}

func fetchAntigravityUserEmail(accessToken string, proxyURL *string) (string, error) {
	req, err := http.NewRequest("GET", antigravityUserinfoURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")

	resp, err := doHTTP(req, proxyURL, nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return "", nil
	}

	var payload struct {
		Email string `json:"email"`
	}
	respBody, err := readOAuthJSONResponseBody(resp.Body)
	if err != nil {
		return "", err
	}
	_ = json.Unmarshal(respBody, &payload)
	return strings.TrimSpace(payload.Email), nil
}

// fetchAntigravityProjectID resolves the project for an antigravity token,
// onboarding the user while the upstream has not picked one yet. Upstream
// failures stay swallowed — an unresolved project must not fail an otherwise
// good token exchange — but a finished ctx is not an upstream condition, so the
// cancellation is returned instead of hiding behind an empty project.
func fetchAntigravityProjectID(ctx context.Context, accessToken string, proxyURL *string) (string, error) {
	metadata := buildAntigravityMetadata()
	resp, err := callAntigravityInternalAPI(ctx, accessToken, "loadCodeAssist", map[string]interface{}{
		"metadata": metadata,
	}, proxyURL)
	if err != nil || resp == nil {
		return "", nil
	}

	payload := &antigravityLoadCodeAssistPayload{}
	if v, ok := resp["cloudaicompanionProject"]; ok {
		payload.CloudaicompanionProject = v
	}
	if v, ok := resp["allowedTiers"]; ok {
		payload.AllowedTiers = v
	}

	discoveredFromLoad := extractAntigravityProjectID(payload.CloudaicompanionProject)
	if discoveredFromLoad != "" {
		return discoveredFromLoad, nil
	}

	tierID := extractAntigravityDefaultTierID(payload)
	for attempt := 0; attempt < antigravityOnboardMaxAttempts; attempt++ {
		onboardResp, err := callAntigravityInternalAPI(ctx, accessToken, "onboardUser", map[string]interface{}{
			"tierId":   tierID,
			"metadata": metadata,
		}, proxyURL)
		if err != nil || onboardResp == nil {
			return "", nil
		}
		if done, _ := onboardResp["done"].(bool); done {
			if r, ok := onboardResp["response"].(map[string]interface{}); ok {
				return extractAntigravityProjectID(r["cloudaicompanionProject"]), nil
			}
			return "", nil
		}
		if attempt+1 < antigravityOnboardMaxAttempts {
			if err := sleepCtx(ctx, time.Duration(antigravityOnboardPollIntervalMs)*time.Millisecond); err != nil {
				return "", err
			}
		}
	}

	return "", nil
}
