package scheduler

import (
	"testing"
	"time"

	"github.com/deliciousbuding/metapi-go/store"
)

func TestSub2APIExplicitFreeProjection(t *testing.T) {
	for _, dialect := range []string{store.DialectSQLite, store.DialectPostgres} {
		t.Run(dialect, func(t *testing.T) {
			db, sample := projectionBatchFixture(t, dialect, 1)
			now := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
			accountID := insertProjectionAccount(t, db, *sample[0].siteID, "free", now.Format(time.RFC3339))
			id := insertProjectionProxyLog(t, db, accountID, "success", "free", 1022, 0, 3, now)
			if _, err := db.Exec("UPDATE proxy_logs SET billing_details=? WHERE id=?", `{"pricing":{"source":"sub2api_actual_cost"},"breakdown":{"total_cost":0,"fallback_total_cost":0.12}}`, id); err != nil {
				t.Fatal(err)
			}
			insertProjectionProxyLog(t, db, accountID, "success", "estimate", 500, 0, 3, now)
			var s UsageAggregationScheduler
			rows, err := s.fetchBatch(db, 0, 10)
			if err != nil || len(rows) != 2 {
				t.Fatalf("batch=%d err=%v", len(rows), err)
			}
			if _, err = s.applyBatch(db, projectionCheckpoint{}, rows); err != nil {
				t.Fatal(err)
			}
			for _, table := range []string{"site_day_usage", "site_hour_usage"} {
				var summary, site float64
				if err := db.QueryRow("SELECT total_summary_spend, total_site_spend FROM "+table).Scan(&summary, &site); err != nil || summary != 0.001 || site != 0.001 {
					t.Errorf("%s got summary=%v site=%v err=%v", table, summary, site, err)
				}
			}
			for model, want := range map[string]float64{"free": 0, "estimate": 0.001} {
				var got float64
				if err := db.Get(&got, "SELECT total_spend FROM model_day_usage WHERE model=?", model); err != nil || got != want {
					t.Errorf("model=%s spend=%v err=%v", model, got, err)
				}
			}
		})
	}
}
