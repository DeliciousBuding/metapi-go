// Package platform implements detection and operation adapters for the registered upstream API platforms.

// Inheritance chain (via Go struct embedding):

// BaseAdapter (base.go)
// ├── StandardAdapter (standard.go)
// │ ├── OpenAiAdapter (openai.go)
// │ ├── ClaudeAdapter (claude.go)
// │ ├── GeminiAdapter (gemini.go)
// │ │ └── GeminiCliAdapter (gemini_cli.go)
// │ └── CliProxyApiAdapter (cliproxyapi.go)
// ├── CodexAdapter (codex.go)
// ├── AntigravityAdapter (antigravity.go)
// ├── OneApiAdapter (oneapi.go)
// │ └── OneHubAdapter (onehub.go)
// │ └── DoneHubAdapter (donehub.go)
// ├── VeloeraAdapter (veloera.go)
// ├── Sub2ApiAdapter (sub2api.go)
// └── NewApiAdapter (newapi.go)
//
//	└── AnyRouterAdapter (anyrouter.go)
package platform

import (
	"context"
	"encoding/json"
)

// ProxyConfig carries optional proxy settings for a single request.
type ProxyConfig struct {
	ProxyURL      string
	CustomHeaders map[string]string
	// CustomHeadersOverrideRequest: when true, site custom headers overwrite
	// same-name request headers (site-wins opt-in). Default
	// false = request-wins (only fill missing headers).
	CustomHeadersOverrideRequest bool
	UseSystemProxy               bool
	InsecureSkipTLS              bool
	// ClearanceCookie is a per-site Cloudflare cf_clearance value injected as
	// a Cookie header on outbound requests to bypass CF challenges.
	ClearanceCookie string
	// BrowserUA overrides the global browser User-Agent for a specific site
	// (used to match the UA of a harvested cf_clearance cookie).
	BrowserUA string
	// ResinAccount records the Resin business-identity used for this request
	// (set by BuildPlatformProxyConfig when the resin forward proxy is active).
	// Downstream code (e.g. native wss reverse-proxy) can read this to set the
	// X-Resin-Account header on paths that bypass the HTTP forward proxy.
	ResinAccount string
	// UseUTLS switches the transport to a uTLS-backed DialTLSContext that
	// mimics Chrome's ClientHello (HelloChrome_Auto), masking the JA3/JA4
	// fingerprint that Cloudflare and similar WAFs use to block automated
	// traffic. When false (default) the standard crypto/tls transport is
	// used. Resolved from site-level use_utls or the global UTLS_ENABLED flag
	// by service.BuildPlatformProxyConfig; the platform layer only reads
	// the resolved bool.
	UseUTLS bool
}

// CheckinResult is the outcome of a daily checkin.
type CheckinResult struct {
	Stats          *CheckinStats
	ConfirmedWrite bool // the POST itself and the daily status both confirmed the claim
	Success        bool
	Message        string
	Reward         string // optional
	InProgress     bool   // another connection is already checking in this dashboard user
}

// SubscriptionPlanSummary describes a single subscription plan.
type SubscriptionPlanSummary struct {
	ID              *int     `json:"id,omitempty"`
	GroupID         *int     `json:"groupId,omitempty"`
	GroupName       string   `json:"groupName,omitempty"`
	Status          string   `json:"status,omitempty"`
	ExpiresAt       string   `json:"expiresAt,omitempty"`
	DailyUsedUsd    *float64 `json:"dailyUsedUsd,omitempty"`
	DailyLimitUsd   *float64 `json:"dailyLimitUsd,omitempty"`
	WeeklyUsedUsd   *float64 `json:"weeklyUsedUsd,omitempty"`
	WeeklyLimitUsd  *float64 `json:"weeklyLimitUsd,omitempty"`
	MonthlyUsedUsd  *float64 `json:"monthlyUsedUsd,omitempty"`
	MonthlyLimitUsd *float64 `json:"monthlyLimitUsd,omitempty"`
}

// SubscriptionSummary aggregates subscription data.
type SubscriptionSummary struct {
	ActiveCount   int
	TotalUsedUsd  float64
	Subscriptions []SubscriptionPlanSummary
}

// BalanceInfo holds balance and usage information in USD.
type BalanceInfo struct {
	Balance               float64              `json:"balance"`
	Used                  float64              `json:"used"`
	Quota                 float64              `json:"quota"`
	TodayIncome           *float64             `json:"todayIncome,omitempty"`
	TodayQuotaConsumption *float64             `json:"todayQuotaConsumption,omitempty"`
	SubscriptionSummary   *SubscriptionSummary `json:"subscriptionSummary,omitempty"`
	// BalanceOnly means the upstream did not report Used or Quota.
	BalanceOnly       bool               `json:"-"`
	BalanceConversion *BalanceConversion `json:"balanceConversion,omitempty"`
}

// LoginResult is the outcome of a login attempt.
type LoginResult struct {
	PlatformUserID *int
	Success        bool
	AccessToken    string
	Username       string
	Message        string
}

// UserInfo holds the authenticated user's profile.
type UserInfo struct {
	Username    string `json:"username"`
	DisplayName string `json:"displayName,omitempty"`
	Email       string `json:"email,omitempty"`
	Role        *int   `json:"role,omitempty"`
}

// TokenVerifyResult reports the result of token verification.
type TokenVerifyResult struct {
	PlatformUserID *int
	TokenType      string // "session", "apikey", "unknown"
	UserInfo       *UserInfo
	Balance        *BalanceInfo
	APIToken       string // first discovered API key (optional)
	Models         []string
}

// UpstreamTokenListPageLimit is the per-endpoint page size every adapter uses
// when it lists a site's upstream API tokens (new-api/one-api pass it as
// `size=`, sub2api as `page_size=`). It is exported because a caller that
// reasons about "this key is not in the upstream list" has to know whether the
// list could have been truncated: sub2api lists two endpoints, so its combined
// answer can reach twice this size, and an absent key only proves revocation
// when the listing was complete.
const UpstreamTokenListPageLimit = 100

// ApiTokenInfo describes a single API key/token.
type ApiTokenInfo struct {
	Name       string `json:"name"`
	Key        string `json:"key"`
	Enabled    bool   `json:"enabled"`
	TokenGroup string `json:"tokenGroup,omitempty"`
}

// SiteAnnouncement is a notice or announcement from the upstream platform.
type SiteAnnouncement struct {
	SourceKey         string          `json:"sourceKey"`
	Title             string          `json:"title"`
	Content           string          `json:"content"`
	Level             string          `json:"level"` // "info", "warning", "error"
	SourceURL         string          `json:"sourceUrl,omitempty"`
	StartsAt          string          `json:"startsAt,omitempty"`
	EndsAt            string          `json:"endsAt,omitempty"`
	UpstreamCreatedAt string          `json:"upstreamCreatedAt,omitempty"`
	UpstreamUpdatedAt string          `json:"upstreamUpdatedAt,omitempty"`
	RawPayload        json.RawMessage `json:"rawPayload,omitempty"`
}

// CreateAPITokenOptions holds parameters for creating a new API key.
type CreateAPITokenOptions struct {
	Name               string
	Group              string
	UnlimitedQuota     bool    // default true
	RemainQuota        float64 // default 0
	ExpiredTime        int64   // Unix timestamp, -1 = never expire
	AllowIPs           string
	ModelLimitsEnabled bool
	ModelLimits        string
}

// PlatformAdapter is the interface every platform adapter must implement.
type PlatformAdapter interface {
	PlatformName() string

	// Detect returns true if the given URL can be handled by this adapter.
	Detect(ctx context.Context, url string) (bool, error)

	// Session management.
	// platformUserId is for NewApi-fork platforms' cookie-based auth fallback.
	Login(ctx context.Context, url, username, password string, platformUserId *int, proxy *ProxyConfig) (*LoginResult, error)
	GetUserInfo(ctx context.Context, url, accessToken string, platformUserId *int, proxy *ProxyConfig) (*UserInfo, error)
	VerifyToken(ctx context.Context, url, token string, platformUserId *int, proxy *ProxyConfig) (*TokenVerifyResult, error)

	// Daily operations.
	Checkin(ctx context.Context, url, accessToken string, platformUserId *int, proxy *ProxyConfig) (*CheckinResult, error)
	GetBalance(ctx context.Context, url, accessToken string, platformUserId *int, proxy *ProxyConfig) (*BalanceInfo, error)

	// Model discovery: returns model ID strings.
	GetModels(ctx context.Context, url, token string, platformUserId *int, proxy *ProxyConfig) ([]string, error)

	// Token management (NewAPI-style platforms).
	GetAPIToken(ctx context.Context, url, accessToken string, platformUserId *int, proxy *ProxyConfig) (*string, error)
	GetAPITokens(ctx context.Context, url, accessToken string, platformUserId *int, proxy *ProxyConfig) ([]ApiTokenInfo, error)
	CreateAPIToken(ctx context.Context, url, accessToken string, platformUserId *int, options *CreateAPITokenOptions, proxy *ProxyConfig) (bool, error)
	DeleteAPIToken(ctx context.Context, url, accessToken string, tokenKey string, platformUserId *int, proxy *ProxyConfig) error

	// Announcements and groups.
	GetSiteAnnouncements(ctx context.Context, url, accessToken string, platformUserId *int, proxy *ProxyConfig) ([]SiteAnnouncement, error)
	GetUserGroups(ctx context.Context, url, accessToken string, platformUserId *int, proxy *ProxyConfig) ([]string, error)
}

// LoginReusingCredential lets adapters with durable dashboard credentials
// validate an already-stored credential before requesting another one. Other
// platforms retain their usual login behavior.
func LoginReusingCredential(adp PlatformAdapter, ctx context.Context, url, username, password string, platformUserID *int, proxy *ProxyConfig, existing string) (*LoginResult, error) {
	if reusable, ok := adp.(interface {
		LoginWithExistingCredential(context.Context, string, string, string, *int, *ProxyConfig, string) (*LoginResult, error)
	}); ok {
		return reusable.LoginWithExistingCredential(ctx, url, username, password, platformUserID, proxy, existing)
	}
	return adp.Login(ctx, url, username, password, platformUserID, proxy)
}
