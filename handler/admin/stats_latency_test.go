package admin

import (
	"testing"
	"time"

	"github.com/deliciousbuding/metapi-go/store"
	"github.com/go-chi/chi/v5"
)

func TestSlowRequestObservations(t *testing.T) {
	bothStatsDatabases(t, func(t *testing.T, db *store.DB, r chi.Router) {
		get := func() []any { return catalogCall(t, r, "GET", "/api/stats/slow-requests", nil, 200)["items"].([]any) }
		if len(get()) != 0 {
			t.Fatal("expected empty slow requests")
		}
		now := time.Now().UTC().Format(time.RFC3339)
		mustExec(t, db, `INSERT INTO proxy_logs (latency_ms, created_at) VALUES (2000,?)`, now)
		mustExec(t, db, `INSERT INTO proxy_logs (latency_ms,created_at,first_byte_latency_ms,first_output_latency_ms,gateway_request_id,is_stream,downstream_path) VALUES (3000,?,0,450,'gateway-id',TRUE,'/v1/messages')`, now)
		items := get()
		observed, legacy := items[0].(map[string]any), items[1].(map[string]any)
		for k, want := range map[string]any{"firstByteLatencyMs": float64(0), "firstOutputLatencyMs": float64(450), "gatewayRequestId": "gateway-id", "isStream": true, "downstreamPath": "/v1/messages"} {
			if observed[k] != want {
				t.Errorf("observed %s = %v want %v", k, observed[k], want)
			}
			if v, ok := legacy[k]; !ok || v != nil {
				t.Errorf("legacy %s = %v present=%v", k, v, ok)
			}
		}
	})
}

func TestLatencyTrendNearestRank(t *testing.T) {
	bothStatsDatabases(t, func(t *testing.T, db *store.DB, r chi.Router) {
		now := time.Now().UTC().Truncate(24 * time.Hour)
		get := func() map[string]any { return catalogCall(t, r, "GET", "/api/stats/latency-trend?days=3", nil, 200) }
		empty := get()
		if len(empty["points"].([]any)) != 0 || len(empty["truncatedDays"].([]any)) != 0 {
			t.Fatal(empty)
		}
		first := now.AddDate(0, 0, -2).Format(time.RFC3339)
		for i := 1; i <= 20; i++ {
			mustExec(t, db, `INSERT INTO proxy_logs(latency_ms,status,created_at) VALUES (?,'success',?)`, i, first)
		}
		for _, v := range []any{nil, 0, -1} {
			mustExec(t, db, `INSERT INTO proxy_logs(latency_ms,created_at) VALUES (?,?)`, v, first)
		}
		for _, offset := range []int{-3, 0, 1} {
			mustExec(t, db, `INSERT INTO proxy_logs(latency_ms,created_at) VALUES(NULL,?)`, now.AddDate(0, 0, offset).Format(time.RFC3339))
		}
		got := get()
		points := got["points"].([]any)
		if len(points) != 2 || got["p95SampleCap"] != float64(10000) {
			t.Fatal(got)
		}
		a, b := points[0].(map[string]any), points[1].(map[string]any)
		if a["requests"] != float64(23) || a["p95LatencyMs"] != float64(19) || a["avgLatencyMs"] != 10.5 || b["requests"] != float64(1) || b["p95LatencyMs"] != nil {
			t.Fatal(points)
		}
	})
}
