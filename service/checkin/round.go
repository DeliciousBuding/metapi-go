package checkin

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/platform"
	notifypkg "github.com/deliciousbuding/metapi-go/service/notify"
	"github.com/deliciousbuding/metapi-go/store"
)

// CheckinAllResult is a result entry for CheckinAll.
type CheckinAllResult struct {
	AccountID int64
	Username  string
	Site      string
	Result    CheckinResult
}

// CheckinAll performs checkin for all eligible accounts.
// Mirrors TS checkinAll(). Per-account failure notifications are suppressed
// here (SkipNotification) and aggregated into ONE round notification sent at
// the end (issue #667): a 50-account failure burst now yields a single
// "Checkin round <id>: N ok, M failed" alert instead of 50 separate ones.
func CheckinAll(cfg *config.Config, db *store.DB, accountIDs []int64, scheduleMode string) []CheckinAllResult {
	return CheckinAllContext(context.Background(), cfg, db, accountIDs, scheduleMode)
}

// CheckinAllContext returns nil on a failed account query and an empty slice
// when the query succeeds with no eligible accounts. Cancellation stops both
// same-site pacing and upstream requests already in flight.
func CheckinAllContext(ctx context.Context, cfg *config.Config, db *store.DB, accountIDs []int64, scheduleMode string) []CheckinAllResult {
	query := `SELECT a.id, a.site_id, a.username, s.name AS site_name
		FROM accounts a INNER JOIN sites s ON a.site_id = s.id
		WHERE a.checkin_enabled = TRUE AND a.status = 'active'
		ORDER BY a.site_id, a.id`
	var rows []struct {
		ID       int64   `db:"id"`
		SiteID   int64   `db:"site_id"`
		Username *string `db:"username"`
		SiteName string  `db:"site_name"`
	}
	if err := db.SelectContext(ctx, &rows, query); err != nil {
		slog.Error("CheckinAll: failed to query accounts", "error", err)
		return nil
	}

	// Filter by accountIDs if provided
	scopedIDs := make(map[int64]bool)
	if len(accountIDs) > 0 {
		for _, id := range accountIDs {
			scopedIDs[id] = true
		}
	}

	// Group by siteId
	grouped := make(map[int64][]int)
	for i, row := range rows {
		if len(scopedIDs) > 0 && !scopedIDs[row.ID] {
			continue
		}
		siteID := row.SiteID
		grouped[siteID] = append(grouped[siteID], i)
	}

	results := make([]CheckinAllResult, 0, len(rows))
	var mu sync.Mutex

	// Different sites: parallel. Same site: serial.
	var wg sync.WaitGroup
	for siteID, indices := range grouped {
		wg.Add(1)
		go func(siteID int64, indices []int) {
			defer wg.Done()
			for i, idx := range indices {
				if i > 0 {
					// Same-site pacing: space consecutive checkins on the same site
					// to avoid tripping upstream rate limits (429). Cross-site
					// parallelism is preserved by the per-site goroutine above.
					// The wait is cancellable so a finished round ctx stops the
					// site here instead of paying the delay plus the next
					// account's upstream call.
					if err := sleepCtx(ctx, sameSitePacingDelay()); err != nil {
						slog.Warn("CheckinAll: round context ended during same-site pacing; stopping this site",
							"siteID", siteID, "accountsLeft", len(indices)-i, "error", err)
						return
					}
				}
				row := rows[idx]
				if ctx.Err() != nil {
					return
				}
				result := CheckinAccountContext(ctx, cfg, db, row.ID, &CheckinOptions{
					SkipEvent:        true,
					SkipNotification: true,
					ScheduleMode:     scheduleMode,
				})

				if ctx.Err() != nil && !result.Success {
					return
				}
				username := ""
				if row.Username != nil {
					username = *row.Username
				}

				mu.Lock()
				results = append(results, CheckinAllResult{
					AccountID: row.ID,
					Username:  username,
					Site:      row.SiteName,
					Result:    result,
				})
				mu.Unlock()
			}
		}(siteID, indices)
	}
	wg.Wait()

	sendCheckinRoundNotification(cfg, results)

	return results
}

// sameSitePacingDelay returns a ~1s delay (with minor jitter) used between
// consecutive same-site checkins in CheckinAll to avoid upstream rate limits
// (issue #668: same-site pacing).
func sameSitePacingDelay() time.Duration {
	return time.Second + time.Duration(rand.IntN(250))*time.Millisecond
}

// notifySend is the notification dispatch function used by round aggregation.
// It defaults to notifypkg.SendNotification; tests swap it to assert call
// counts and message contents without touching real notification channels.
var notifySend = notifypkg.SendNotification

// checkinFailure captures a single failed account within a checkin round, for
// inclusion in the aggregated round notification.
type checkinFailure struct {
	accountID   int64
	accountName string
	site        string
	error       string
}

// checkinRoundResult is the aggregated outcome of one CheckinAll round: the
// round identifier, the collected failures, and the success count. It backs
// the single consolidated notification that replaces N per-account alerts.
type checkinRoundResult struct {
	roundID   string
	failures  []checkinFailure
	successes int
	skipped   int
	recovered []string
}

// accountLabel resolves a display name for a CheckinAllResult, falling back
// to an ID-based label when the username is empty (mirrors orUsername but
// works off the already-resolved string carried by CheckinAllResult).
func accountLabel(username string, id int64) string {
	if strings.TrimSpace(username) != "" {
		return username
	}
	return fmt.Sprintf("ID:%d", id)
}

// firstLine returns the first line of a message, trimmed of surrounding
// whitespace. Keeps the aggregated notification body compact when an adapter
// returns a multi-line error blob.
func firstLine(message string) string {
	if idx := strings.IndexByte(message, '\n'); idx >= 0 {
		return strings.TrimSpace(message[:idx])
	}
	return strings.TrimSpace(message)
}

// Notify on a new failure, a request for manual verification or a recovery.
// Include still-failing accounts for context, but suppress unchanged rounds.
func buildCheckinRoundResult(results []CheckinAllResult) *checkinRoundResult {
	var failures []checkinFailure
	successes, skipped := 0, 0
	var recovered []string
	changed := false
	for _, r := range results {
		if r.Result.Recovered {
			recovered = append(recovered, accountLabel(r.Username, r.AccountID)+" @ "+r.Site)
		}
		if r.Result.Status == CheckinSkipped && !platform.IsManualVerificationRequiredMessage(r.Result.Message) {
			skipped++
			continue
		}
		switch r.Result.Status {
		case CheckinFailed, CheckinSkipped:
			if !r.Result.Repeated {
				changed = true
			}
			failures = append(failures, checkinFailure{
				accountID:   r.AccountID,
				accountName: accountLabel(r.Username, r.AccountID),
				site:        r.Site,
				error:       firstLine(r.Result.Message),
			})
		case CheckinSuccess:
			successes++
		}
	}
	if !changed && len(recovered) == 0 {
		return nil
	}
	// Deterministic ordering across goroutine scheduling order so the
	// notification body is stable and diffable.
	sort.SliceStable(failures, func(i, j int) bool {
		if failures[i].accountName != failures[j].accountName {
			return failures[i].accountName < failures[j].accountName
		}
		return failures[i].accountID < failures[j].accountID
	})
	return &checkinRoundResult{
		roundID:   time.Now().UTC().Format("2006-01-02T15:04:05Z"),
		successes: successes,
		skipped:   skipped, recovered: recovered,
		failures: failures,
	}
}

// maxFailuresPerNotification caps how many failure lines are rendered in the
// body so a 50-account outage stays a readable summary, not a wall of text.
const maxFailuresPerNotification = 25

// notificationTitle renders the round notification title:
// "Checkin round <id>: <ok> ok, <failed> failed".
func (rr *checkinRoundResult) notificationTitle() string {
	title := fmt.Sprintf("Checkin round %s: %d ok, %d failed", rr.roundID, rr.successes, len(rr.failures))
	if rr.skipped > 0 {
		title += fmt.Sprintf(", %d skipped", rr.skipped)
	}
	if len(rr.recovered) > 0 {
		title += fmt.Sprintf(", %d recovered", len(rr.recovered))
	}
	return title
}

// notificationBody renders one "account @ site: error" line per failure,
// truncated to maxFailuresPerNotification entries with a tail count.
func (rr *checkinRoundResult) notificationBody() string {
	var builder strings.Builder
	for i, f := range rr.failures {
		if i > 0 {
			builder.WriteString("\n")
		}
		if i >= maxFailuresPerNotification {
			fmt.Fprintf(&builder, "…and %d more", len(rr.failures)-maxFailuresPerNotification)
			break
		}
		fmt.Fprintf(&builder, "%s @ %s: %s", f.accountName, f.site, f.error)
	}
	if len(rr.recovered) > 0 {
		sort.Strings(rr.recovered)
		if builder.Len() > 0 {
			builder.WriteString("\n")
		}
		builder.WriteString("Recovered: " + strings.Join(rr.recovered[:min(len(rr.recovered), maxFailuresPerNotification)], ", "))
	}
	return builder.String()
}

// Each round produces at most one notification, including mixed recoveries.
func sendCheckinRoundNotification(cfg *config.Config, results []CheckinAllResult) {
	round := buildCheckinRoundResult(results)
	if round == nil {
		return
	}
	level := "error"
	if len(round.failures) == 0 {
		level = "info"
	}
	if _, err := notifySend(config.RuntimeSafe(), round.notificationTitle(), round.notificationBody(), level, nil); err != nil {
		slog.Warn("check-in notification failed", "round", round.roundID)
	}
}
