package platform

import (
	"context"
	"strings"
)

// AnyRouterAdapter uses the New API dashboard and explicit daily check-in.
type AnyRouterAdapter struct {
	*NewApiAdapter
}

// Detect matches URL keyword "anyrouter" (case-insensitive).
func (a *AnyRouterAdapter) Detect(ctx context.Context, url string) (bool, error) {
	return strings.Contains(strings.ToLower(url), "anyrouter"), nil
}

func (a *AnyRouterAdapter) Checkin(ctx context.Context, baseURL, token string, userID *int, proxy *ProxyConfig) (*CheckinResult, error) {
	return a.standardCheckin(ctx, baseURL, token, userID, proxy), nil
}
