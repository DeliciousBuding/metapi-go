package checkin

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/deliciousbuding/metapi-go/platform"
	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/store"
)

const (
	stateConfirmed   = "confirmed"
	stateDue         = "due"
	statePending     = "pending"
	stateFailed      = "failed"
	stateAuth        = "auth"
	stateManual      = "manual"
	stateUnsupported = "unsupported"
	stateUnknown     = "unknown"
	stateDisabled    = "disabled"
	stateRunning     = "running"
	maxAttempts      = 3
)

// Only this projection is returned to the browser. A missing upstream field
// is unknown, including both aggregate counters and each month's coverage.
type DayStatus struct {
	Day           string                   `json:"day"`
	Status        string                   `json:"status"`
	Attempts      int                      `json:"attempts"`
	LastAttempt   int64                    `json:"lastAttempt"`
	VerifiedAt    int64                    `json:"verifiedAt"`
	ReadAccess    string                   `json:"readAccess"`
	WriteAccess   string                   `json:"writeAccess"`
	TotalCheckins *int64                   `json:"totalCheckins"`
	TotalQuota    *int64                   `json:"totalQuota"`
	Records       []platform.CheckinRecord `json:"records"`
}

type snapshot struct {
	DayStatus
	CoveredBefore map[string]string `json:"coveredBefore"`
	Binding       string
	Alert         string
	RunningUntil  int64
}
type accountState struct {
	snapshot
	row store.CheckinState
}

func siteTime(name string, t time.Time) time.Time {
	// AnyRouter resets at midnight UTC. Other installations follow the
	// configured server clock. Eligibility always comes from the upstream flag.
	if platform.NormalizePlatformAlias(name) == "anyrouter" {
		return t.UTC()
	}
	return t.In(time.Local)
}

func binding(site *store.Site, a *store.Account) string {
	// Private change detector, never part of the admin projection or backups.
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s\x00%s\x00%d\x00%s", a.SiteID, site.Platform, site.URL, service.ResolvePlatformUserID(a.ExtraConfig, a.Username), a.AccessToken))))
}

func loadState(ctx context.Context, db *store.DB, aws *service.AccountWithSite, now time.Time) (*accountState, error) {
	row, err := store.LoadCheckinState(ctx, db, aws.Account.ID)
	if err != nil {
		return nil, err
	}
	return decodeState(row, &aws.Site, &aws.Account, now)
}

func decodeState(row store.CheckinState, site *store.Site, a *store.Account, now time.Time) (*accountState, error) {
	s := &accountState{row: row}
	if row.Revision > 0 {
		if err := json.Unmarshal([]byte(row.Payload), &s.snapshot); err != nil || s.Binding == "" || s.Status == "" || s.Attempts < 0 {
			return nil, errors.New("invalid persisted check-in state")
		}
		if _, err := time.Parse(time.DateOnly, s.Day); err != nil {
			return nil, errors.New("invalid persisted check-in state")
		}
	}
	fingerprint := binding(site, a)
	if s.Binding != fingerprint {
		s.snapshot = snapshot{Binding: fingerprint, DayStatus: DayStatus{ReadAccess: "unknown", WriteAccess: "unknown"}}
		s.row.NextRetryAt = 0
	}
	day := siteTime(site.Platform, now).Format(time.DateOnly)
	if s.Day != day {
		s.Day = day
		s.Attempts = 0
		s.row.NextRetryAt = 0
		if s.Status != stateAuth {
			s.Status = stateUnknown
		}
	}
	return s, nil
}

func (s *accountState) save(ctx context.Context, db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}) error {
	buf, err := json.Marshal(s.snapshot)
	if err != nil {
		return err
	}
	s.row.Payload = string(buf)
	return store.SaveCheckinState(ctx, db, &s.row)
}

func (s *accountState) observe(stats *platform.CheckinStats, now time.Time) {
	s.ReadAccess = "allowed"
	s.VerifiedAt = now.Unix()
	s.TotalCheckins = stats.TotalCheckins
	s.TotalQuota = stats.TotalQuota
	if stats.Records == nil {
		return
	}
	month := s.Day[:7]
	if len(stats.Records) > 0 {
		month = stats.Records[0].Date[:7]
	}
	// Replace a covered month as a unit. Never fabricate records when a fork
	// omits history. Keep at most three calendar months, including this one.
	first := time.Date(now.Year(), now.Month()-2, 1, 0, 0, 0, 0, now.Location()).Format("2006-01")
	months := map[string]string{month: s.Day}
	for m, through := range s.CoveredBefore {
		if m != month && m >= first && m <= s.Day[:7] {
			months[m] = through
		}
	}
	s.CoveredBefore = months
	records := append([]platform.CheckinRecord{}, stats.Records...)
	for _, r := range s.Records {
		if len(r.Date) == 10 && r.Date[:7] != month && r.Date[:7] >= first && r.Date <= s.Day {
			records = append(records, r)
		}
	}
	s.Records = records
}

func (s *accountState) begin(now time.Time, standard bool) {
	s.Attempts++
	s.LastAttempt = now.Unix()
	s.RunningUntil = now.Add(2 * time.Minute).Unix()
	s.Status = stateFailed
	s.row.NextRetryAt = 0
	// A crash after POST leaves only a status read due.
	if standard {
		s.Status = statePending
		s.retryLater(now)
	}
}

func (s *accountState) retryLater(now time.Time) {
	s.row.NextRetryAt = 0
	if s.Attempts >= maxAttempts || s.Attempts < 1 {
		return
	}
	delay := 15 * time.Minute
	if s.Attempts == 2 {
		delay = time.Hour
	}
	next := now.Add(delay)
	if next.Format(time.DateOnly) == s.Day {
		s.row.NextRetryAt = next.Unix()
	}
}

func (s *accountState) canStart(mode string, now time.Time) bool {
	if s.RunningUntil > now.Unix() {
		return false
	}
	switch mode {
	case "retry":
		return s.row.NextRetryAt > 0 && s.row.NextRetryAt <= now.Unix() && s.Attempts < maxAttempts && (s.Status == stateFailed || s.Status == statePending)
	case "failed":
		return s.Status == stateFailed
	case "interval", "catchup", "cron", "window":
		if s.Status == stateConfirmed && s.VerifiedAt > 0 {
			return false
		}
		if s.Status == stateAuth || s.Status == stateManual || s.Status == statePending || s.Status == stateUnsupported || s.Status == stateFailed {
			return false
		}
		return s.Attempts < maxAttempts
	default:
		return true
	}
}

func (s *accountState) finish(out *CheckinResult, result *platform.CheckinResult, now time.Time, standard bool) {
	s.RunningUntil = 0
	s.row.NextRetryAt = 0
	if result.Stats != nil {
		s.observe(result.Stats, now)
	}
	msg := out.Message
	switch {
	case out.Status == CheckinSuccess:
		s.Status = stateConfirmed
		if result.ConfirmedWrite {
			s.WriteAccess = "allowed"
		}
	case platform.IsManualVerificationRequiredMessage(msg):
		s.Status = stateManual
	case platform.IsUnsupportedCheckinMessage(msg):
		s.Status = stateUnsupported
	case strings.HasPrefix(msg, platform.CheckinUnconfirmed):
		s.Status = statePending
		if standard {
			s.retryLater(now)
		}
	case msg == platform.CheckinWriteDenied:
		s.Status = stateAuth
		s.WriteAccess = "denied"
	case isAuthFailure(msg):
		s.Status = stateAuth
		if standard {
			s.ReadAccess = "denied"
		}
	default:
		s.Status = stateFailed
		if platform.ClassifyUpstreamError(0, msg) == platform.ClassTransient || strings.Contains(msg, "network error") || strings.Contains(msg, "deadline exceeded") {
			s.retryLater(now)
		}
	}
	s.transition(out)
}

func isAuthFailure(msg string) bool {
	return platform.IsAuthRelatedUpstreamError(0, msg) || strings.Contains(msg, "HTTP 401") || strings.Contains(msg, "HTTP 403") || strings.Contains(msg, "platform user ID") || msg == platform.ErrCheckinReadDenied.Error()
}

func (s *accountState) transition(out *CheckinResult) {
	switch s.Status {
	case stateConfirmed:
		out.Recovered = s.Alert != ""
		s.Alert = ""
	case statePending, stateFailed, stateManual, stateAuth:
		out.Repeated = s.Alert == s.Status
		s.Alert = s.Status
	}
}
