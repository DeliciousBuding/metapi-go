package platform

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

// Sub2APICharge contains only the fields needed for accounting. Never
// return credentials or the other requests on the same usage page.
type Sub2APICharge struct {
	Panel                                       string
	ID, Input, Output, CacheRead, CacheCreation int64
	ActualCost                                  float64
	CreatedAt                                   time.Time
}

type sub2APIUsageRow struct {
	ID            int64     `json:"id"`
	RequestID     string    `json:"request_id"`
	Model         string    `json:"model"`
	CreatedAt     time.Time `json:"created_at"`
	Input         *int64    `json:"input_tokens"`
	Output        *int64    `json:"output_tokens"`
	CacheRead     int64     `json:"cache_read_tokens"`
	CacheCreation int64     `json:"cache_creation_tokens"`
	ActualCost    *float64  `json:"actual_cost"`
	APIKey        struct {
		Key string `json:"key"`
	} `json:"api_key"`
}

var errSub2APIBilling = errors.New("unavailable or inconsistent Sub2API usage")

// Preserve a reverse proxy's deployment prefix. Only remove a recognized
// API suffix, once. Ambiguous paths must never fall back to the host root.
func sub2APIBillingPanel(baseURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") ||
		u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" || strings.ContainsAny(u.Path, "\\%") {
		return "", errSub2APIBilling
	}
	u.Host = strings.ToLower(u.Host)
	u.ForceQuery = false
	u.Path = strings.TrimRight(u.Path, "/")
	if u.Path != "" && path.Clean(u.Path) != u.Path {
		return "", errSub2APIBilling
	}
	for _, suffix := range []string{"/api/v1/models", "/api/v1", "/v1/models", "/v1beta/models", "/v1", "/v1beta"} {
		if strings.HasSuffix(u.Path, suffix) {
			u.Path = strings.TrimSuffix(u.Path, suffix)
			break
		}
	}
	return u.String(), nil
}

// FindSub2APICharge reads one model-filtered page under the caller's deadline.
// Only a not-yet-visible charge returns (nil, nil), allowing one stream recheck.
func FindSub2APICharge(ctx context.Context, baseURL, session, apiKey, model, clientID string, proxy *ProxyConfig) (*Sub2APICharge, error) {
	session = stripBearerPrefix(session)
	if strings.TrimSpace(model) == "" || clientID == "" || session == "" || session == apiKey || strings.TrimSpace(apiKey) == "" {
		return nil, errSub2APIBilling
	}
	panel, err := sub2APIBillingPanel(baseURL)
	if err != nil {
		return nil, err
	}
	ctx = WithoutRequestRedirects(ctx)
	endpoint := panel + "/api/v1/usage?page=1&page_size=20&model=" + url.QueryEscape(model)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errSub2APIBilling
	}
	req.Header.Set("Authorization", "Bearer "+session)
	req.Header.Set("User-Agent", DefaultBrowserUserAgent)
	ApplySiteIdentity(req, proxy)
	resp, err := DoWithProxy(ctx, req, proxy)
	if err != nil {
		return nil, errSub2APIBilling
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errSub2APIBilling
	}
	body, err := readPlatformResponseBody(resp.Body, 256<<10)
	var page struct {
		Code *int `json:"code"`
		Data struct {
			Items []sub2APIUsageRow `json:"items"`
		} `json:"data"`
	}
	if err != nil || json.Unmarshal(body, &page) != nil || page.Code == nil || *page.Code != 0 || page.Data.Items == nil || len(page.Data.Items) > 20 {
		return nil, errSub2APIBilling
	}
	var match *sub2APIUsageRow
	for i := range page.Data.Items {
		row := &page.Data.Items[i]
		if row.RequestID != "client:"+clientID {
			continue
		}
		if match != nil || row.Model != model || row.APIKey.Key != apiKey || row.ID <= 0 {
			return nil, errSub2APIBilling
		}
		match = row
	}
	// total_cost is before group discounts. A missing actual_cost must
	// never become a free request, even when total_cost is present.
	if match == nil || match.ActualCost == nil {
		return nil, nil
	}
	for _, row := range page.Data.Items {
		if row.ID == match.ID && row.RequestID != match.RequestID {
			return nil, errSub2APIBilling
		}
	}
	if *match.ActualCost < 0 || match.Input == nil || match.Output == nil || match.CreatedAt.IsZero() {
		return nil, errSub2APIBilling
	}
	for _, n := range []int64{*match.Input, *match.Output, match.CacheRead, match.CacheCreation} {
		if n < 0 || n > 1<<50 {
			return nil, errSub2APIBilling
		}
	}
	return &Sub2APICharge{
		Panel: panel, ID: match.ID, Input: *match.Input, Output: *match.Output,
		CacheRead: match.CacheRead, CacheCreation: match.CacheCreation,
		ActualCost: *match.ActualCost, CreatedAt: match.CreatedAt,
	}, nil
}
