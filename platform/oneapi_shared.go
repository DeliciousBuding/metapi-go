package platform

import (
	"context"
	"fmt"
	"strings"
)

// Only a successful envelope with an object payload is usable for status and account reads.
func successfulData(resp map[string]interface{}) map[string]interface{} {
	if success, _ := getBool(resp, "success"); !success {
		return nil
	}
	data, _ := getMap(resp, "data")
	return data
}

func probeOneAPIStatus(ctx context.Context, url string) map[string]interface{} {
	ctx, cancel := withProbeTimeout(ctx)
	defer cancel()
	resp, _ := fetchJSON(ctx, url+"/api/status", "GET", nil, nil, nil)
	return successfulData(resp)
}

func fetchBearerSelfData(ctx context.Context, baseURL string, headers map[string]string, proxy *ProxyConfig) (map[string]interface{}, string) {
	resp, err := fetchJSON(ctx, baseURL+"/api/user/self", "GET", nil, headers, proxy)
	if err != nil {
		return nil, err.Error()
	}
	if data := successfulData(resp); data != nil {
		return data, ""
	}
	return nil, extractResponseMessage(resp)
}

func balanceFromSelfData(data map[string]interface{}, failure string, quotaMeansRemaining bool) (*BalanceInfo, error) {
	if data != nil {
		balance := parseOneApiStyleBalance(data, 500000, quotaMeansRemaining)
		return &balance, nil
	}
	if failure == "" {
		failure = "failed to fetch balance"
	}
	return nil, fmt.Errorf("%s", failure)
}

func fetchOneAPIBalance(ctx context.Context, baseURL string, headers map[string]string, proxy *ProxyConfig, divisor float64, quotaMeansRemaining bool) (*BalanceInfo, error) {
	resp, err := fetchJSON(ctx, baseURL+"/api/user/self", "GET", nil, headers, proxy)
	if err != nil {
		return nil, fmt.Errorf("fetch balance: %w", err)
	}
	b := parseOneApiStyleBalance(resp, divisor, quotaMeansRemaining)
	return &b, nil
}

func fetchOneAPIModels(ctx context.Context, baseURL, apiToken string, proxy *ProxyConfig) ([]string, error) {
	headers := authBearerHeaders(apiToken)
	resp, err := fetchJSON(ctx, baseURL+"/v1/models", "GET", nil, headers, proxy)
	if err != nil {
		return nil, err
	}

	return extractModelIDsFromData(resp), nil
}

func fetchNoticeAnnouncements(ctx context.Context, baseURL string, proxy *ProxyConfig) ([]SiteAnnouncement, error) {
	resp, err := fetchJSON(ctx, baseURL+"/api/notice", "GET", nil, nil, proxy)
	if err != nil {
		return nil, fmt.Errorf("fetch notice: %w", err)
	}

	success, hasSuccess := getBool(resp, "success")
	if !hasSuccess {
		return nil, fmt.Errorf("fetch notice: invalid response envelope: missing boolean success")
	}
	if !success {
		msg, _ := getString(resp, "message")
		msg = strings.TrimSpace(msg)
		if msg == "" {
			msg = "upstream reported failure"
		}
		return nil, fmt.Errorf("fetch notice: %s", msg)
	}

	rawData, hasData := resp["data"]
	if !hasData || rawData == nil {
		return []SiteAnnouncement{}, nil
	}
	dataStr, ok := rawData.(string)
	if !ok {
		return nil, fmt.Errorf("fetch notice: invalid response envelope: data must be a string")
	}
	content := strings.TrimSpace(dataStr)
	if content == "" {
		return []SiteAnnouncement{}, nil
	}

	// SourceURL stays empty on purpose. The notice is scraped from the machine
	// endpoint /api/notice, which serves raw JSON rather than a page a person
	// can read; emitting it as the source made the web UI's "open upstream"
	// link land on a JSON payload (#1297). An empty source URL resolves to the
	// trusted site home, matching the other adapters (e.g. sub2api).
	return []SiteAnnouncement{{
		SourceKey: "notice",
		Title:     "Site notice",
		Content:   content,
		Level:     "info",
	}}, nil
}
