package balance

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/platform"
	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/service/alert"
	"github.com/deliciousbuding/metapi-go/store"
)

// sub2apiRefreshSingleflight provides deduplication for concurrent Sub2Api token refreshes.
var (
	sub2apiRefreshMu       sync.Mutex
	sub2apiRefreshInFlight = map[int64]*sub2apiRefreshPromise{}
)

type sub2apiRefreshPromise struct {
	db     *store.DB
	target service.AccountWithSite
	done   chan struct{}
	once   sync.Once
	result sub2apiRefreshResult
}

type sub2apiRefreshResult struct {
	accessToken string
	err         error
}

func newSub2APIRefreshPromise() *sub2apiRefreshPromise {
	return &sub2apiRefreshPromise{done: make(chan struct{})}
}

func (p *sub2apiRefreshPromise) wait(ctx context.Context) sub2apiRefreshResult {
	select {
	case <-p.done:
		return p.result
	case <-ctx.Done():
		return sub2apiRefreshResult{err: ctx.Err()}
	}
}

func (p *sub2apiRefreshPromise) resolve(result sub2apiRefreshResult) {
	p.once.Do(func() {
		p.result = result
		close(p.done)
	})
}

// refreshSub2ApiManagedSessionSingleflight refreshes a Sub2Api managed session token.
// Only callers that started from the same credentials and site may reuse
// the result. An account ID alone can outlive a rebind.
func refreshSub2ApiManagedSessionSingleflight(ctx context.Context, cfg *config.Config, db *store.DB, aws *service.AccountWithSite) (string, error) {
	accountID := aws.Account.ID
	sub2apiRefreshMu.Lock()
	if p, ok := sub2apiRefreshInFlight[accountID]; ok {
		sub2apiRefreshMu.Unlock()
		if p.db != db || !sameBalanceTarget(&p.target, aws) {
			return "", errBalanceTargetChanged
		}
		result := p.wait(ctx)
		return result.accessToken, result.err
	}
	p := newSub2APIRefreshPromise()
	p.db, p.target = db, *aws
	sub2apiRefreshInFlight[accountID] = p
	sub2apiRefreshMu.Unlock()

	defer func() {
		sub2apiRefreshMu.Lock()
		delete(sub2apiRefreshInFlight, accountID)
		sub2apiRefreshMu.Unlock()
	}()

	token, err := tryAutoReloginBalance(ctx, cfg, db, aws)
	p.resolve(sub2apiRefreshResult{accessToken: token, err: err})
	return token, err
}

// shouldAttemptAutoReloginBalance checks if auto-relogin should be attempted for balance refresh.
// Has extra patterns beyond the checkin version: unauthorized, forbidden, not login, not logged.
func shouldAttemptAutoReloginBalance(message string) bool {
	if message == "" {
		return false
	}
	if alert.IsTokenExpiredError(0, message) {
		return true
	}
	text := strings.ToLower(message)
	return strings.Contains(text, "access token") ||
		strings.Contains(text, "new-api-user") ||
		strings.Contains(text, "unauthorized") ||
		strings.Contains(text, "forbidden") ||
		strings.Contains(text, "not login") ||
		strings.Contains(text, "not logged")
}

// tryAutoReloginBalance attempts re-login for balance refresh.
func tryAutoReloginBalance(ctx context.Context, cfg *config.Config, db *store.DB, aws *service.AccountWithSite) (string, error) {
	account, site := &aws.Account, &aws.Site
	adp := platform.GetAdapter(site.Platform)
	if adp == nil {
		return "", fmt.Errorf("no adapter for platform %s", site.Platform)
	}

	relogin := service.GetAutoReloginConfig(account.ExtraConfig)
	if relogin == nil {
		return "", fmt.Errorf("no auto-relogin config")
	}

	password := service.DecryptPassword(cfg, relogin.PasswordCipher)
	if password == "" {
		return "", fmt.Errorf("failed to decrypt password")
	}

	// The failed probe may already be obsolete. Do not start another login
	// with the old password in that case. Check again when publishing below.
	current, err := service.GetAccountWithSiteByID(db, account.ID)
	if err != nil {
		return "", err
	}
	if !sameBalanceTarget(aws, current) {
		return "", errBalanceTargetChanged
	}
	proxyConfig := service.BuildPlatformProxyConfig(cfg, account, site)

	result, err := platform.LoginReusingCredential(adp, ctx, site.URL, relogin.Username, password, nil, proxyConfig, account.AccessToken)
	if err != nil || !result.Success || result.AccessToken == "" {
		if err != nil {
			return "", err
		}
		return "", fmt.Errorf("login failed: %s", result.Message)
	}

	err = withBalanceTarget(ctx, db, aws, nil, func(tx *store.Tx, current *service.AccountWithSite) error {
		updates := map[string]any{"accessToken": result.AccessToken}
		if current.Account.Status == "expired" {
			updates["status"] = "active"
		}
		return service.UpdateAccountFieldsTx(tx, account.ID, updates)
	})
	if err != nil {
		return "", err
	}
	return result.AccessToken, nil
}
