package balance

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"time"

	"github.com/deliciousbuding/metapi-go/platform"
	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/service/alert"
	"github.com/deliciousbuding/metapi-go/store"
)

// lowBalanceAlertThreshold is the per-account balance floor that triggers a
// real-time low-balance alert after a successful refresh (G1). Matches the TS
// lowBalanceAccounts threshold (balance < 1). Tunable: raise to alert sooner.
const lowBalanceAlertThreshold = 1.0

func recordBalanceFailure(ctx context.Context, db *store.DB, aws *service.AccountWithSite, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	account, site := &aws.Account, &aws.Site
	message := alert.AppendSessionTokenRebindHint(err.Error())
	var expired *alert.AccountAlert
	if !service.IsAPIKeyConnection(account) && alert.ShouldMarkAccountExpired(0, message) {
		expired = alert.PrepareTokenExpired(db, alert.TokenExpiredParams{
			AccountID: account.ID, Username: account.Username,
			SiteName: &site.Name, Detail: message,
		})
	}
	writeErr := withBalanceTarget(ctx, db, aws, expired, func(tx *store.Tx, current *service.AccountWithSite) error {
		if expired != nil {
			return expired.MarkExpired(tx)
		}
		return service.SetAccountRuntimeHealth(tx, current.Account.ID, service.RuntimeHealthEntry{
			State: service.HealthUnhealthy, Reason: message, Source: service.HealthSourceBalance,
		})
	})
	if writeErr != nil {
		return fmt.Errorf("%s%w", errSaveBalancePrefix, writeErr)
	}
	return fmt.Errorf("%s", message)
}

func saveRefreshedBalance(ctx context.Context, db *store.DB, aws *service.AccountWithSite, info *platform.BalanceInfo) error {
	low := alert.PrepareLowBalance(db, alert.LowBalanceParams{
		AccountID: aws.Account.ID, Username: aws.Account.Username, SiteName: &aws.Site.Name,
		Balance: info.Balance, Threshold: lowBalanceAlertThreshold,
	})
	err := withBalanceTarget(ctx, db, aws, low, func(tx *store.Tx, current *service.AccountWithSite) error {
		if err := updateBalance(tx, current, info); err != nil {
			return err
		}
		// A history row requires measured usage and quota. Inserting zeros
		// would invent consumption and income in the daily analysis.
		if info.BalanceOnly {
			return nil
		}
		return bestEffortBalanceWrite(tx, current.Account.ID, "balance history", func() error {
			return recordBalanceSnapshot(tx, current.Account.ID, info.Balance, info.Used, info.Quota)
		})
	})
	if err != nil {
		return fmt.Errorf("%s%w", errSaveBalancePrefix, err)
	}
	return nil
}

func updateBalance(tx *store.Tx, aws *service.AccountWithSite, balanceInfo *platform.BalanceInfo) error {
	account, site := &aws.Account, &aws.Site
	// Update todayIncome snapshot
	nextExtraConfig := account.ExtraConfig
	if balanceInfo.TodayIncome != nil && !math.IsNaN(*balanceInfo.TodayIncome) && !math.IsInf(*balanceInfo.TodayIncome, 0) {
		nextExtraConfig = service.UpdateTodayIncomeSnapshot(nextExtraConfig, *balanceInfo.TodayIncome, time.Now())
	}
	if balanceInfo.SubscriptionSummary != nil && service.IsSub2ApiPlatform(site.Platform) {
		subSummary := service.BuildStoredSub2ApiSubscriptionSummary(balanceInfo.SubscriptionSummary)
		nextExtraConfig = service.MergeExtraConfig(nextExtraConfig, map[string]any{
			"sub2apiSubscription": subSummary,
		})
	}

	updates := map[string]any{
		"balance":            balanceInfo.Balance,
		"balanceUsed":        balanceInfo.Used,
		"quota":              balanceInfo.Quota,
		"lastBalanceRefresh": time.Now().UTC().Format(time.RFC3339),
	}
	if balanceInfo.BalanceOnly {
		updates["balanceUsed"], updates["quota"] = nil, nil
	}
	if account.Status == "expired" && !balanceInfo.BalanceOnly {
		updates["status"] = "active"
	}
	if nextExtraConfig != nil && (account.ExtraConfig == nil || *nextExtraConfig != *account.ExtraConfig) {
		updates["extraConfig"] = *nextExtraConfig
	}
	if err := service.UpdateAccountFieldsTx(tx, account.ID, updates); err != nil {
		return err
	}

	health := service.RuntimeHealthEntry{
		State: service.HealthHealthy, Reason: "balance refresh succeeded", Source: service.HealthSourceBalance,
	}
	existingHealth := service.ExtractRuntimeHealth(nextExtraConfig)
	if service.IsUnsupportedCheckinRuntimeHealth(existingHealth) {
		reason := "site does not support check-in endpoint"
		source := service.HealthSourceCheckin
		if existingHealth.Reason != "" {
			reason = existingHealth.Reason
		}
		if existingHealth.Source != "" {
			source = existingHealth.Source
		}
		health = service.RuntimeHealthEntry{
			State: service.HealthDegraded, Reason: reason, Source: source,
		}
	}
	return service.SetAccountRuntimeHealth(tx, account.ID, health)
}

type snapshotExecer interface {
	Exec(string, ...any) (sql.Result, error)
}

// recordBalanceSnapshot UPSERTs a per-day balance snapshot.
// One row per (local_day, account_id); same-day re-refresh overwrites so the
// trend reflects the latest-known balance of the day.
// SQL is dialect-unified — both Postgres and SQLite ≥3.24 support
// ON CONFLICT (...) DO UPDATE with the excluded pseudo-row.
func recordBalanceSnapshot(db snapshotExecer, accountID int64, balance, used, quota float64) error {
	if db == nil {
		return nil
	}
	now := time.Now().UTC()
	day := now.Format("2006-01-02")
	ts := now.Format(time.RFC3339)
	const q = `INSERT INTO balance_history (account_id, balance, balance_used, quota, local_day, captured_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (local_day, account_id) DO UPDATE SET
			balance = excluded.balance,
			balance_used = excluded.balance_used,
			quota = excluded.quota,
			captured_at = excluded.captured_at,
			created_at = excluded.created_at`
	_, err := db.Exec(q, accountID, balance, used, quota, day, ts, ts)
	return err
}
