package checkin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/platform"
	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/store"
)

func TestCheckinRetryBudgetAndDayBoundary(t *testing.T) {
	day := time.Date(2026, 12, 27, 8, 0, 0, 0, time.UTC)
	s := accountState{snapshot: snapshot{DayStatus: DayStatus{Day: "2026-12-27", Status: stateFailed}}}
	for i, wait := range []time.Duration{15 * time.Minute, time.Hour, 0} {
		s.Attempts = i + 1
		s.retryLater(day)
		if wait == 0 {
			if s.row.NextRetryAt != 0 || s.canStart("retry", day.Add(time.Hour)) {
				t.Fatal("ran beyond daily budget")
			}
			continue
		}
		if s.canStart("retry", day.Add(wait-time.Second)) || !s.canStart("retry", day.Add(wait)) || s.canStart("cron", day.Add(wait)) {
			t.Fatalf("attempt %d has incorrect admission", i+1)
		}
		day = day.Add(wait)
	}
	s.Attempts = 1
	s.retryLater(time.Date(2026, 12, 27, 23, 45, 0, 0, time.UTC))
	if s.row.NextRetryAt != 0 {
		t.Fatal("carried a retry into tomorrow")
	}
	a := store.Account{ID: 1, SiteID: 2, AccessToken: "nap_a"}
	site := store.Site{Platform: "anyrouter"}
	s.Binding = binding(&site, &a)
	s.Status = stateAuth
	buf, _ := json.Marshal(s.snapshot)
	next, err := decodeState(store.CheckinState{Revision: 1, Payload: string(buf)}, &site, &a, day.AddDate(0, 0, 1))
	if err != nil || next.Attempts != 0 || next.canStart("interval", day.AddDate(0, 0, 1)) {
		t.Fatal("auth pause was cleared by midnight")
	}
	a.AccessToken = "nap_replacement"
	changed, err := decodeState(store.CheckinState{Revision: 1, Payload: string(buf)}, &site, &a, day)
	if err != nil || !changed.canStart("cron", day) || changed.Status != stateUnknown {
		t.Fatal("credential replacement inherited previous identity")
	}
}

func TestCheckinMonthlyCoverage(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	s := accountState{snapshot: snapshot{DayStatus: DayStatus{Day: "2026-12-05"}}}
	start := "2026-12-01T09:00:00Z"
	if s.missedDays(now, start) != nil {
		t.Fatal("computed gaps without any records")
	}
	s.observe(&platform.CheckinStats{Records: []platform.CheckinRecord{{Date: "2026-12-01", Quota: 900}, {Date: "2026-12-03", Quota: 0}}}, now)
	if got := strings.Join(s.missedDays(now, start), ","); got != "2026-12-04,2026-12-02" {
		t.Fatal(got)
	}
	if got := strings.Join(s.missedDays(now.AddDate(0, 0, 3), start), ","); got != "2026-12-04,2026-12-02" {
		t.Fatalf("fabricated unobserved days: %s", got)
	}
	s.observe(&platform.CheckinStats{Records: []platform.CheckinRecord{{Date: "2026-12-03", Quota: 1}}}, now)
	if len(s.Records) != 1 || s.Records[0].Quota != 1 {
		t.Fatal("refresh did not replace the covered month")
	}
}

func TestCheckinPersistedRetryAndReconciliation(t *testing.T) {
	config.SetRuntime(&config.RuntimeSettings{CheckinCron: "0 8 * * *", CheckinScheduleMode: "cron"})
	t.Cleanup(func() { config.SetRuntime(nil) })
	for _, dialect := range []string{store.DialectSQLite, store.DialectPostgres} {
		t.Run(dialect, func(t *testing.T) {
			dsn := filepath.Join(t.TempDir(), "checkin.db")
			if dialect == store.DialectPostgres {
				dsn = os.Getenv("PG_TEST_DSN")
				if dsn == "" {
					t.Skip("PG_TEST_DSN not set")
				}
			}
			open := func() *store.DB {
				db, err := store.Open(dialect, dsn, false)
				if err != nil {
					t.Fatal(err)
				}
				if err := store.AutoMigrate(db); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { db.Close() })
				return db
			}
			db := open()
			ctx := t.Context()
			cfg := &config.Config{}
			sent := swapNotifySend(t)
			var profile, reads, posts atomic.Int32
			var confirmed, rebind atomic.Bool
			var siteID, id int64
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "GET /api/user/self":
					profile.Add(1)
					if rebind.Swap(false) {
						if _, err := db.Exec("UPDATE accounts SET access_token='nap_replaced', extra_config=NULL WHERE id=?", id); err != nil {
							t.Error(err)
						}
					}
					fmt.Fprint(w, `{"success":true,"data":{"id":42,"username":"demo","quota":10}}`)
				case "GET /api/user/checkin":
					reads.Add(1)
					fmt.Fprintf(w, `{"success":true,"data":{"stats":{"checked_in_today":%t,"total_checkins":4,"total_quota":21000,"records":[{"checkin_date":%q,"quota_awarded":5000}]}}}`, confirmed.Load(), time.Now().UTC().Format(time.DateOnly))
				case "POST /api/user/checkin":
					posts.Add(1)
					http.Error(w, "lost response", 502)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			now := time.Now().UTC()
			if err := db.QueryRow("INSERT INTO sites(name,url,platform,status,created_at,updated_at) VALUES(?,?,'anyrouter','active',?,?) RETURNING id", "demo", srv.URL, now.Format(time.RFC3339), now.Format(time.RFC3339)).Scan(&siteID); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow("INSERT INTO accounts(site_id,username,access_token,status,checkin_enabled,created_at,updated_at) VALUES(?,'demo','nap_private','active',TRUE,?,?) RETURNING id", siteID, now.Format(time.RFC3339), now.Format(time.RFC3339)).Scan(&id); err != nil {
				t.Fatal(err)
			}
			defer func() { _, _ = db.Exec("DELETE FROM sites WHERE id=?", siteID) }()
			aws, err := service.GetAccountWithSiteByID(db, id)
			if err != nil {
				t.Fatal(err)
			}
			if status := InspectBinding(ctx, cfg, db, &aws.Site, &aws.Account); status != stateDue || posts.Load() != 0 || reads.Load() != 1 {
				t.Fatalf("binding status=%s reads=%d posts=%d", status, reads.Load(), posts.Load())
			}
			results := CheckinAllContext(ctx, cfg, db, []int64{id}, "cron")
			if len(results) != 1 || results[0].Result.Success || posts.Load() != 1 || len(sent.snapshot()) != 1 {
				t.Fatalf("unconfirmed submission %+v", results)
			}
			pending, err := Accounts(ctx, db, now)
			if err != nil || len(pending.Items) != 1 || pending.Items[0].DayTimeZone != "UTC" || pending.Items[0].LastFailureCode != CodeCheckinUnconfirmed {
				t.Fatalf("pending overview: %+v %v", pending, err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			db = open()
			state, err := store.LoadCheckinState(ctx, db, id)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(state.Payload, "nap_private") {
				t.Fatal("state contains credential")
			}
			// Force the persisted deadline due without a wall clock wait.
			state.NextRetryAt = now.Unix() - 1
			stale := state
			if err := store.SaveCheckinState(ctx, db, &state); err != nil {
				t.Fatal(err)
			}
			if err := store.SaveCheckinState(ctx, db, &stale); !errors.Is(err, store.ErrCheckinChanged) {
				t.Fatal("late writer overwrote newer state")
			}
			// A batch can be started from a stale page, even after an ambiguous
			// submission. Manual triggers must not spend a second wallet request.
			manual := CheckinAllContext(ctx, cfg, db, []int64{id}, "manual")
			if len(manual) != 1 || manual[0].Result.Status != CheckinSkipped || manual[0].Result.Reason != "checkin_unconfirmed" || posts.Load() != 1 {
				t.Fatalf("manual round replayed pending submission: %+v, posts=%d", manual, posts.Load())
			}
			// Looking at an unconfirmed claim must not postpone a due retry.
			if status, err := Reconcile(ctx, cfg, db, id); err != nil || status != statePending {
				t.Fatalf("manual check: %s %v", status, err)
			}
			ids, err := store.DueCheckinIDs(ctx, db, now.Unix())
			if err != nil || len(ids) != 1 || ids[0] != id {
				t.Fatalf("due after restart %v %v", ids, err)
			}
			if got, err := RetryFailures(ctx, cfg, db); err != nil || len(got) != 0 || posts.Load() != 1 {
				t.Fatal("failed-only retry submitted a pending claim")
			}
			confirmed.Store(true)
			after := CheckinAllContext(ctx, cfg, db, ids, "retry")
			if len(after) != 1 || !after[0].Result.Recovered || posts.Load() != 1 || reads.Load() != 5 {
				t.Fatalf("read-only recovery %+v reads=%d posts=%d", after, reads.Load(), posts.Load())
			}
			if calls := sent.snapshot(); len(calls) != 2 || calls[1].level != "info" || !strings.Contains(calls[1].title, "1 recovered") {
				t.Fatalf("notifications %+v", calls)
			}
			board, err := Accounts(ctx, db, now)
			if err != nil || len(board.Items) != 1 {
				t.Fatalf("overview: %+v %v", board, err)
			}
			a := board.Items[0]
			if a.Status != stateConfirmed || a.LastFailureCode != "" || a.NextRetry != 0 || a.Attempts != 2 || a.TotalCheckins == nil || *a.TotalCheckins != 4 || a.TotalQuota == nil || *a.TotalQuota != 21000 || len(a.Records) != 1 || a.Records[0].Quota != 5000 || a.CanRetry {
				t.Fatalf("overview: %+v", a)
			}
			if _, err := Reconcile(context.Background(), cfg, db, id); err != nil || len(sent.snapshot()) != 2 {
				t.Fatalf("duplicate recovery: %v", err)
			}
			var credited int
			if err := db.Get(&credited, "SELECT COUNT(*) FROM checkin_logs WHERE account_id=? AND status='success' AND COALESCE(reward,'')=''", id); err != nil || credited != 1 {
				t.Fatalf("recovery log count %d %v", credited, err)
			}
			// A delayed response for the old identity cannot credit its replacement.
			if _, err := db.Exec("UPDATE accounts SET last_checkin_at=NULL WHERE id=?", id); err != nil {
				t.Fatal(err)
			}
			rebind.Store(true)
			out := CheckinAccount(cfg, db, id, &CheckinOptions{ScheduleMode: "manual", SkipEvent: true, SkipNotification: true})
			current, err := service.GetAccountWithSiteByID(db, id)
			if err != nil {
				t.Fatal(err)
			}
			if out.Success || rebind.Load() || current.Account.LastCheckinAt != nil || current.Account.ExtraConfig != nil {
				t.Fatalf("stale result changed the new binding: status=%s", out.Status)
			}
			if err := db.Get(&credited, "SELECT COUNT(*) FROM checkin_logs WHERE account_id=? AND status='success'", id); err != nil || credited != 1 {
				t.Fatalf("old response created a reward: %d %v", credited, err)
			}
			if _, err := db.Exec("DELETE FROM accounts WHERE id=?", id); err != nil {
				t.Fatal(err)
			}
			if row, err := store.LoadCheckinState(ctx, db, id); err != nil || row.Revision != 0 {
				t.Fatalf("orphaned state: %v", err)
			}
		})
	}
}

func TestManualCheckinExposesOnlySiteOrigin(t *testing.T) {
	now := time.Now()
	a := &store.Account{ID: 7, AccessToken: "nap_fixture", Status: "active", CheckinEnabled: true}
	rt := &config.RuntimeSettings{CheckinDisabled: true}
	for _, tc := range []struct{ status, siteURL, want string }{
		{stateManual, "https://wallet.example:8443/path?session=private#private", "https://wallet.example:8443"},
		{stateManual, "file:///tmp/invalid", ""},
		{stateManual, "https://user@wallet.example", ""},
		{stateConfirmed, "https://wallet.example", ""},
	} {
		state := &accountState{snapshot: snapshot{DayStatus: DayStatus{Status: tc.status, Day: now.Format(time.DateOnly)}}}
		got := state.overview(&store.Site{Platform: "anyrouter", URL: tc.siteURL}, a, rt, now)
		if got.SiteOrigin != tc.want {
			t.Errorf("status %s got origin %q, want %q", tc.status, got.SiteOrigin, tc.want)
		}
	}
}
