package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/deliciousbuding/metapi-go/platform"
	"github.com/deliciousbuding/metapi-go/store"
)

type pricingRequest struct {
	identity string
	userID   *int
	proxy    *platform.ProxyConfig
}

func pricingDisabled(source *store.AccountPricingSource) bool {
	return strings.EqualFold(strings.TrimSpace(source.Account.Status), "disabled") ||
		strings.EqualFold(strings.TrimSpace(source.Site.Status), "disabled")
}

func newPricingRequest(source *store.AccountPricingSource) (pricingRequest, error) {
	a, s := &source.Account, &source.Site
	userID := resolveModelRefreshPlatformUserIDPtr(a.ExtraConfig, a.Username)
	proxy := BuildPlatformProxyConfig(nil, a, s)
	// Bind the actual request and its credential/proxy settings, never the
	// entire extra_config (health and balance updates do not change identity).
	extra := ParseExtraConfig(a.ExtraConfig)
	input, err := json.Marshal([]any{
		a.ID, a.SiteID, a.Username, a.AccessToken, a.APIToken, a.OAuthProvider, a.OAuthAccountKey, a.OAuthProjectID,
		userID, extra["credentialMode"], extra["proxyUrl"], extra["useSystemProxy"],
		s.URL, s.Platform, s.APIKey, s.ProxyURL, s.UseSystemProxy, s.CustomHeaders, s.CustomHeadersOverrideRequestHeaders,
		s.ResinEnabled, s.UseUTLS, s.CfClearance, s.BrowserUA, proxy,
	})
	if err != nil {
		return pricingRequest{}, err
	}
	return pricingRequest{identity: fmt.Sprintf("%x", sha256.Sum256(input)), userID: userID, proxy: proxy}, nil
}

// Only the digest is persisted alongside normalized prices. An attempt with
// no valid previous quote still needs an identity for its error and timestamp.
type savedAccountPricing struct {
	Identity string `json:"_identity"`
	*platform.AccountPricing
}

func currentPricing(payload, identity string) (savedAccountPricing, error) {
	var saved savedAccountPricing
	if payload != "" {
		if err := json.Unmarshal([]byte(payload), &saved); err != nil {
			return savedAccountPricing{}, fmt.Errorf("invalid saved account pricing: %w", err)
		}
	}
	// Legacy snapshots have no provable owner. Never adopt one on failure.
	if saved.Identity != identity {
		return savedAccountPricing{}, nil
	}
	return saved, nil
}

// RefreshAccountPricing is an explicit bounded management request. Reading the
// comparison page never triggers upstream requests.
func RefreshAccountPricing(ctx context.Context, db *store.DB, accountID int64) error {
	row, err := store.LoadAccountPricingSource(ctx, db, accountID)
	if err != nil {
		return err
	}
	if pricingDisabled(&row) {
		return fmt.Errorf("account or site disabled")
	}
	adapter, ok := platform.GetAdapter(row.Site.Platform).(platform.PricingProvider)
	if !ok {
		return fmt.Errorf("pricing is unsupported for this platform")
	}
	if strings.TrimSpace(row.Account.AccessToken) == "" {
		return fmt.Errorf("management credential required")
	}
	request, err := newPricingRequest(&row)
	if err != nil {
		return err
	}
	callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	prices, fetchErr := adapter.GetPricing(callCtx, row.Site.URL, row.Account.AccessToken, request.userID, request.proxy)
	now := time.Now().UTC().Format(time.RFC3339)
	snapshot := store.AccountPricingSnapshot{AccountID: accountID, AttemptedAt: now}
	if fetchErr != nil {
		// Upstream errors may echo request credentials.
		snapshot.LastError = "upstream_error"
		prices = nil
	} else {
		snapshot.FetchedAt = now
	}
	payload, err := json.Marshal(savedAccountPricing{request.identity, prices})
	if err != nil {
		return err
	}
	snapshot.Payload = string(payload)
	if err := request.publish(ctx, db, snapshot); err != nil {
		return err
	}
	if fetchErr != nil {
		return fmt.Errorf("upstream pricing refresh failed")
	}
	return nil
}

func (request pricingRequest) publish(ctx context.Context, db *store.DB, snapshot store.AccountPricingSnapshot) error {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	current, err := store.LoadAccountPricingSource(ctx, tx, snapshot.AccountID)
	if err != nil {
		return err
	}
	check, err := newPricingRequest(&current)
	if err != nil {
		return err
	}
	if pricingDisabled(&current) || request.identity != check.identity {
		return fmt.Errorf("account or site changed during pricing refresh")
	}
	if snapshot.LastError != "" {
		previous, err := store.LoadAccountPricingTx(ctx, tx, snapshot.AccountID)
		if err != nil {
			return err
		}
		saved, err := currentPricing(previous.Payload, request.identity)
		if err != nil {
			return err
		}
		if saved.AccountPricing != nil {
			snapshot.Payload = previous.Payload
			snapshot.FetchedAt = previous.FetchedAt
		}
	}
	if err := store.SaveAccountPricingTx(ctx, tx, snapshot); err != nil {
		return err
	}
	return tx.Commit()
}

// CurrentAccountPricing contains the admin summary and verified prices, never
// the source credentials or the stored identity digest.
type CurrentAccountPricing struct {
	AccountID   int64                    `json:"accountId"`
	SiteID      int64                    `json:"-"`
	SiteName    string                   `json:"siteName"`
	Username    string                   `json:"username"`
	Platform    string                   `json:"platform"`
	FetchedAt   string                   `json:"fetchedAt"`
	AttemptedAt string                   `json:"attemptedAt"`
	LastError   string                   `json:"lastError"`
	Supported   bool                     `json:"supported"`
	Pricing     *platform.AccountPricing `json:"-"`
}

// ListCurrentAccountPricing applies the full site/account grant before decoding
// a snapshot. An SQL account-ID filter alone cannot detect a site transfer.
func ListCurrentAccountPricing(ctx context.Context, db *store.DB, visible func(siteID, accountID int64) bool, filters string, args ...any) ([]CurrentAccountPricing, error) {
	rows, err := store.ListAccountPricing(ctx, db, filters, args...)
	if err != nil {
		return nil, err
	}
	accounts := make([]CurrentAccountPricing, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		if pricingDisabled(&row.AccountPricingSource) || (visible != nil && !visible(row.Site.ID, row.AccountID)) {
			continue
		}
		account := CurrentAccountPricing{AccountID: row.AccountID, SiteID: row.Site.ID, SiteName: row.Site.Name, Platform: row.Site.Platform}
		if row.Account.Username != nil {
			account.Username = *row.Account.Username
		}
		_, account.Supported = platform.GetAdapter(account.Platform).(platform.PricingProvider)
		if row.Payload != "" {
			request, err := newPricingRequest(&row.AccountPricingSource)
			if err != nil {
				return nil, err
			}
			saved, err := currentPricing(row.Payload, request.identity)
			if err != nil {
				return nil, err
			}
			if saved.Identity != "" {
				account.Pricing = saved.AccountPricing
				account.FetchedAt, account.AttemptedAt, account.LastError = row.FetchedAt, row.AttemptedAt, row.LastError
			}
		}
		accounts = append(accounts, account)
	}
	return accounts, nil
}
