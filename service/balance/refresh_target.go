package balance

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"reflect"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/service/alert"
	"github.com/deliciousbuding/metapi-go/store"
)

var errBalanceTargetChanged = errors.New("account or site changed during balance refresh")

func sameText(a, b *string) bool {
	return a == b || a != nil && b != nil && *a == *b
}

// Compare the inputs to the upstream request, not updated_at (second precision)
// or the entire extra_config. Other jobs can legitimately update check-in data
// or health while the request is in flight. Merge into the locked row below.
func sameBalanceTarget(before, current *service.AccountWithSite) bool {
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
	left, right := service.ParseExtraConfig(a.ExtraConfig), service.ParseExtraConfig(b.ExtraConfig)
	for _, key := range []string{"credentialMode", "platformUserId", "proxyUrl", "useSystemProxy", "autoRelogin", "sub2apiAuth", "tokenExpiresAt", "oauth"} {
		if !reflect.DeepEqual(left[key], right[key]) {
			return false
		}
	}
	return true
}

// withBalanceTarget is the write boundary for a single response. Never call
// an upstream or send notifications from apply. Lock the site first (the
// parent of accounts) so a concurrent site update/delete cannot pass the check.
func withBalanceTarget(ctx context.Context, db *store.DB, expected *service.AccountWithSite, event *alert.AccountAlert, apply func(*store.Tx, *service.AccountWithSite) error) error {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if db.Dialect == store.DialectPostgres {
		var siteID int64
		if err := tx.GetContext(ctx, &siteID, "SELECT id FROM sites WHERE id = ? FOR SHARE", expected.Site.ID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errBalanceTargetChanged
			}
			return err
		}
	}
	current, err := service.GetAccountWithSiteByIDForUpdate(tx, expected.Account.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return errBalanceTargetChanged
	}
	if err != nil {
		return err
	}
	if !sameBalanceTarget(expected, current) {
		return errBalanceTargetChanged
	}
	if err := apply(tx, current); err != nil {
		return err
	}
	send := false
	if event != nil {
		if err := bestEffortBalanceWrite(tx, current.Account.ID, "alert event", func() error {
			var err error
			send, err = event.RecordEvent(tx)
			return err
		}); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if send {
		event.Send(config.RuntimeSafe())
	}
	return nil
}

// History and events remain best effort. A failed statement in PostgreSQL
// would otherwise abort the balance/health update in the same transaction.
func bestEffortBalanceWrite(tx *store.Tx, accountID int64, name string, write func() error) error {
	if _, err := tx.Exec("SAVEPOINT balance_optional"); err != nil {
		return err
	}
	if err := write(); err != nil {
		slog.Warn("balance refresh: optional write failed", "operation", name, "accountID", accountID, "error", err)
		if _, err := tx.Exec("ROLLBACK TO SAVEPOINT balance_optional"); err != nil {
			return err
		}
	}
	_, err := tx.Exec("RELEASE SAVEPOINT balance_optional")
	return err
}
