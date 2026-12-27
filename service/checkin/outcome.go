package checkin

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/platform"
	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/service/alert"
	"github.com/deliciousbuding/metapi-go/service/balance"
	"github.com/deliciousbuding/metapi-go/service/events"
	notifypkg "github.com/deliciousbuding/metapi-go/service/notify"
	"github.com/deliciousbuding/metapi-go/store"
)

func skipIneligibleAccount(db *store.DB, aws *service.AccountWithSite, options *CheckinOptions) *CheckinResult {
	var reason, message, eventWarning string
	disabled := false
	switch {
	case isDisabled(aws.Account.Status):
		reason, message = "account_disabled", "account disabled"
		eventWarning = "CheckinAccount: failed to persist disabled-account skipped event"
		disabled = true
	case isDisabled(aws.Site.Status):
		reason, message = "site_disabled", "site disabled"
		eventWarning = "CheckinAccount: failed to persist skipped event"
		disabled = true
	case !service.BuildCapabilitiesForAccount(&aws.Account).CanCheckin:
		reason, message = "checkin_not_supported", "account credential mode does not support checkin"
		eventWarning = "CheckinAccount: failed to persist proxy-only skipped event"
	default:
		return nil
	}

	accountID := aws.Account.ID
	createdAt := time.Now().UTC().Format(time.RFC3339)
	if disabled {
		if err := service.SetAccountRuntimeHealth(db, accountID, service.RuntimeHealthEntry{
			State: service.HealthDisabled, Reason: message, Source: service.HealthSourceCheckin,
		}); err != nil {
			return &CheckinResult{Status: CheckinFailed, Message: "failed to persist runtime health: " + err.Error()}
		}
	}
	if _, err := db.Exec("INSERT INTO checkin_logs (account_id, status, message, failure_reason, created_at) VALUES (?, ?, ?, ?, ?)",
		accountID, "skipped", message, classifyAndMarshalFailureReason(message, CheckinSkipped), createdAt); err != nil {
		return &CheckinResult{Status: CheckinFailed, Message: "failed to persist checkin log: " + err.Error()}
	}
	if !options.SkipEvent {
		if err := events.WriteEvent(db, events.Ref{Key: "checkinSkipped", Params: map[string]any{
			"account": orUsername(aws.Account.Username, accountID), "site": aws.Site.Name, "reason": message,
		}}, events.Options{Level: "info", RelatedID: accountID, RelatedType: "account"}); err != nil {
			slog.Warn(eventWarning, "accountID", accountID, "error", err)
		}
	}
	return &CheckinResult{Success: true, Status: CheckinSkipped, Skipped: true, Reason: reason, Message: message}
}

func normalizeResult(result *platform.CheckinResult) (CheckinResult, service.RuntimeHealthEntry) {
	out := CheckinResult{Status: CheckinSuccess, Message: result.Message, Reward: result.Reward}
	health := service.RuntimeHealthEntry{State: service.HealthHealthy, Source: service.HealthSourceCheckin, Reason: result.Message}
	switch {
	case platform.IsUnsupportedCheckinMessage(result.Message):
		out.Status = CheckinSkipped
		health.State, health.Reason = service.HealthDegraded, "site does not support check-in endpoint"
	case platform.IsManualVerificationRequiredMessage(result.Message):
		out.Status = CheckinSkipped
		out.Message = "the site requires Turnstile verification; manual check-in is needed"
		health.State, health.Reason = service.HealthDegraded, out.Message
	case platform.IsAlreadyCheckedInMessage(result.Message):
		health.Reason = "already checked in today"
	case !result.Success:
		out.Status = CheckinFailed
		health.State = service.HealthUnhealthy
	case health.Reason == "":
		health.Reason = "check-in succeeded"
	}
	out.Success = out.Status != CheckinFailed
	out.Skipped = out.Status == CheckinSkipped
	return out, health
}

// Commit the log, health and daily state together. Balance and notification
// requests run after releasing the account lock.
func (s *accountState) recordResult(parent, ctx context.Context, cfg *config.Config, db *store.DB, aws *service.AccountWithSite, opts *CheckinOptions, result *platform.CheckinResult, standard bool) CheckinResult {
	out, health := normalizeResult(result)
	account, site := &aws.Account, &aws.Site
	already := platform.IsAlreadyCheckedInMessage(result.Message)
	now := siteTime(site.Platform, time.Now())
	s.finish(&out, result, now, standard)
	var expired *alert.AccountAlert
	if !out.Success && alert.ShouldMarkAccountExpired(0, out.Message) {
		expired = alert.PrepareTokenExpired(db, alert.TokenExpiredParams{
			AccountID: account.ID, Username: account.Username, SiteName: &site.Name, Detail: out.Message,
		})
	}
	var logID int64
	err := service.WithAccountTarget(parent, db, aws, func(tx *store.Tx, current *service.AccountWithSite) error {
		if err := s.save(parent, tx); err != nil {
			return err
		}
		stamp := now.UTC().Format(time.RFC3339)
		if out.Status == CheckinSuccess {
			if !already || opts.ScheduleMode != "interval" {
				if _, err := tx.Exec("UPDATE accounts SET last_checkin_at=? WHERE id=?", stamp, account.ID); err != nil {
					return err
				}
			}
			if err := updateCheckedAccount(tx, &current.Account); err != nil {
				return err
			}
		}
		if expired != nil {
			if err := expired.MarkExpired(tx); err != nil {
				return err
			}
		} else if err := service.SetAccountRuntimeHealth(tx, account.ID, health); err != nil {
			return err
		}
		return tx.Get(&logID, "INSERT INTO checkin_logs (account_id, status, message, reward, failure_reason, created_at) VALUES (?, ?, ?, ?, ?, ?) RETURNING id",
			account.ID, string(out.Status), out.Message, out.Reward, classifyAndMarshalFailureReason(out.Message, out.Status), stamp)
	})
	if err != nil {
		return stateError(err)
	}
	if out.Status == CheckinSuccess {
		bal, err := balance.RefreshBalanceContext(ctx, cfg, db, account.ID)
		if err == nil && bal != nil && bal.BalanceInfo != nil && !already && result.Stats == nil && strings.TrimSpace(out.Reward) == "" {
			out.Reward = recordBalanceDelta(parent, db, aws, logID, bal.BalanceInfo.Balance)
		}
	}

	isCloudflare := alert.IsCloudflareChallenge(out.Message)
	if !opts.SkipEvent {
		writeCheckinEvent(db, aws, out, isCloudflare)
	}
	if expired != nil {
		send, err := expired.RecordEvent(db)
		if err != nil {
			slog.Warn("could not record token expiration", "accountID", account.ID, "error", err)
		}
		if send && !opts.SkipNotification {
			expired.Send(config.RuntimeSafe())
		}
	}
	if !out.Success && !opts.SkipNotification {
		message := fmt.Sprintf("%s @ %s: %s", orUsername(account.Username, account.ID), site.Name, out.Message)
		if isCloudflare {
			notifypkg.SendNotification(config.RuntimeSafe(), "Cloudflare challenge", message, string(notifypkg.LevelWarning), nil)
		}
		notifypkg.SendNotification(config.RuntimeSafe(), "checkin failed", message, string(notifypkg.LevelError), nil)
	}
	return out
}

// Only legacy sites without a native award need a balance comparison.
// A default zero is not a measured baseline. Recheck identity after refresh.
func recordBalanceDelta(ctx context.Context, db *store.DB, aws *service.AccountWithSite, logID int64, balanceAfter float64) string {
	a := &aws.Account
	if a.Balance == nil || a.LastBalanceRefresh == nil || strings.TrimSpace(*a.LastBalanceRefresh) == "" {
		return ""
	}
	delta := InferRewardFromBalanceDelta(*a.Balance, balanceAfter)
	if delta <= 0 {
		return ""
	}
	reward := strconv.FormatFloat(delta, 'f', -1, 64)
	err := service.WithAccountTarget(ctx, db, aws, func(tx *store.Tx, _ *service.AccountWithSite) error {
		_, err := tx.Exec("UPDATE checkin_logs SET reward=? WHERE id=? AND account_id=?", reward, logID, a.ID)
		return err
	})
	if err != nil {
		slog.Warn("check-in reward unavailable", "accountID", a.ID, "error", err)
		return ""
	}
	return reward
}

func updateCheckedAccount(tx *store.Tx, a *store.Account) error {
	updates := map[string]any{}
	if a.Status == "expired" {
		updates["status"] = "active"
	}
	if _, stored := service.GetPlatformUserIdFromExtraConfig(a.ExtraConfig); !stored {
		if id := service.GuessPlatformUserIdFromUsername(a.Username); id != 0 {
			updates["extraConfig"] = service.MergeExtraConfig(a.ExtraConfig, map[string]any{"platformUserId": float64(id)})
		}
	}
	return service.UpdateAccountFieldsTx(tx, a.ID, updates)
}

func writeCheckinEvent(db *store.DB, aws *service.AccountWithSite, outcome CheckinResult, isCloudflare bool) {
	accountID := aws.Account.ID
	eventRef := events.Ref{Key: "checkinSuccess"}
	eventLevel := "info"
	if !outcome.Success {
		if isCloudflare {
			eventRef.Key = "checkinFailedCloudflare"
		} else {
			eventRef.Key = "checkinFailed"
		}
		eventLevel = "error"
	} else if outcome.Status == CheckinSkipped {
		eventRef.Key = "checkinSkipped"
	}
	params := map[string]any{
		"account": orUsername(aws.Account.Username, accountID),
		"site":    aws.Site.Name,
	}
	if eventRef.Key == "checkinSuccess" {
		params["reward"] = outcome.Reward
	} else {
		params["reason"] = outcome.Message
	}
	eventRef.Params = params
	if err := events.WriteEvent(db, eventRef, events.Options{Level: eventLevel, RelatedID: accountID, RelatedType: "account"}); err != nil {
		slog.Warn("CheckinAccount: failed to persist event", "accountID", accountID, "error", err)
	}
}

// classifyAndMarshalFailureReason runs the structured failure classifier
// (ClassifyFailureReason) and serializes the result to JSON for the
// failure_reason column. Returns nil for success or on marshal error so the
// column stays NULL (success / unclassified) — forward-compatible with old
// rows and the API's parsed `failureReason` object shape.
func classifyAndMarshalFailureReason(message string, status CheckinExecutionStatus) *string {
	if status == CheckinSuccess {
		return nil
	}
	reason := ClassifyFailureReason(ClassifyFailureInput{
		Message: message,
		Status:  string(status),
	})
	b, err := json.Marshal(reason)
	if err != nil {
		return nil
	}
	s := string(b)
	return &s
}

func orUsername(username *string, id int64) string {
	if username == nil {
		return accountLabel("", id)
	}
	return accountLabel(*username, id)
}
