package platform

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

// GeminiAdapter handles Google Gemini API platforms with 3-path model discovery.
type GeminiAdapter struct {
	*StandardAdapter
}

// Detect matches URL keywords: generativelanguage.googleapis.com, googleapis.com/v1beta/openai, gemini.google.com.
func (g *GeminiAdapter) Detect(ctx context.Context, urlStr string) (bool, error) {
	lower := strings.ToLower(urlStr)
	return strings.Contains(lower, "generativelanguage.googleapis.com") ||
		strings.Contains(lower, "googleapis.com/v1beta/openai") ||
		strings.Contains(lower, "gemini.google.com") ||
		strings.Contains(lower, "ai.google.dev"), nil
}

// GetModels uses 3-path discovery: OpenAI-compat (if on /openai/ path) -> native Gemini -> OpenAI-compat fallback.
//
// All three paths used to end in `[]string{}, nil`, so an unreachable site, a
// rejected key and a site that exposes none of the three shapes were the same
// answer, and the caller can only classify a failure it is told about.
func (g *GeminiAdapter) GetModels(ctx context.Context, baseURL string, apiToken string, platformUserId *int, proxy *ProxyConfig) ([]string, error) {
	normalizedBase := normalizePlatformBaseURL(baseURL)
	lad := &modelFetchLadder{}

	// Path 1: OpenAI-compat if URL contains /openai/
	if isOpenAICompatGeminiBase(normalizedBase) {
		models, err := g.fetchModelsFromStandardEndpoint(ctx, normalizedBase, authBearerHeaders(apiToken), proxy)
		if err != nil {
			lad.fail(err.Error())
		} else {
			lad.answer()
			if len(models) > 0 {
				return normalizeModelList(models), nil
			}
		}
	}

	// Path 2: Native Gemini endpoint
	nativeURL := resolveGeminiNativeModelsURL(normalizedBase, apiToken)
	resp, err := fetchJSON(ctx, nativeURL, "GET", nil, nil, proxy)
	if err != nil {
		lad.fail(err.Error())
	} else {
		models, err := geminiModelPages(ctx, nativeURL, resp, proxy)
		if err != nil {
			return nil, err
		}
		lad.answer()
		if len(models) > 0 {
			return models, nil
		}
	}

	// Path 3: OpenAI-compat fallback (if not already on /openai/ path)
	if !isOpenAICompatGeminiBase(normalizedBase) {
		openAIURL := normalizedBase + "/v1beta/openai"
		models, err := g.fetchModelsFromStandardEndpoint(ctx, openAIURL, authBearerHeaders(apiToken), proxy)
		if err != nil {
			lad.fail(err.Error())
		} else {
			lad.answer()
			if len(models) > 0 {
				return normalizeModelList(models), nil
			}
		}
	}

	return lad.result()
}

// Once a native list starts, a failed continuation must not replace the
// account's models with a partial list or a different endpoint's catalog.
func geminiModelPages(ctx context.Context, endpoint string, page map[string]any, proxy *ProxyConfig) ([]string, error) {
	const maxPages = 100
	seen := make(map[string]bool)
	var models []string
	remaining := platformJSONResponseBodyLimit
	for {
		items, ok := page["models"].([]any)
		if page["error"] != nil || (!ok && page["models"] != nil) {
			return nil, fmt.Errorf("invalid Gemini models page")
		}
		for _, item := range items {
			row, _ := item.(map[string]any)
			name, _ := row["name"].(string)
			if strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(name), "models/")) == "" {
				return nil, fmt.Errorf("missing Gemini model name")
			}
			remaining -= len(name)
			if remaining < 0 || len(models) >= 10000 {
				return nil, fmt.Errorf("Gemini model list too large")
			}
			models = append(models, name)
		}
		raw, present := page["nextPageToken"]
		token, ok := raw.(string)
		if !present || ok && token == "" {
			return normalizeModelList(models), nil
		}
		if !ok || len(token) > 8192 || seen[token] || len(seen) >= maxPages-1 {
			return nil, fmt.Errorf("invalid or excessive Gemini model pagination")
		}
		seen[token] = true
		next, err := fetchJSON(ctx, endpoint+"&pageToken="+url.QueryEscape(token), "GET", nil, nil, proxy)
		if err != nil {
			// The request URL contains both the API key and an opaque cursor.
			return nil, fmt.Errorf("could not load Gemini model page %d", len(seen)+1)
		}
		page = next
	}
}

func isOpenAICompatGeminiBase(baseURL string) bool {
	return strings.Contains(strings.ToLower(baseURL), "/openai/") || strings.HasSuffix(strings.ToLower(baseURL), "/openai")
}

func resolveGeminiNativeModelsURL(baseURL, apiToken string) string {
	normalized := normalizePlatformBaseURL(baseURL)

	// Ensure version path
	if !strings.Contains(strings.ToLower(normalized), "/v1beta") && !strings.Contains(strings.ToLower(normalized), "/v1") {
		normalized += "/v1beta"
	}

	listBase := normalized
	if !strings.HasSuffix(strings.ToLower(listBase), "/models") {
		listBase += "/models"
	}

	sep := "?"
	if strings.Contains(listBase, "?") {
		sep = "&"
	}
	return listBase + sep + "key=" + url.QueryEscape(apiToken)
}

func normalizeModelList(models []string) []string {
	return normalizeModelIDs(models)
}
