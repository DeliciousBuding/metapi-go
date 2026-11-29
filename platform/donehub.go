package platform

import (
	"context"
	"strings"
)

// DoneHubAdapter extends OneHubAdapter with checkin unsupported, remaining-quota balance, and /api/notice.
type DoneHubAdapter struct {
	*OneHubAdapter
}

// Detect: URL keyword match "donehub" or "done-hub" (title-first platform).
func (d *DoneHubAdapter) Detect(ctx context.Context, url string) (bool, error) {
	lower := strings.ToLower(url)
	return strings.Contains(lower, "donehub") || strings.Contains(lower, "done-hub"), nil
}

// Checkin: always unsupported for DoneHub.
func (d *DoneHubAdapter) Checkin(ctx context.Context, url, accessToken string, platformUserId *int, proxy *ProxyConfig) (*CheckinResult, error) {
	return &CheckinResult{Success: false, Message: "checkin endpoint not found"}, nil
}

// GetBalance: quota=remaining, total=quota+used, divisor=500000.
func (d *DoneHubAdapter) GetBalance(ctx context.Context, baseURL, accessToken string, platformUserId *int, proxy *ProxyConfig) (*BalanceInfo, error) {
	return fetchOneAPIBalance(ctx, baseURL, authBearerHeaders(accessToken), proxy, 500000, true)
}

// GetSiteAnnouncements: GET /api/notice.
func (d *DoneHubAdapter) GetSiteAnnouncements(ctx context.Context, baseURL, accessToken string, platformUserId *int, proxy *ProxyConfig) ([]SiteAnnouncement, error) {
	return fetchNoticeAnnouncements(ctx, baseURL, proxy)
}
