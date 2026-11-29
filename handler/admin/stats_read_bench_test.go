package admin

import (
	"fmt"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/deliciousbuding/metapi-go/internal/pgtest"
	"github.com/deliciousbuding/metapi-go/store"
	"github.com/go-chi/chi/v5"
)

// Measure real HTTP handlers on 90 occupied days, 900 requests and 90,000 attempts.
func BenchmarkStatsReadPaths(b *testing.B) {
	for _, dialect := range []string{store.DialectSQLite, store.DialectPostgres} {
		b.Run(dialect, func(b *testing.B) {
			dsn := ":memory:"
			if dialect == store.DialectPostgres {
				dsn = os.Getenv("PG_TEST_DSN")
				if dsn == "" {
					b.Skip("PG_TEST_DSN unset")
				}
			}
			db, err := store.Open(dialect, dsn, false)
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()
			if dialect == store.DialectPostgres {
				pgtest.Reset(b, db.DB)
			}
			if err := store.AutoMigrate(db); err != nil {
				b.Fatal(err)
			}
			now := time.Now().UTC()
			for day := 0; day < 90; day++ {
				at := now.AddDate(0, 0, -day).Format(time.RFC3339)
				prefix := fmt.Sprintf("day-%02d-", day)
				const series = `WITH RECURSIVE seq(n) AS (SELECT 0 UNION ALL SELECT n+1 FROM seq WHERE n < `
				_, err := db.Exec(series+`9) INSERT INTO gateway_requests(id,transport,terminal_status,attempt_count,output_started,latency_ms,started_at,ended_at,model_requested,downstream_path)
 SELECT ? || CAST(n AS TEXT),'http','completed',100,FALSE,100,?,?,'fixture','/v1/responses' FROM seq`, prefix, at, at)
				if err != nil {
					b.Fatal(err)
				}
				_, err = db.Exec(series+`999) INSERT INTO proxy_logs(gateway_request_id,request_id,status,latency_ms,first_byte_latency_ms,created_at,total_tokens,estimated_cost)
 SELECT ? || CAST(n%10 AS TEXT),? || CAST(n%10 AS TEXT),'success',n+1,n/2,?,50,0.01 FROM seq`, prefix, prefix, at)
				if err != nil {
					b.Fatal(err)
				}
			}
			r := chi.NewRouter()
			RegisterStatsRoutes(r, db)
			for _, tc := range []struct{ name, path string }{
				{"latency", "latency-trend?days=90"},
				{"requests", "requests?limit=50"},
				{"overview-cold", "overview?period=all&refresh=1"},
				{"overview-warm", "overview?period=all"},
			} {
				b.Run(tc.name, func(b *testing.B) {
					req := httptest.NewRequest("GET", "/api/stats/"+tc.path, nil)
					serve := func() {
						w := httptest.NewRecorder()
						r.ServeHTTP(w, req)
						if w.Code != 200 {
							b.Fatalf("%d %s", w.Code, w.Body)
						}
					}
					serve()
					b.ReportAllocs()
					for b.Loop() {
						serve()
					}
				})
			}
		})
	}
}
