package oauth

import (
	"context"
	"net/url"
	"strings"
)

const (
	antigravityAuthURL = "https://accounts.google.com/o/oauth2/v2/auth"
	// Public client identifier matching the source credential issuer.
	antigravityClientID              = "1071006060591-tmhssin2h21lcre235vtolojh4g403ep.apps.googleusercontent.com"
	antigravityLoopbackPort          = 51121
	antigravityLoopbackPath          = "/oauth-callback"
	antigravityLoopbackRedirectURI   = "http://localhost:51121/oauth-callback"
	antigravityGoogleAPIClient       = "google-cloud-sdk vscode_cloudshelleditor/0.1"
	antigravityUserAgent             = "google-api-nodejs-client/9.15.1"
	antigravityClientMetadata        = `{"ideType":"IDE_UNSPECIFIED","platform":"PLATFORM_UNSPECIFIED","pluginType":"GEMINI"}`
	antigravityInternalAPIVersion    = "v1internal"
	antigravityOnboardPollIntervalMs = 2000
	antigravityOnboardMaxAttempts    = 5
)

// antigravityTokenURL, antigravityUserinfoURL and antigravityUpstreamBaseURL
// are package vars (not consts) so tests can swap in local httptest servers
// via withAntigravityEndpointSwap, mirroring the grok.go pattern.
var (
	antigravityTokenURL        = "https://oauth2.googleapis.com/token"
	antigravityUserinfoURL     = "https://www.googleapis.com/oauth2/v1/userinfo?alt=json"
	antigravityUpstreamBaseURL = "https://cloudcode-pa.googleapis.com"
)

var antigravityScopes = []string{
	"https://www.googleapis.com/auth/cloud-platform",
	"https://www.googleapis.com/auth/userinfo.email",
	"https://www.googleapis.com/auth/userinfo.profile",
	"https://www.googleapis.com/auth/cclog",
	"https://www.googleapis.com/auth/experimentsandconfigs",
}

func init() {
	RegisterProvider(&OAuthProviderDefinition{
		Metadata: ProviderMetadata{
			Provider:                     ProviderAntigravity,
			Label:                        "Antigravity",
			Platform:                     "antigravity",
			Enabled:                      true,
			LoginType:                    "oauth",
			RequiresProjectId:            false,
			SupportsDirectAccountRouting: true,
			SupportsCloudValidation:      true,
			SupportsNativeProxy:          true,
		},
		Site: ProviderSiteConfig{
			Name:     "Google Antigravity OAuth",
			URL:      antigravityUpstreamBaseURL,
			Platform: "antigravity",
		},
		Loopback: LoopbackConfig{
			Host:        "127.0.0.1",
			Port:        antigravityLoopbackPort,
			Path:        antigravityLoopbackPath,
			RedirectURI: antigravityLoopbackRedirectURI,
		},
		BuildAuthorizationURL:     buildAntigravityAuthorizationURL,
		ExchangeAuthorizationCode: exchangeAntigravityAuthorizationCode,
		RefreshAccessToken:        refreshAntigravityAccessToken,
		BuildProxyHeaders:         buildAntigravityProxyHeaders,
	})
}

// ---- Auth URL (no PKCE) ----

func buildAntigravityAuthorizationURL(ctx context.Context, input BuildAuthURLInput) (string, error) {
	params := url.Values{}
	params.Set("client_id", antigravityClientID)
	params.Set("redirect_uri", input.RedirectURI)
	params.Set("response_type", "code")
	params.Set("access_type", "offline")
	params.Set("prompt", "consent")
	params.Set("scope", strings.Join(antigravityScopes, " "))
	params.Set("state", input.State)
	return antigravityAuthURL + "?" + params.Encode(), nil
}

// ---- Proxy Headers ----

func buildAntigravityProxyHeaders(ctx context.Context, input ProxyHeaderInput) map[string]string {
	return map[string]string{
		"User-Agent":        antigravityUserAgent,
		"X-Goog-Api-Client": antigravityGoogleAPIClient,
		"Client-Metadata":   antigravityClientMetadata,
	}
}
