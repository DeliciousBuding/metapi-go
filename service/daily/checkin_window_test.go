package daily

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/deliciousbuding/metapi-go/internal/pgtest"
	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/store"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

func checkinWindowFixture(t testing.TB, dialect string) (*store.DB, time.Time, int64) {
	t.Helper()
	dsn := ":memory:"
	if dialect == store.DialectPostgres {
		dsn = os.Getenv("PG_TEST_DSN")
		if dsn == "" {
			t.Skip("PG_TEST_DSN not set")
		}
	}
	db, err := store.Open(dialect, dsn, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if dialect == store.DialectPostgres {
		pgtest.Reset(t, db.DB)
	}
	if err := store.AutoMigrate(db); err != nil {
		t.Fatal(err)
	}
	id := seedDailyMetricsAccount(t, db, nil)
	from := ` FROM (WITH RECURSIVE seq(n) AS (VALUES (1) UNION ALL SELECT n+1 FROM seq WHERE n<100000) SELECT n FROM seq) history`
	if dialect == store.DialectPostgres {
		from = ` FROM generate_series(1,100000) AS history(n)`
	}
	if _, err := db.Exec(`INSERT INTO checkin_logs(account_id,status,reward,created_at) SELECT ?, 'success', '1', CASE WHEN n%2=0 THEN '2020-01-01 00:00:00' ELSE '2020-01-01T00:00:00Z' END`+from, id); err != nil {
		t.Fatal(err)
	}
	for _, at := range []string{"2026-07-31 15:59:59", "2026-07-31T15:59:59Z", "2026-07-31 16:00:00.123", "2026-07-31T16:00:00Z", "2026-08-01 15:59:59", "2026-08-01T15:59:59Z", "2026-08-01 16:00:00", "2026-08-01T16:00:00Z"} {
		if _, err := db.Exec(`INSERT INTO checkin_logs(account_id,status,reward,created_at) VALUES (?,'success','1',?)`, id, at); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`ANALYZE checkin_logs`); err != nil {
		t.Fatal(err)
	}
	return db, time.Date(2026, 8, 1, 1, 0, 0, 0, time.FixedZone("HKT", 8*3600)), id
}

func BenchmarkDailyCheckinWindow(b *testing.B) {
	for _, dialect := range []string{store.DialectSQLite, store.DialectPostgres} {
		b.Run(dialect, func(b *testing.B) {
			db, now, _ := checkinWindowFixture(b, dialect)
			for b.Loop() {
				m, err := CollectDailySummaryMetrics(db, now)
				if err != nil || m.CheckinTotal != 4 {
					b.Fatalf("metrics=%+v err=%v", m, err)
				}
			}
		})
	}
}

func TestDailyCheckinWindowPlan(t *testing.T) {
	for _, dialect := range []string{store.DialectSQLite, store.DialectPostgres} {
		t.Run(dialect, func(t *testing.T) {
			db, now, id := checkinWindowFixture(t, dialect)
			summary, err := CollectDailySummaryMetrics(db, now)
			if err != nil || summary.CheckinTotal != 4 || summary.TodayReward != 4 {
				t.Fatalf("summary=%+v err=%v", summary, err)
			}
			accounts, err := CollectPerAccountTodayMetrics(db, now)
			if err != nil || accounts[id] == nil || accounts[id].Reward != 4 {
				t.Fatalf("account=%+v err=%v", accounts[id], err)
			}
			args := checkinWindowArgs(service.GetLocalDayRangeUTC(now))
			for _, columns := range []string{"cl.*", "cl.*, a.extra_config"} {
				query := `SELECT ` + columns + activeDayCheckins
				if dialect == store.DialectPostgres {
					var plan []string
					if err := db.Select(&plan, `EXPLAIN (COSTS OFF) `+query, args...); err != nil {
						t.Fatal(err)
					}
					t.Log(strings.Join(plan, "\n"))
					continue
				}
				var plan []struct {
					ID, Parent, Notused int
					Detail              string
				}
				if err := db.Select(&plan, `EXPLAIN QUERY PLAN `+query, args...); err != nil {
					t.Fatal(err)
				}
				seeks := 0
				for _, node := range plan {
					t.Log(node.Detail)
					if strings.Contains(node.Detail, "SCAN checkin_logs") {
						t.Fatal(node.Detail)
					}
					if strings.Contains(node.Detail, "SEARCH checkin_logs") && strings.Contains(node.Detail, "created_at>?") && strings.Contains(node.Detail, "created_at<?") {
						seeks++
					}
				}
				if seeks != 2 {
					t.Fatalf("expected a timestamp index range for each format, got %d", seeks)
				}
			}
		})
	}
}
