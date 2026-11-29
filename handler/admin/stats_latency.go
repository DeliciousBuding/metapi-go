package admin

import (
	"fmt"
	"net/http"
	"time"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/store"
)

func (h *statsHandler) slowRequests(w http.ResponseWriter, r *http.Request) {
	limit, _ := parseLimitOffset(r, 50, 200)
	minLatencyMs := config.ClampInt(getQueryInt(r, "minLatencyMs", 1000), 0, 3_600_000)
	hours := config.ClampInt(getQueryInt(r, "hours", 24), 1, 168)
	since := time.Now().UTC().Add(-time.Duration(hours) * time.Hour).Format(time.RFC3339)

	rows, err := queryRowsErr(h.db, `
		SELECT
			pl.id AS id,
			COALESCE(NULLIF(pl.model_actual, ''), NULLIF(pl.model_requested, ''), '') AS model,
			COALESCE(pl.status, '') AS status,
			COALESCE(pl.latency_ms, 0) AS latency_ms,
			pl.first_byte_latency_ms, pl.first_output_latency_ms,
			pl.gateway_request_id, pl.is_stream, pl.downstream_path,
			COALESCE(pl.http_status, 0) AS http_status,
			COALESCE(pl.request_id, '') AS request_id,
			pl.account_id AS account_id,
			s.id AS site_id,
			COALESCE(s.name, '') AS site_name,
			pl.created_at AS created_at
		FROM proxy_logs pl
		LEFT JOIN accounts a ON a.id = pl.account_id
		LEFT JOIN sites s ON s.id = a.site_id
		WHERE pl.created_at >= ?
			AND COALESCE(pl.latency_ms, 0) >= ?
		ORDER BY pl.latency_ms DESC, pl.created_at DESC
		LIMIT ?
	`, since, minLatencyMs, limit)
	if err != nil {
		writeErrorCode(w, http.StatusInternalServerError, ErrorCodeResourceLoadFailed, "failed to load slow requests")
		return
	}

	items := normalizeSlice(rows)
	for _, item := range items {
		if item["isStream"] != nil {
			item["isStream"] = store.RowBool(item["isStream"])
		}
		item["createdAt"] = coerceString(item["createdAt"])
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"hours":        hours,
		"minLatencyMs": minLatencyMs,
		"limit":        limit,
		"since":        since,
		"count":        len(items),
		"items":        items,
	})
}

// ---- Model Cost Distribution ----
// GET /api/stats/model-cost-distribution?days=30&topN=8

// Top-N models by estimated cost with the remainder folded into an "Other"
// bucket (topN-with-Other pattern from UsageAnalytics). Model
// name preference: model_actual > model_requested > unknown (matches the
// usage heatmap expression). Data source: proxy_logs.
func (h *statsHandler) modelCostDistribution(w http.ResponseWriter, r *http.Request) {
	days := config.ClampInt(getQueryInt(r, "days", 30), 1, 90)
	topN := config.ClampInt(getQueryInt(r, "topN", 8), 1, 20)
	since := time.Now().UTC().AddDate(0, 0, -(days - 1)).Format("2006-01-02T00:00:00Z")

	modelExpr := `COALESCE(NULLIF(pl.model_actual, ''), NULLIF(pl.model_requested, ''), 'unknown')`
	rows, err := queryRowsErr(h.db, `
		SELECT `+modelExpr+` AS model,
			COUNT(*) AS calls,
			COALESCE(SUM(COALESCE(pl.estimated_cost, 0)), 0) AS cost,
			COALESCE(SUM(`+service.EffectiveProxyTokensSQL+`), 0) AS tokens
		FROM proxy_logs pl
		WHERE pl.created_at >= ?
		GROUP BY `+modelExpr+`
		ORDER BY cost DESC, model ASC
	`, since)
	if err != nil {
		writeErrorCode(w, http.StatusInternalServerError, ErrorCodeResourceLoadFailed, "failed to load model cost distribution")
		return
	}

	items := make([]map[string]any, 0, topN+1)
	var totalCost, totalCalls, totalTokens float64
	var otherCost, otherCalls, otherTokens float64
	for i, row := range rows {
		model := coerceString(row["model"])
		cost := coerceFloat(row["cost"])
		calls := coerceFloat(row["calls"])
		tokens := coerceFloat(row["tokens"])
		totalCost += cost
		totalCalls += calls
		totalTokens += tokens
		if i < topN {
			items = append(items, map[string]any{
				"model":  model,
				"label":  model,
				"cost":   roundMicro(cost),
				"calls":  int64(calls),
				"tokens": int64(tokens),
			})
		} else {
			otherCost += cost
			otherCalls += calls
			otherTokens += tokens
		}
	}
	if otherCost > 0 || otherCalls > 0 {
		items = append(items, map[string]any{
			"model":  "other",
			"label":  "Other models",
			"cost":   roundMicro(otherCost),
			"calls":  int64(otherCalls),
			"tokens": int64(otherTokens),
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"days":  days,
		"since": since,
		"topN":  topN,
		"items": items,
		"totals": map[string]any{
			"cost":   roundMicro(totalCost),
			"calls":  int64(totalCalls),
			"tokens": int64(totalTokens),
		},
	})
}

// ---- Latency Histogram ----
// GET /api/stats/latency-histogram?days=7&bucketMs=500

// Request-count histogram over latency_ms buckets. Integer division is
// identical on SQLite and PostgreSQL, so the same expression drives both
// dialects. Buckets with zero requests are omitted; client renders the gaps.
func (h *statsHandler) latencyHistogram(w http.ResponseWriter, r *http.Request) {
	days := config.ClampInt(getQueryInt(r, "days", 7), 1, 90)
	bucketMs := config.ClampInt(getQueryInt(r, "bucketMs", 500), 100, 60000)
	since := time.Now().UTC().AddDate(0, 0, -(days - 1)).Format("2006-01-02T00:00:00Z")

	rows, err := queryRowsErr(h.db, `
		SELECT (COALESCE(pl.latency_ms, 0) / ?) * ? AS bucket_start,
			COUNT(*) AS count
		FROM proxy_logs pl
		WHERE pl.created_at >= ?
		GROUP BY bucket_start
		ORDER BY bucket_start ASC
	`, bucketMs, bucketMs, since)
	if err != nil {
		writeErrorCode(w, http.StatusInternalServerError, ErrorCodeResourceLoadFailed, "failed to load latency histogram")
		return
	}

	buckets := make([]map[string]any, 0, len(rows))
	var total int64
	for _, row := range rows {
		start := coerceInt64(row["bucketStart"])
		count := coerceInt64(row["count"])
		total += count
		buckets = append(buckets, map[string]any{
			"bucketStartMs": start,
			"bucketEndMs":   start + int64(bucketMs),
			"label":         fmt.Sprintf("%d–%dms", start, start+int64(bucketMs)),
			"count":         count,
		})
	}
	for _, b := range buckets {
		if total > 0 {
			b["percent"] = float64(b["count"].(int64)) * 100 / float64(total)
		} else {
			b["percent"] = 0.0
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"days":     days,
		"since":    since,
		"bucketMs": bucketMs,
		"total":    total,
		"buckets":  buckets,
	})
}

// ---- Latency Trend ----
// GET /api/stats/latency-trend?days=7

// Compute the nearest-rank p95 over positive latencies. Days with no such
// observations still contribute requests and have a null p95.
func (h *statsHandler) latencyTrend(w http.ResponseWriter, r *http.Request) {
	days := config.ClampInt(getQueryInt(r, "days", 7), 1, 90)
	today := time.Now().UTC()
	from := today.AddDate(0, 0, 1-days).Format(time.DateOnly)
	until := today.AddDate(0, 0, 1).Format(time.DateOnly)
	const profile = `SELECT substr(created_at,1,10) AS day, COUNT(*) AS requests,
  AVG(CASE WHEN latency_ms > 0 THEN latency_ms END) AS avg_latency, MAX(latency_ms) AS max_latency,
  AVG(CASE WHEN first_byte_latency_ms > 0 THEN first_byte_latency_ms END) AS avg_first_byte,
  COUNT(*) FILTER (WHERE status = 'success') AS success_count, `
	const window = ` FROM proxy_logs WHERE created_at >= ? AND created_at < ? GROUP BY day`
	query := profile + `PERCENTILE_DISC(0.95) WITHIN GROUP (ORDER BY latency_ms) FILTER (WHERE latency_ms > 0) AS p95` + window + ` ORDER BY day`
	if h.db.Dialect == store.DialectSQLite {
		// Rank positive samples inside each day's indexed range. Stop once the
		// descending rank reaches floor(n/20)+1 (ascending rank ceil(0.95*n)).
		query = `WITH daily AS (` + profile + `COUNT(*) FILTER (WHERE latency_ms > 0) AS positive_count` + window + `)
   SELECT daily.*, (WITH samples AS (
     SELECT latency_ms, ROW_NUMBER() OVER (ORDER BY latency_ms DESC) AS rank FROM proxy_logs
     WHERE created_at >= daily.day AND created_at < date(daily.day,'+1 day') AND latency_ms > 0
   ) SELECT latency_ms FROM samples WHERE rank = 1 + daily.positive_count/20 LIMIT 1) AS p95
   FROM daily ORDER BY day`
	}
	rows, err := queryRowsErr(h.db, query, from, until)
	if err != nil {
		writeErrorCode(w, http.StatusInternalServerError, ErrorCodeResourceLoadFailed, "failed to load latency trend")
		return
	}

	points := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		day := coerceString(row["day"])
		requests := coerceInt64(row["requests"])
		successCount := coerceInt64(row["successCount"])

		point := map[string]any{
			"date":           day,
			"requests":       requests,
			"avgLatencyMs":   round1(coerceFloat(row["avgLatency"])),
			"maxLatencyMs":   coerceInt64(row["maxLatency"]),
			"avgFirstByteMs": round1(coerceFloat(row["avgFirstByte"])),
			"p95LatencyMs":   row["p95"],
			"successRate":    0.0,
		}
		if requests > 0 {
			point["successRate"] = round4(float64(successCount) / float64(requests))
		}

		points = append(points, point)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"days":          days,
		"points":        points,
		"p95SampleCap":  10000, // Legacy wire field.
		"truncatedDays": []string{},
	})
}
