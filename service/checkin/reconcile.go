package checkin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/platform"
	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/store"
)

type statusReader interface {
	ReadCheckinStatus(context.Context, string, string, *int, *platform.ProxyConfig) (*platform.CheckinStats, error)
}

func protocol(site *store.Site, acct *store.Account) string {
	if !service.BuildCapabilitiesForAccount(acct).CanCheckin {
		return "none"
	}
	return platform.CheckinProtocol(site.Platform, acct.AccessToken)
}

// InspectBinding is a bounded read after account setup. Verification of a
// session is independent of wallet permissions, so a read failure is reported
// without rolling back the new account. No write probe is ever sent.
func InspectBinding(ctx context.Context, cfg *config.Config, db *store.DB, site *store.Site, a *store.Account) string {
	switch protocol(site, a) {
	case "none":
		return stateUnsupported
	case "legacy":
		return "legacy"
	}
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	status, err := Reconcile(probeCtx, cfg, db, a.ID)
	if err != nil {
		slog.Warn("check-in capability read failed", "accountID", a.ID, "status", status)
	}
	return status
}

func Reconcile(ctx context.Context, cfg *config.Config, db *store.DB, id int64) (string, error) {
	if !tryAcquireCheckinLease(id) {
		return stateRunning, errors.New("check-in already in progress")
	}
	defer releaseCheckinLease(id)
	aws, err := service.GetAccountWithSiteByID(db, id)
	if err != nil {
		return stateUnknown, err
	}
	if IsSiteDisabled(aws.Site.Status) || isAccountDisabled(aws.Account.Status) {
		return stateDisabled, errors.New("account or site disabled")
	}
	if protocol(&aws.Site, &aws.Account) != "new-api" {
		return stateUnsupported, errors.New("no status endpoint")
	}
	s, err := loadState(ctx, db, aws, time.Now())
	if err != nil {
		return stateUnknown, err
	}
	if s.RunningUntil > time.Now().Unix() {
		return stateRunning, errors.New("check-in already in progress")
	}
	ctx, cancel := checkinContext(ctx)
	defer cancel()
	out, err := s.reconcile(ctx, cfg, db, aws, false)
	if out.Recovered && err == nil {
		sendCheckinRoundNotification(cfg, []CheckinAllResult{accountResult(aws, out)})
	}
	return s.Status, err
}

func accountResult(aws *service.AccountWithSite, out CheckinResult) CheckinAllResult {
	name := ""
	if aws.Account.Username != nil {
		name = *aws.Account.Username
	}
	return CheckinAllResult{AccountID: aws.Account.ID, Username: name, Site: aws.Site.Name, Result: out}
}

// Read-back after an ambiguous POST never calls Checkin or Login. A false
// flag keeps the submission pending until an operator explicitly acts.
func (s *accountState) reconcile(ctx context.Context, cfg *config.Config, db *store.DB, aws *service.AccountWithSite, retry bool) (CheckinResult, error) {
	a, site := &aws.Account, &aws.Site
	reader, ok := platform.GetAdapter(site.Platform).(statusReader)
	if !ok {
		return CheckinResult{Status: CheckinFailed}, errors.New("missing check-in status reader")
	}
	stats, readErr := reader.ReadCheckinStatus(ctx, site.URL, a.AccessToken, platformUserIDPtr(service.ResolvePlatformUserID(a.ExtraConfig, a.Username)), service.BuildPlatformProxyConfig(cfg, a, site))
	now := siteTime(site.Platform, time.Now())
	pending := s.Status == statePending
	out := CheckinResult{Status: CheckinFailed}
	s.RunningUntil = 0
	if readErr != nil {
		out.Message = readErr.Error()
		switch {
		case platform.IsUnsupportedCheckinMessage(out.Message):
			s.Status = stateUnsupported
			s.row.NextRetryAt = 0
		case isAuthFailure(out.Message):
			s.Status = stateAuth
			s.ReadAccess = "denied"
			s.row.NextRetryAt = 0
		case pending:
			s.retryLater(now)
		default:
			s.ReadAccess = "unknown"
		}
	} else {
		s.observe(stats, now)
		switch {
		case stats.CheckedToday:
			s.Status = stateConfirmed
			s.row.NextRetryAt = 0
			out = CheckinResult{Status: CheckinSuccess, Success: true, Message: "already checked in today"}
			s.transition(&out)
		case pending:
			s.retryLater(now)
			out.Message = platform.CheckinUnconfirmed
		case s.Status == stateFailed || s.Status == stateManual || s.WriteAccess == "denied":
			// A GET cannot demonstrate that the failed write is fixed.
		default:
			s.Status = stateDue
		}
	}
	if retry && !out.Success {
		s.transition(&out)
	}
	// Persist the observation and recovery together. Never assign the upstream
	// reward again when a missing response is later confirmed by a read.
	if out.Recovered || (pending && out.Success) {
		err := s.persistRecovery(ctx, db, now)
		if err != nil {
			return stateError(err), err
		}
	} else if err := s.save(ctx, db); err != nil {
		return stateError(err), err
	}
	return out, readErr
}

func stateError(err error) CheckinResult {
	slog.Error("check-in state failure", "error", err)
	return CheckinResult{Status: CheckinFailed, Message: "could not persist or read check-in state"}
}

func (s *accountState) persistRecovery(ctx context.Context, db *store.DB, now time.Time) error {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	current, err := service.GetAccountWithSiteByIDForUpdate(tx, s.row.AccountID)
	if err != nil {
		return err
	}
	if binding(&current.Site, &current.Account) != s.Binding || isAccountDisabled(current.Account.Status) || IsSiteDisabled(current.Site.Status) {
		return store.ErrCheckinChanged
	}
	if err := service.SetAccountRuntimeHealth(tx, s.row.AccountID, service.RuntimeHealthEntry{State: service.HealthHealthy, Source: service.HealthSourceCheckin, Reason: "already checked in today"}); err != nil {
		return err
	}
	if err := s.save(ctx, tx); err != nil {
		return err
	}
	stamp := now.UTC().Format(time.RFC3339)
	if _, err := tx.ExecContext(ctx, "UPDATE accounts SET last_checkin_at=? WHERE id=?", stamp, s.row.AccountID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO checkin_logs(account_id,status,message,reward,created_at) VALUES(?,'success','already checked in today (verified by status)','',?)`, s.row.AccountID, stamp); err != nil {
		return fmt.Errorf("write recovery log: %w", err)
	}
	return tx.Commit()
}
