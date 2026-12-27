package alert

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/service"
	notifypkg "github.com/deliciousbuding/metapi-go/service/notify"
	"github.com/deliciousbuding/metapi-go/store"
)

// TokenExpiredParams holds parameters for reportTokenExpired.
type TokenExpiredParams struct {
	AccountID  int64
	Username   *string
	SiteName   *string
	Detail     string
	HTTPStatus int // optional; 0 means classify from Detail alone
}

// ReportTokenExpired reports a confirmed token expiration event and marks the account expired.
// Defense-in-depth : even if a caller forgets ShouldMarkAccountExpired,
// this function no-ops unless classification confirms ClassExpired. Generic 401,
// network, 429, and 5xx must never force-mark accounts.status='expired'.
// Mirrors TS reportTokenExpired() with a hard mark guard.
func ReportTokenExpired(cfg *config.RuntimeSettings, db *store.DB, params TokenExpiredParams) {
	PrepareTokenExpired(db, params).report(cfg, db)
}

// AccountAlert separates the database changes from network delivery. Balance
// refreshes record the alert while the target is locked and send after commit.
type AccountAlert struct {
	accountID                 int64
	eventType, title, message string
	level                     notifypkg.NotificationLevel
	taskTag                   string
	expiredReason             string
}

type accountAlertStore interface {
	Exec(query string, args ...any) (sql.Result, error)
	Get(dest any, query string, args ...any) error
	DriverName() string
}

// PrepareTokenExpired classifies and enriches the alert without writing state.
func PrepareTokenExpired(db *store.DB, params TokenExpiredParams) *AccountAlert {
	if !ShouldMarkAccountExpired(params.HTTPStatus, params.Detail) {
		slog.Info("ReportTokenExpired skipped: detail is not confirmed credential expiry",
			"accountID", params.AccountID,
			"httpStatus", params.HTTPStatus,
			"detail", params.Detail,
		)
		return nil
	}

	accountLabel := orID(params.Username, params.AccountID)
	siteLabel := "unknown-site"
	if params.SiteName != nil {
		siteLabel = *params.SiteName
	}

	detailText := ""
	if params.Detail != "" {
		detailText = AppendSessionTokenRebindHint(params.Detail)
	}
	detail := ""
	if detailText != "" {
		detail = fmt.Sprintf(" (%s)", detailText)
	}

	message := enrichAlertMessage(db, fmt.Sprintf("%s @ %s token is invalid or expired%s", accountLabel, siteLabel, detail),
		alertEnrichmentScope{accountID: &params.AccountID})
	healthReason := "access token expired"
	if detailText != "" {
		healthReason = "access token expired: " + detailText
	}
	return &AccountAlert{
		accountID: params.AccountID, eventType: "token", title: "Token expired", message: message,
		level: notifypkg.LevelError, taskTag: "token_expired", expiredReason: healthReason,
	}
}

// LowBalanceParams holds parameters for reportLowBalance.
type LowBalanceParams struct {
	AccountID int64
	Username  *string
	SiteName  *string
	Balance   float64 // current balance after refresh
	Threshold float64 // alert when Balance < Threshold
}

// lowBalanceEventWindow is the dedup window: at most one low-balance alert
// per account per window to avoid spamming on every refresh while the balance
// stays low. Matches the "real-time on first crossing" intent (TS only counted
// lowBalanceAccounts in a daily summary; this fires immediately on refresh).
const lowBalanceEventWindow = 24 * time.Hour

// ReportLowBalance fires a real-time low-balance alert when an account's
// balance drops below a threshold right after a refresh. Deduped per account
// per lowBalanceEventWindow via the events table (no spam while low).
//
// G1: the TS original only counted lowBalanceAccounts in a daily summary
// (balance < 1) — it never fired a real-time trigger. metapi-go does better:
// the alert lands as soon as the refresh observes the low balance.
func ReportLowBalance(cfg *config.RuntimeSettings, db *store.DB, params LowBalanceParams) {
	PrepareLowBalance(db, params).report(cfg, db)
}

// PrepareLowBalance resolves the message before starting a write transaction.
func PrepareLowBalance(db *store.DB, params LowBalanceParams) *AccountAlert {
	if db == nil || params.Balance >= params.Threshold {
		return nil
	}

	accountLabel := orID(params.Username, params.AccountID)
	siteLabel := "unknown-site"
	if params.SiteName != nil {
		siteLabel = *params.SiteName
	}

	msg := enrichAlertMessage(db,
		fmt.Sprintf("%s @ %s low balance: current $%.2f (threshold $%.2f)",
			accountLabel, siteLabel, params.Balance, params.Threshold),
		alertEnrichmentScope{accountID: &params.AccountID})

	return &AccountAlert{
		accountID: params.AccountID, eventType: "balance", title: "Low balance", message: msg,
		level: notifypkg.LevelWarning, taskTag: "low_balance",
	}
}

// MarkExpired persists the status and auth health of a confirmed expiry.
func (a *AccountAlert) MarkExpired(db accountAlertStore) error {
	if a == nil || a.expiredReason == "" {
		return nil
	}
	if err := service.UpdateAccountFields(db, a.accountID, map[string]any{"status": "expired"}); err != nil {
		return err
	}
	return service.SetAccountRuntimeHealth(db, a.accountID, service.RuntimeHealthEntry{
		State: service.HealthUnhealthy, Reason: a.expiredReason, Source: service.HealthSourceAuth,
	})
}

// RecordEvent deduplicates under the account lock. A duplicate is the only
// reason to suppress delivery: event storage has always been best effort.
func (a *AccountAlert) RecordEvent(db accountAlertStore) (send bool, err error) {
	if a.eventType == "balance" {
		since := time.Now().UTC().Add(-lowBalanceEventWindow).Format(time.RFC3339)
		var recent int
		if err := db.Get(&recent,
			`SELECT COUNT(*) FROM events
			 WHERE type = 'balance' AND related_id = ? AND related_type = 'account'
			   AND created_at >= ?`, a.accountID, since); err != nil {
			return true, err
		}
		if recent > 0 {
			return false, nil
		}
	}
	return true, service.CreateEvent(db, a.eventType, a.title, a.message, string(a.level), a.accountID, "account")
}

// Send performs network I/O and must run after a successful commit.
func (a *AccountAlert) Send(cfg *config.RuntimeSettings) {
	notifypkg.SendNotification(cfg, a.title, a.message, string(a.level),
		&notifypkg.SendNotificationOptions{TaskTag: a.taskTag})
}

func (a *AccountAlert) report(cfg *config.RuntimeSettings, db *store.DB) {
	if a == nil {
		return
	}
	send, err := a.RecordEvent(db)
	if err != nil {
		slog.Warn("failed to record account alert", "error", err)
	}
	if err := a.MarkExpired(db); err != nil {
		slog.Warn("failed to mark account expired", "accountID", a.accountID, "error", err)
	}
	if send {
		a.Send(cfg)
	}
}

type ProxyAllFailedParams struct {
	Model  string
	Reason string
}

// proxyAllFailedThrottle dedupes proxy all-failed alerts per model using the
// same signature-level cooldown mechanism as notify.GlobalThrottle. Without
// it, a permanently dead upstream would fire an event + notification on
// every single request (alert storm).
var proxyAllFailedThrottle = notifypkg.NewNotificationThrottle()

// proxyAllFailedCooldownFloorMs floors the dedup window even when
// NOTIFY_COOLDOWN_SEC=0: one event per request on a dead upstream is never
// acceptable, so the throttle always applies.
const proxyAllFailedCooldownFloorMs = int64(config.DefaultNotifyCooldownSec) * 1000

// proxyAllFailedModelDisplayLimit bounds how much of the client-supplied
// model name is rendered into events, notifications and logs. The throttle
// signature is a hash, so an attacker cannot grow the throttle map with
// long keys or read them back out of it.
const proxyAllFailedModelDisplayLimit = 128

var lastProxyAllFailedPruneMs atomic.Int64

func proxyAllFailedSignature(model string) string {
	sum := sha256.Sum256([]byte(model))
	return "proxy_all_failed:" + hex.EncodeToString(sum[:])
}

func truncateModelForDisplay(model string) string {
	if len(model) <= proxyAllFailedModelDisplayLimit {
		return model
	}
	keep := proxyAllFailedModelDisplayLimit
	for keep > 0 && !utf8.RuneStart(model[keep]) {
		keep--
	}
	return model[:keep] + "…[truncated]"
}

// maybePruneProxyAllFailedThrottle drops entries that are far past their
// cooldown. Production never used to prune this map, so every distinct model
// name a client sent stayed resident forever.
func maybePruneProxyAllFailedThrottle(nowMs int64, cooldownMs int64) {
	stale := cooldownMs * 2
	if stale < 10*60*1000 {
		stale = 10 * 60 * 1000
	}
	last := lastProxyAllFailedPruneMs.Load()
	if nowMs-last < 10*60*1000 {
		return
	}
	if lastProxyAllFailedPruneMs.CompareAndSwap(last, nowMs) {
		proxyAllFailedThrottle.PruneNotificationThrottleState(nowMs, stale)
	}
}

// ReportProxyAllFailed reports a proxy all-failed event.
// Mirrors TS reportProxyAllFailed(). Deduped per model: at most one event +
// notification per cooldown window (cfg.NotifyCooldownSec, floored at
// proxyAllFailedCooldownFloorMs) so a dead upstream cannot spam operators on
// every request.
func ReportProxyAllFailed(cfg *config.RuntimeSettings, db *store.DB, params ProxyAllFailedParams) {
	if db == nil || params.Model == "" {
		return
	}

	cooldownMs := int64(proxyAllFailedCooldownFloorMs)
	if cfg != nil && cfg.NotifyCooldownSec > 0 {
		cooldownMs = int64(cfg.NotifyCooldownSec) * 1000
	}
	nowMs := time.Now().UnixMilli()
	maybePruneProxyAllFailedThrottle(nowMs, cooldownMs)

	displayModel := truncateModelForDisplay(params.Model)
	signature := proxyAllFailedSignature(params.Model)
	if !proxyAllFailedThrottle.EvaluateNotificationThrottle(signature, nowMs, cooldownMs).ShouldSend {
		slog.Debug("proxy all-failed alert throttled", "model", displayModel)
		return
	}

	createdAt := service.FormatUtcSqlDateTime(time.Now())

	message := enrichAlertMessage(db,
		fmt.Sprintf("model=%s, reason=%s", displayModel, params.Reason),
		alertEnrichmentScope{model: params.Model})

	service.CreateEvent(db, "proxy", "All proxies failed",
		message, "error", 0, "route")

	notifypkg.SendNotification(cfg, "All proxies failed", message,
		string(notifypkg.LevelError), &notifypkg.SendNotificationOptions{TaskTag: "proxy_all_failed"})

	_ = createdAt // already used above
}

func orID(username *string, id int64) string {
	if username != nil && *username != "" {
		return *username
	}
	return fmt.Sprintf("ID:%d", id)
}
