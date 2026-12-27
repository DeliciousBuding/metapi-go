package checkin

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"time"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/platform"
	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/store"
)

type AccountOverview struct {
	DayStatus
	SiteOrigin      string            `json:"siteOrigin,omitempty"`
	AccountID       int64             `json:"accountId"`
	Username        string            `json:"username"`
	Site            string            `json:"site"`
	Protocol        string            `json:"protocol"`
	Credential      string            `json:"credential"`
	DayTimeZone     string            `json:"dayTimeZone"`
	LastFailureCode FailureReasonCode `json:"lastFailureCode,omitempty"`
	NextRetry       int64             `json:"nextRetry"`
	NextRun         int64             `json:"nextRun"`
	Missed          []string          `json:"missed"`
	CanRetry        bool              `json:"canRetry"`
	CanReconcile    bool              `json:"canReconcile"`
}

type Overview struct {
	Items       []AccountOverview `json:"items"`
	Automatic   bool              `json:"automatic"`
	MaxAttempts int               `json:"maxAttempts"`
}

// Overview is local-only. Refreshing the page must not issue a request to
// every configured site or disclose a saved credential.
func Accounts(ctx context.Context, db *store.DB, now time.Time) (Overview, error) {
	var rows []struct {
		Account    store.Account      `db:"a"`
		Site       store.Site         `db:"s"`
		State      store.CheckinState `db:"r"`
		LastReason *string            `db:"last_reason"`
	}
	err := db.SelectContext(ctx, &rows, `SELECT a.id AS "a.id",a.site_id AS "a.site_id",a.username AS "a.username",
 a.access_token AS "a.access_token",a.api_token AS "a.api_token",a.extra_config AS "a.extra_config",
 a.checkin_enabled AS "a.checkin_enabled",a.status AS "a.status",a.created_at AS "a.created_at",
 a.last_checkin_at AS "a.last_checkin_at",s.name AS "s.name",s.platform AS "s.platform",s.url AS "s.url",s.status AS "s.status",
 a.id AS "r.account_id",COALESCE(r.payload,'') AS "r.payload",COALESCE(r.revision,0) AS "r.revision",
 COALESCE(r.next_retry_at,0) AS "r.next_retry_at",
 (SELECT l.failure_reason FROM checkin_logs l WHERE l.account_id=a.id
  ORDER BY l.created_at DESC, l.id DESC LIMIT 1) AS last_reason
 FROM accounts a JOIN sites s ON s.id=a.site_id
 LEFT JOIN account_checkin_state r ON r.account_id=a.id ORDER BY s.name,a.id`)
	if err != nil {
		return Overview{}, err
	}
	rt := config.Runtime()
	overview := Overview{Items: make([]AccountOverview, 0, len(rows)), Automatic: !rt.CheckinDisabled, MaxAttempts: maxAttempts}
	for i := range rows {
		r := &rows[i]
		s, err := decodeState(r.State, &r.Site, &r.Account, now)
		if err != nil {
			return Overview{}, err
		}
		item := s.overview(&r.Site, &r.Account, rt, now)
		// Only project the classifier code. Never attach an old binding's
		// diagnostics or a raw log message to a fresh account.
		if r.LastReason != nil && s.LastAttempt > 0 {
			switch item.Status {
			case stateFailed, stateManual, statePending, stateAuth:
				var reason FailureReason
				if err := json.Unmarshal([]byte(*r.LastReason), &reason); err == nil {
					item.LastFailureCode = reason.Code
				}
			}
		}
		overview.Items = append(overview.Items, item)
	}
	return overview, nil
}

func (s *accountState) overview(site *store.Site, a *store.Account, rt *config.RuntimeSettings, now time.Time) AccountOverview {
	local := siteTime(site.Platform, now)
	item := AccountOverview{DayStatus: s.DayStatus, AccountID: a.ID, Site: site.Name, Protocol: protocol(site, a), Credential: string(service.ResolveStoredCredentialMode(a))}
	item.DayTimeZone = "UTC"
	if _, offset := local.Zone(); offset != 0 {
		item.DayTimeZone = local.Format("UTC-07:00")
	}
	if a.Username != nil {
		item.Username = *a.Username
	}
	if item.Protocol == "new-api" && platform.NewAPIDashboardPAT(site.Platform, a.AccessToken) != "" {
		item.Credential = "pat"
	}
	if service.GetAutoReloginConfig(a.ExtraConfig) != nil && item.Protocol != "none" {
		item.Credential = "password"
	}
	if item.Protocol == "new-api" {
		item.Missed = s.missedDays(local, a.CreatedAt)
		item.CanReconcile = !isDisabled(site.Status) && !isDisabled(a.Status) && s.RunningUntil <= now.Unix()
	}
	switch {
	case item.Protocol == "none":
		item.Status = stateUnsupported
	case !a.CheckinEnabled || isDisabled(site.Status) || isDisabled(a.Status):
		item.Status = stateDisabled
	case strings.EqualFold(a.Status, "expired"):
		item.Status = stateAuth
	case s.RunningUntil > now.Unix():
		item.Status = stateRunning
	case s.row.Revision == 0 && a.LastCheckinAt != nil:
		if at, err := time.Parse(time.RFC3339, *a.LastCheckinAt); err == nil && siteTime(site.Platform, at).Format(time.DateOnly) == s.Day {
			item.Status = stateConfirmed
		}
	}
	if item.Status == stateManual {
		// Give the operator a landing page, never a credential-bearing endpoint.
		if u, err := url.Parse(site.URL); err == nil && u.User == nil && u.Hostname() != "" && (u.Scheme == "https" || u.Scheme == "http") {
			item.SiteOrigin = u.Scheme + "://" + u.Host
		}
	}
	item.CanRetry = item.Status == stateFailed && a.Status == "active"
	if rt.CheckinDisabled || a.Status != "active" || !a.CheckinEnabled || item.Status == stateDisabled || item.Status == stateAuth || item.Status == stateRunning || item.Protocol == "none" {
		return item
	}
	if s.row.NextRetryAt > 0 {
		item.NextRetry = s.row.NextRetryAt
		item.NextRun = item.NextRetry
		return item
	}
	// A blocked or exhausted daily budget may resume only on the next site day.
	start := now
	if !s.canStart(rt.CheckinScheduleMode, now) {
		start = time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, local.Location()).Add(-time.Second)
	}
	if rt.CheckinScheduleMode == "interval" {
		last := s.LastAttempt
		if a.LastCheckinAt != nil {
			if at, err := time.Parse(time.RFC3339, *a.LastCheckinAt); err == nil {
				last = max(last, at.Unix())
			}
		}
		item.NextRun = max(start.Unix()+1, last+int64(config.ClampInt(rt.CheckinIntervalHours, 1, 24))*3600)
	} else if schedule, err := config.ParseSchedule(rt.CheckinCron); err == nil {
		if at := schedule.Next(start.In(time.Local)); !at.IsZero() {
			item.NextRun = at.Unix()
		}
	}
	return item
}

// A missing day is meaningful only inside a returned monthly history,
// after the account was added and before the current site day.
func (s *accountState) missedDays(today time.Time, created string) []string {
	start, err := time.Parse(time.RFC3339, created)
	if err != nil {
		start, err = time.ParseInLocation(time.DateTime, created, time.UTC)
	}
	if err != nil || len(s.CoveredBefore) == 0 {
		return nil
	}
	first := start.In(today.Location()).Format(time.DateOnly)
	first = max(first, time.Date(today.Year(), today.Month()-2, 1, 0, 0, 0, 0, today.Location()).Format(time.DateOnly))
	visited := make(map[string]bool, len(s.Records))
	for _, r := range s.Records {
		visited[r.Date] = true
	}
	missed := []string{}
	for date := today.AddDate(0, 0, -1); ; date = date.AddDate(0, 0, -1) {
		day := date.Format(time.DateOnly)
		if day < first {
			break
		}
		if day < s.CoveredBefore[day[:7]] && !visited[day] {
			missed = append(missed, day)
		}
	}
	return missed
}

func RetryFailures(ctx context.Context, cfg *config.Config, db *store.DB) ([]CheckinAllResult, error) {
	overview, err := Accounts(ctx, db, time.Now())
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, a := range overview.Items {
		if a.CanRetry {
			ids = append(ids, a.AccountID)
		}
	}
	// An empty scope means ALL to CheckinAllContext.
	if len(ids) == 0 {
		return []CheckinAllResult{}, nil
	}
	return CheckinAllContext(ctx, cfg, db, ids, "failed"), nil
}
