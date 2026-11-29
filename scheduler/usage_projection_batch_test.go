package scheduler

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/deliciousbuding/metapi-go/internal/pgtest"
	"github.com/deliciousbuding/metapi-go/store"
)

func projectionBatchFixture(t testing.TB, dialect string, rowCount int) (*store.DB, []projectionRow) {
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
	seedProjectionCheckpoint(t, db, 0)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	site := insertProjectionSite(t, db, "batch", start.Format(time.RFC3339))
	rows := make([]projectionRow, rowCount)
	for i := range rows {
		at := start.AddDate(0, 0, i/2).Format(time.RFC3339)
		model := fmt.Sprintf("m-%d", i%2)
		status := []string{"success", "failed"}[i%2]
		tokens, latency, cost := int64(3), int64(5), 0.25
		rows[i] = projectionRow{id: int64(i + 1), siteID: &site, model: &model, createdAt: &at, status: &status, tokens: &tokens, latencyMs: &latency, cost: &cost}
	}
	return db, rows
}

func BenchmarkUsageProjectionBatch(b *testing.B) {
	for _, dialect := range []string{store.DialectSQLite, store.DialectPostgres} {
		b.Run(dialect, func(b *testing.B) {
			db, rows := projectionBatchFixture(b, dialect, 1000)
			var s UsageAggregationScheduler
			// Warm all conflict keys, then measure the same 1,000 log increments per call.
			if _, err := s.applyBatch(db, projectionCheckpoint{}, rows); err != nil {
				b.Fatal(err)
			}
			for b.Loop() {
				if _, err := s.applyBatch(db, projectionCheckpoint{}, rows); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestUsageProjectionBatchAllBuckets(t *testing.T) {
	for _, dialect := range []string{store.DialectSQLite, store.DialectPostgres} {
		t.Run(dialect, func(t *testing.T) {
			const days = usageUpsertRows + 1
			db, rows := projectionBatchFixture(t, dialect, 2*days)
			var s UsageAggregationScheduler
			for range 2 {
				n, err := s.applyBatch(db, projectionCheckpoint{}, rows)
				if err != nil || n != 0 {
					t.Fatalf("orphans=%d err=%v", n, err)
				}
			}
			// Each table crosses the chunk boundary. Check every key's
			// counters and timestamp preservation on the conflict path.
			for _, table := range []string{"site_day_usage", "site_hour_usage", "model_day_usage"} {
				expected := days
				predicate := `total_calls=4 AND success_calls=2 AND failed_calls=2 AND total_tokens=12 AND total_latency_ms=20 AND latency_count=4 AND total_summary_spend=1 AND total_site_spend=1`
				if table == "model_day_usage" {
					expected = 2 * days
					predicate = `total_calls=2 AND ((model='m-0' AND success_calls=2 AND failed_calls=0) OR (model='m-1' AND success_calls=0 AND failed_calls=2)) AND total_tokens=6 AND total_latency_ms=10 AND latency_count=2 AND total_spend=0.5`
				}
				var total, correct int
				if err := db.QueryRow(`SELECT COUNT(*),COUNT(CASE WHEN `+predicate+` AND created_at IS NOT NULL AND updated_at >= created_at THEN 1 END) FROM `+table).Scan(&total, &correct); err != nil || total != expected || correct != expected {
					t.Fatalf("%s: total=%d correct=%d want=%d err=%v", table, total, correct, expected, err)
				}
			}
			var last int64
			if err := db.Get(&last, `SELECT last_proxy_log_id FROM analytics_projection_checkpoints WHERE projector_key=?`, usageProjectorKey); err != nil || last != 2*days {
				t.Fatalf("checkpoint=%d err=%v", last, err)
			}
		})
	}
}
