package checkin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/platform"
	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/service/alert"
	"github.com/deliciousbuding/metapi-go/store"
)

// CheckinExecutionStatus is the status of a checkin execution.
type CheckinExecutionStatus string

const (
	CheckinSuccess CheckinExecutionStatus = "success"
	CheckinFailed  CheckinExecutionStatus = "failed"
	CheckinSkipped CheckinExecutionStatus = "skipped"
)

// CheckinOptions configures checkin behavior.
type CheckinOptions struct {
	SkipEvent bool
	// A batch reports changes once at the end of the round.
	SkipNotification bool
	ScheduleMode     string
}

// CheckinResult is the result of a single account checkin.
type CheckinResult struct {
	Success   bool
	Status    CheckinExecutionStatus
	Skipped   bool
	Reason    string
	Message   string
	Reward    string
	Recovered bool `json:"-"`
	Repeated  bool `json:"-"`
}

// The attempt, session renewal and verification share one deadline.
var checkinTimeout = 30 * time.Second

// Local admission avoids competing with a manual trigger in this process.
var checkinInProgress sync.Map // accountID int64 -> struct{}

func tryAcquireCheckinLease(accountID int64) bool {
	_, loaded := checkinInProgress.LoadOrStore(accountID, struct{}{})
	return !loaded
}

func releaseCheckinLease(accountID int64) {
	checkinInProgress.Delete(accountID)
}

func checkinContext(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, checkinTimeout)
}

// CheckinAccount performs a checkin for a single account.
// Mirrors TS checkinAccount().
func CheckinAccount(cfg *config.Config, db *store.DB, accountID int64, options *CheckinOptions) CheckinResult {
	return CheckinAccountContext(context.Background(), cfg, db, accountID, options)
}

// CheckinAccountContext bounds the initial attempt, login and retry by the same
// deadline. Losing the scheduler lease also stops in-flight upstream requests.
func CheckinAccountContext(parent context.Context, cfg *config.Config, db *store.DB, accountID int64, options *CheckinOptions) CheckinResult {
	if options == nil {
		options = &CheckinOptions{}
	}

	if !tryAcquireCheckinLease(accountID) {
		return CheckinResult{
			Success: true, Status: CheckinSkipped, Skipped: true,
			Reason: "already_in_progress", Message: "checkin already in progress for this account",
		}
	}
	defer releaseCheckinLease(accountID)

	aws, err := service.GetAccountWithSiteByID(db, accountID)
	if err != nil {
		return CheckinResult{Success: false, Message: "account not found", Status: CheckinFailed}
	}

	if skipped := skipIneligibleAccount(db, aws, options); skipped != nil {
		return *skipped
	}

	account := &aws.Account
	site := &aws.Site
	adp := platform.GetAdapter(site.Platform)
	if adp == nil {
		return CheckinResult{
			Success: false, Status: CheckinFailed,
			Message: fmt.Sprintf("unsupported platform: %s", site.Platform),
		}
	}

	now := siteTime(site.Platform, time.Now())
	current, err := loadState(parent, db, aws, now)
	if err != nil {
		return stateError(err)
	}
	mode := options.ScheduleMode
	// A manual batch may come from a page loaded before the first POST.
	// Only the read-only reconciliation and retry paths may revisit a pending claim.
	if current.Status == statePending && (mode == "manual" || mode == "") {
		return CheckinResult{
			Success: true, Status: CheckinSkipped, Skipped: true,
			Reason: "checkin_unconfirmed", Message: "previous check-in pending verification",
		}
	}
	if !current.canStart(mode, now) {
		if mode == "retry" && current.row.NextRetryAt == 0 && current.RunningUntil <= now.Unix() {
			if err := current.save(parent, db); err != nil {
				return stateError(err)
			}
		}
		return CheckinResult{Success: true, Status: CheckinSkipped, Skipped: true, Reason: "not_due", Message: "check-in is not due"}
	}
	previous := *current
	standard := protocol(site, account) == "new-api"
	verifyOnly := mode == "retry" && current.Status == statePending
	current.begin(now, standard)
	if err := current.save(parent, db); err != nil {
		if errors.Is(err, store.ErrCheckinChanged) {
			return CheckinResult{Success: true, Status: CheckinSkipped, Skipped: true, Reason: "already_in_progress", Message: "concurrent check-in"}
		}
		return stateError(err)
	}
	ctx, cancel := checkinContext(parent)
	defer cancel()

	if verifyOnly {
		out, err := current.reconcile(ctx, cfg, db, aws, true)
		if err != nil && out.Message == "" {
			return stateError(err)
		}
		return out
	}
	platformUserID := service.ResolvePlatformUserID(account.ExtraConfig, account.Username)
	proxyConfig := service.BuildPlatformProxyConfig(cfg, account, site)
	attempt := func() *platform.CheckinResult {
		result, err := adp.Checkin(ctx, site.URL, account.AccessToken, platformUserIDPtr(platformUserID), proxyConfig)
		if err != nil {
			return &platform.CheckinResult{Message: err.Error()}
		}
		return result
	}
	result := attempt()

	// Never replay an ambiguous wallet submission after a login.
	if ctx.Err() == nil && !result.Success && !strings.HasPrefix(result.Message, platform.CheckinUnconfirmed) && shouldAttemptSelfHealLogin(result.Message, adp) {
		slog.Info("[checkin] session expired, attempting re-login", "accountID", account.ID)
		refreshedToken, reloginErr := service.ReloginAccount(ctx, cfg, db, aws)
		if reloginErr != nil {
			slog.Warn("checkin: re-login failed; surfacing original auth error", "accountID", account.ID, "error", reloginErr)
		} else if refreshedToken != "" {
			if account.Status == "expired" {
				account.Status = "active"
			}
			account.AccessToken = refreshedToken
			current.Binding = binding(site, account)
			result = attempt()
		}
	}

	// Only legacy manual calls retry inline. Scheduled retries survive restarts.
	if (mode == "manual" || mode == "") && !standard && ctx.Err() == nil && shouldRetryTransient(result) {
		if waitErr := sleepCtx(ctx, transientRetryBackoff()); waitErr != nil {
			slog.Warn("[checkin] transient-retry backoff interrupted; skipping the retry",
				"accountID", account.ID, "error", waitErr)
			// Keep the upstream message (the failure classifier and checkin_logs
			// read it) and record why the retry never happened.
			result.Message = fmt.Sprintf("%s; transient retry skipped: %v", result.Message, waitErr)
		} else {
			result = attempt()
		}
	}

	if result.InProgress {
		previous.row.Revision = current.row.Revision
		if err := previous.save(parent, db); err != nil {
			return stateError(err)
		}
		return CheckinResult{Success: true, Status: CheckinSkipped, Skipped: true, Reason: "already_in_progress", Message: result.Message}
	}
	if parent.Err() != nil && !result.Success {
		return CheckinResult{Status: CheckinFailed, Message: parent.Err().Error()}
	}
	out := current.recordResult(parent, ctx, cfg, db, aws, options, result, standard)
	if out.Success && !options.SkipNotification && (out.Recovered || current.Status == stateManual) {
		sendCheckinRoundNotification([]CheckinAllResult{accountResult(aws, out)})
	}
	return out
}

func isDisabled(status string) bool {
	return strings.EqualFold(strings.TrimSpace(status), "disabled")
}

// shouldAttemptAutoRelogin checks if auto-relogin should be attempted for checkin.
func shouldAttemptAutoRelogin(message string) bool {
	if message == "" {
		return false
	}
	if alert.IsTokenExpiredError(0, message) {
		return true
	}
	text := strings.ToLower(message)
	return strings.Contains(text, "new-api-user") || strings.Contains(text, "access token")
}

// platformUserIDPtr converts a resolved int64 platform user id to the
// *int form expected by platform adapter methods (nil when not available).
func platformUserIDPtr(platformUserID int64) *int {
	if platformUserID <= 0 {
		return nil
	}
	value := int(platformUserID)
	return &value
}

func shouldRetryTransient(result *platform.CheckinResult) bool {
	if result == nil || result.Success {
		return false
	}
	return platform.ClassifyUpstreamError(0, result.Message) == platform.ClassTransient
}

// Adapters with a local unsupported response cannot renew a session.
func adapterSupportsLogin(adp platform.PlatformAdapter) bool {
	switch a := adp.(type) {
	case *platform.Sub2ApiAdapter:
		// JWT-only; Login always returns unsupported without a network call.
		return false
	case *platform.StandardAdapter:
		return a.LoginUnsupportedMessage == ""
	case *platform.OpenAiAdapter, *platform.ClaudeAdapter, *platform.GeminiAdapter,
		*platform.GeminiCliAdapter, *platform.AntigravityAdapter,
		*platform.CodexAdapter, *platform.CliProxyApiAdapter:
		// All StandardAdapter-based with Login explicitly unsupported.
		return false
	}
	return true
}

func shouldAttemptSelfHealLogin(message string, adp platform.PlatformAdapter) bool {
	if shouldAttemptAutoRelogin(message) {
		return true
	}
	return platform.ClassifyUpstreamError(0, message) == platform.ClassAuth && adapterSupportsLogin(adp)
}

// transientRetryBackoff returns a ~2-3s backoff used before retrying a transient
// checkin failure (rate-limit / timeout / 5xx / network) in CheckinAccount.
func transientRetryBackoff() time.Duration {
	return 2*time.Second + time.Duration(rand.IntN(1000))*time.Millisecond
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
