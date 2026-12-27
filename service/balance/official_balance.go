package balance

import (
	"context"
	"strings"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/platform"
	"github.com/deliciousbuding/metapi-go/service"
)

// ReadOfficialBalance only reads the supplied account snapshot. An unsupported
// site or credential stays on the existing refresh path (official=false).
// An attempted query never falls back to a session probe or a zero balance.
func ReadOfficialBalance(ctx context.Context, cfg *config.Config, aws *service.AccountWithSite) (info *platform.BalanceInfo, official bool, err error) {
	account, site := &aws.Account, &aws.Site
	if isAccountDisabled(account.Status) || IsSiteDisabled(site.Status) {
		return nil, false, nil
	}
	provider, err := service.OfficialBalanceProvider(account, site.Platform, site.URL)
	if err != nil {
		return nil, true, err
	}
	if provider == nil {
		return nil, false, nil
	}
	info, err = readOfficialAPIKeyBalance(ctx, cfg, aws, provider)
	return info, true, err
}

func readOfficialAPIKeyBalance(ctx context.Context, cfg *config.Config, aws *service.AccountWithSite, provider platform.OfficialBalanceProvider) (*platform.BalanceInfo, error) {
	account, site := &aws.Account, &aws.Site
	// The default API key is mirrored in api_token, including legacy accounts.
	// Never substitute a session, a site-wide secret or another account token.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	proxy := service.BuildPlatformProxyConfig(cfg, account, site)
	return provider.ReadBalance(ctx, strings.TrimSpace(*account.APIToken), proxy, platform.DefaultBalanceCNYPerUSD)
}
