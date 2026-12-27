package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/platform"
	"github.com/deliciousbuding/metapi-go/store"
)

var ErrAccountTargetChanged = errors.New("account or site changed during request")

func sameText(a, b *string) bool {
	return a == b || a != nil && b != nil && *a == *b
}

// Compare the inputs to the upstream request, not updated_at (second precision)
// or the entire extra_config. Other jobs can legitimately update check-in data
// or health while the request is in flight. Merge into the locked row below.
func SameAccountTarget(before, current *AccountWithSite) bool {
	a, b := &before.Account, &current.Account
	s, t := &before.Site, &current.Site
	if a.ID != b.ID || a.SiteID != b.SiteID || a.CreatedAt != b.CreatedAt || a.Status != b.Status ||
		a.AccessToken != b.AccessToken || !sameText(a.APIToken, b.APIToken) ||
		!sameText(a.Username, b.Username) || !sameText(a.OAuthProvider, b.OAuthProvider) ||
		!sameText(a.OAuthAccountKey, b.OAuthAccountKey) || !sameText(a.OAuthProjectID, b.OAuthProjectID) ||
		s.ID != t.ID || s.URL != t.URL || s.Platform != t.Platform || s.Status != t.Status ||
		s.UseSystemProxy != t.UseSystemProxy || !sameText(s.ProxyURL, t.ProxyURL) ||
		!reflect.DeepEqual(s.ResinEnabled, t.ResinEnabled) || !reflect.DeepEqual(s.UseUTLS, t.UseUTLS) ||
		!sameText(s.BrowserUA, t.BrowserUA) || !sameText(s.CfClearance, t.CfClearance) ||
		!sameText(s.CustomHeaders, t.CustomHeaders) || s.CustomHeadersOverrideRequestHeaders != t.CustomHeadersOverrideRequestHeaders {
		return false
	}
	if sameText(a.ExtraConfig, b.ExtraConfig) {
		return true
	}
	left, right := ParseExtraConfig(a.ExtraConfig), ParseExtraConfig(b.ExtraConfig)
	for _, key := range []string{"credentialMode", "platformUserId", "proxyUrl", "useSystemProxy", "autoRelogin", "sub2apiAuth", "tokenExpiresAt", "oauth"} {
		if !reflect.DeepEqual(left[key], right[key]) {
			return false
		}
	}
	return true
}

// WithAccountTarget publishes a response only to the account and site that
// produced it. Lock the parent site first. Keep network I/O outside apply.
func WithAccountTarget(ctx context.Context, db *store.DB, expected *AccountWithSite, apply func(*store.Tx, *AccountWithSite) error) error {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if db.Dialect == store.DialectPostgres {
		var siteID int64
		if err := tx.GetContext(ctx, &siteID, "SELECT id FROM sites WHERE id = ? FOR SHARE", expected.Site.ID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrAccountTargetChanged
			}
			return err
		}
	}
	current, err := GetAccountWithSiteByIDForUpdate(tx, expected.Account.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAccountTargetChanged
	}
	if err != nil {
		return err
	}
	if !SameAccountTarget(expected, current) {
		return ErrAccountTargetChanged
	}
	if err := apply(tx, current); err != nil {
		return err
	}
	return tx.Commit()
}

// ReloginAccount refreshes a saved session only if both the local binding and upstream user still match.
func ReloginAccount(ctx context.Context, cfg *config.Config, db *store.DB, aws *AccountWithSite) (string, error) {
	account, site := &aws.Account, &aws.Site
	adp := platform.GetAdapter(site.Platform)
	if adp == nil {
		return "", fmt.Errorf("no adapter for platform %s", site.Platform)
	}

	relogin := GetAutoReloginConfig(account.ExtraConfig)
	if relogin == nil {
		return "", fmt.Errorf("no auto-relogin config")
	}

	password := DecryptPassword(cfg, relogin.PasswordCipher)
	if password == "" {
		return "", fmt.Errorf("failed to decrypt password")
	}

	// The failed probe may already be obsolete. Do not start another login
	// with the old password in that case. Check again when publishing below.
	current, err := GetAccountWithSiteByID(db, account.ID)
	if err != nil {
		return "", err
	}
	if !SameAccountTarget(aws, current) {
		return "", ErrAccountTargetChanged
	}
	proxyConfig := BuildPlatformProxyConfig(cfg, account, site)

	result, err := platform.LoginReusingCredential(adp, ctx, site.URL, relogin.Username, password, nil, proxyConfig, account.AccessToken)
	if err != nil || !result.Success || result.AccessToken == "" {
		if err != nil {
			return "", err
		}
		return "", fmt.Errorf("login failed: %s", result.Message)
	}

	if uid, ok := GetPlatformUserIdFromExtraConfig(account.ExtraConfig); ok && result.PlatformUserID != nil && int64(*result.PlatformUserID) != uid {
		return "", errors.New("re-login returned a different user ID")
	}
	err = WithAccountTarget(ctx, db, aws, func(tx *store.Tx, current *AccountWithSite) error {
		updates := map[string]any{"accessToken": result.AccessToken}
		if current.Account.Status == "expired" {
			updates["status"] = "active"
		}
		return UpdateAccountFieldsTx(tx, account.ID, updates)
	})
	if err != nil {
		return "", err
	}
	return result.AccessToken, nil
}
