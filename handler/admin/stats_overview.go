package admin

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/deliciousbuding/metapi-go/handler/shared"
	"github.com/deliciousbuding/metapi-go/service"
)

type statsWindow struct {
	period   string
	from, to time.Time
}

func readStatsWindow(w http.ResponseWriter, r *http.Request) (statsWindow, bool) {
	period := r.URL.Query().Get("period")
	if period == "" {
		period = "7d"
	}
	now := time.Now().UTC()
	var from time.Time
	switch period {
	case "24h":
		from = now.Add(-24 * time.Hour)
	case "7d":
		from = now.AddDate(0, 0, -7)
	case "30d":
		from = now.AddDate(0, 0, -30)
	case "all":
	default:
		writeError(w, http.StatusBadRequest, "period must be 24h, 7d, 30d or all")
		return statsWindow{}, false
	}
	return statsWindow{period: period, from: from, to: now}, true
}

func (win statsWindow) bounds() map[string]string {
	bounds := map[string]string{"to": win.to.Format(time.RFC3339)}
	if !win.from.IsZero() {
		bounds["from"] = win.from.Format(time.RFC3339)
	}
	return bounds
}

func (win statsWindow) attemptFilter() (string, []any) {
	condition := "pl.created_at <= ?"
	args := []any{win.to.Format(time.RFC3339)}
	if !win.from.IsZero() {
		condition += " AND pl.created_at >= ?"
		args = append(args, win.from.Format(time.RFC3339))
	}
	// Known directory/object access does not contribute model usage or
	// attempts. Unlinked historical model logs retain their original coverage.
	condition += ` AND (COALESCE(pl.gateway_request_id,'') = '' OR EXISTS
		(SELECT 1 FROM gateway_requests gr WHERE gr.id = pl.gateway_request_id
		 AND ` + gatewayModelInvocationSQL + `))`
	return condition, args
}

// overview gives every analytical panel one bounded window. Current resource
// balances and maintenance remain on their existing snapshot endpoints.
func (h *statsHandler) overview(w http.ResponseWriter, r *http.Request) {
	win, ok := readStatsWindow(w, r)
	if !ok {
		return
	}
	if statsRefreshRequested(r) {
		h.overviewCache.clear()
	}
	payload, _, err := h.overviewCache.getOrCompute(win.period, func() ([]byte, error) {
		data, err := h.loadOverview(win)
		if err != nil {
			return nil, err
		}
		return json.Marshal(data)
	})
	if err != nil {
		var apiErr *shared.APIError
		if errors.As(err, &apiErr) {
			shared.WriteAPIError(w, apiErr)
		} else {
			h.gatewayRequestLoadError(w, r, err)
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(payload)
}

func (h *statsHandler) loadOverview(win statsWindow) (map[string]any, error) {
	condition, args := win.attemptFilter()
	bucket := dayBucketSQLExpr(h.db, "pl.created_at")
	if win.period == "24h" {
		bucket = hourBucketSQLExpr(h.db, "pl.created_at")
	}
	requestBucket := dayBucketSQLExpr(h.db, "correlated.created_at")
	if win.period == "24h" {
		requestBucket = hourBucketSQLExpr(h.db, "correlated.created_at")
	}
	points, err := queryRowsErr(h.db, `SELECT `+bucket+` AS date,
  COUNT(*) AS requests,
  COALESCE(SUM(CASE WHEN pl.status = 'success' THEN 1 ELSE 0 END),0) AS success_count,
  COALESCE(SUM(`+service.EffectiveProxyTokensSQL+`),0) AS tokens,
  COALESCE(SUM(pl.estimated_cost),0) AS cost,
  COALESCE(SUM(CASE WHEN pl.latency_ms > 0 THEN pl.latency_ms ELSE 0 END),0) AS latency_sum,
  COALESCE(SUM(CASE WHEN pl.latency_ms > 0 THEN 1 ELSE 0 END),0) AS latency_count,
  COUNT(CASE WHEN COALESCE(pl.request_id,'')='' THEN 1 END) AS legacy_attempts,
  SUM(CASE WHEN pl.first_byte_latency_ms > 0 THEN pl.first_byte_latency_ms END) AS first_byte_sum,
  COUNT(CASE WHEN pl.first_byte_latency_ms > 0 THEN 1 END) AS first_byte_count
  FROM proxy_logs pl WHERE `+condition+` GROUP BY `+bucket+` ORDER BY date`, args...)
	if err != nil {
		return nil, &shared.APIError{Code: 500, Message: "failed to load overview trend", Internal: err}
	}
	requestPoints, err := queryRowsErr(h.db, `WITH correlated AS (
  SELECT pl.request_id, pl.status, pl.created_at,
         ROW_NUMBER() OVER (
           PARTITION BY pl.request_id
           ORDER BY COALESCE(pl.retry_count, 0) DESC, pl.id DESC
         ) AS terminal_rank
  FROM proxy_logs pl
  WHERE COALESCE(pl.request_id, '') <> '' AND `+condition+`
)
SELECT `+requestBucket+` AS date,
  COUNT(*) AS requests,
  COALESCE(SUM(CASE WHEN correlated.status = 'success' THEN 1 ELSE 0 END), 0) AS success_count
FROM correlated
WHERE terminal_rank = 1
GROUP BY `+requestBucket+`
ORDER BY date`, args...)
	if err != nil {
		return nil, &shared.APIError{Code: 500, Message: "failed to load request overview trend", Internal: err}
	}
	var total, success, tokens, latencyCount int64
	var cost, latencySum, firstByteSum float64
	var firstByteCount, legacyAttemptCount int64
	for _, p := range points {
		count := coerceInt64(p["requests"])
		ok := coerceInt64(p["successCount"])
		total += count
		success += ok
		tokens += coerceInt64(p["tokens"])
		cost += coerceFloat(p["cost"])
		latencySum += coerceFloat(p["latencySum"])
		latencyCount += coerceInt64(p["latencyCount"])
		p["successRate"] = float64(ok) / float64(count)
		legacyAttemptCount += coerceInt64(p["legacyAttempts"])
		firstByteSum += coerceFloat(p["firstByteSum"])
		firstByteCount += coerceInt64(p["firstByteCount"])
		delete(p, "legacyAttempts")
		delete(p, "firstByteSum")
		delete(p, "firstByteCount")
		delete(p, "latencySum")
		delete(p, "latencyCount")
	}
	var requestTotal, requestSuccess int64
	for _, p := range requestPoints {
		count := coerceInt64(p["requests"])
		ok := coerceInt64(p["successCount"])
		requestTotal += count
		requestSuccess += ok
		p["successRate"] = float64(ok) / float64(count)
	}
	summary := map[string]any{
		"totalCount": total, "successCount": success, "failedCount": total - success,
		"totalTokensAll": tokens, "totalCost": roundMicro(cost),
		"averageLatencyMs": nil, "averageFirstByteMs": nil,
	}
	if firstByteCount > 0 {
		summary["averageFirstByteMs"] = firstByteSum / float64(firstByteCount)
	}
	if latencyCount > 0 {
		summary["averageLatencyMs"] = round1(latencySum / float64(latencyCount))
	}
	requestPartialReasons := []string{}
	if legacyAttemptCount > 0 {
		requestPartialReasons = append(requestPartialReasons, "requestIdMissing")
	}
	requestSummary := map[string]any{
		"totalCount":         requestTotal,
		"successCount":       requestSuccess,
		"failedCount":        requestTotal - requestSuccess,
		"legacyAttemptCount": legacyAttemptCount,
		"partial":            legacyAttemptCount > 0,
		"partialReasons":     requestPartialReasons,
	}
	sites, err := queryRowsErr(h.db, `SELECT s.id AS site_id, s.name AS site_name,
  COUNT(pl.id) AS total_requests,
  COALESCE(SUM(CASE WHEN pl.status = 'success' THEN 1 ELSE 0 END),0) AS success_count,
  COALESCE(SUM(CASE WHEN pl.id IS NOT NULL AND COALESCE(pl.status,'') <> 'success' THEN 1 ELSE 0 END),0) AS failed_count,
  AVG(CASE WHEN pl.latency_ms > 0 THEN pl.latency_ms END) AS average_latency_ms,
  AVG(CASE WHEN pl.first_byte_latency_ms > 0 THEN CAST(pl.first_byte_latency_ms AS DOUBLE PRECISION) END) AS average_first_byte_ms
  FROM sites s LEFT JOIN accounts a ON a.site_id=s.id
  LEFT JOIN proxy_logs pl ON pl.account_id=a.id AND `+condition+`
  WHERE s.status='active' GROUP BY s.id,s.name
  ORDER BY failed_count DESC,total_requests DESC,s.name LIMIT 8`, args...)
	if err != nil {
		return nil, &shared.APIError{Code: 500, Message: "failed to load overview upstreams", Internal: err}
	}
	if err := h.attachRecentSamples(sites, condition, args); err != nil {
		return nil, &shared.APIError{Code: 500, Message: "failed to load overview site samples", Internal: err}
	}
	model := `COALESCE(NULLIF(pl.model_actual,''),NULLIF(pl.model_requested,''),'unknown')`
	models, err := queryRowsErr(h.db, `SELECT `+model+` AS model, COUNT(*) AS calls,
  COALESCE(SUM(pl.estimated_cost),0) AS cost,
  COALESCE(SUM(`+service.EffectiveProxyTokensSQL+`),0) AS tokens
  FROM proxy_logs pl WHERE `+condition+` GROUP BY `+model+` ORDER BY cost DESC,model`, args...)
	if err != nil {
		return nil, &shared.APIError{Code: 500, Message: "failed to load overview models", Internal: err}
	}
	if len(models) > 5 {
		var otherCalls, otherTokens int64
		var otherCost float64
		for _, m := range models[5:] {
			otherCalls += coerceInt64(m["calls"])
			otherTokens += coerceInt64(m["tokens"])
			otherCost += coerceFloat(m["cost"])
		}
		models = append(models[:5], map[string]any{"model": "other", "calls": otherCalls, "tokens": otherTokens, "cost": roundMicro(otherCost)})
	}
	if points == nil {
		points = []map[string]any{}
	}
	if requestPoints == nil {
		requestPoints = []map[string]any{}
	}
	if sites == nil {
		sites = []map[string]any{}
	}
	if models == nil {
		models = []map[string]any{}
	}
	gatewaySummary, gatewayPoints, err := h.gatewayRequestOverview(win.period, win.from, win.to)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"gatewayRequestSummary": gatewaySummary,
		"gatewayRequestPoints":  gatewayPoints,
		"period":                win.period,
		"window":                win.bounds(),
		"summary":               summary,
		"requestSummary":        requestSummary,
		"points":                points,
		"requestPoints":         requestPoints,
		"siteAvailability":      sites,
		"models":                models,
	}, nil
}

// Rank occupied hours per site before returning samples in chronological order.
func (h *statsHandler) attachRecentSamples(sites []map[string]any, condition string, args []any) error {
	if len(sites) == 0 {
		return nil
	}
	siteIDs := make([]any, 0, len(sites))
	samples := make(map[int64][]map[string]any, len(sites))
	for _, site := range sites {
		siteIDs = append(siteIDs, site["siteId"])
	}
	hour := `strftime('%Y-%m-%dT%H:00:00Z', pl.created_at)`
	if h.db.DriverName() == "pgx" {
		hour = `to_char(pl.created_at::timestamptz AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:00:00"Z"')`
	}
	rows, err := queryRowsErr(h.db, `WITH hourly AS (
 SELECT a.site_id, `+hour+` AS bucket_ts, COUNT(*) AS total,
 COUNT(CASE WHEN pl.status='success' THEN 1 END) AS success,
 AVG(CASE WHEN pl.latency_ms > 0 THEN CAST(pl.latency_ms AS DOUBLE PRECISION) END) AS avg_latency_ms
 FROM proxy_logs pl JOIN accounts a ON a.id=pl.account_id
 WHERE a.site_id IN (`+sqlPlaceholders(len(sites))+`) AND `+condition+`
 GROUP BY a.site_id, `+hour+`
 ), ranked AS (
 SELECT hourly.*, ROW_NUMBER() OVER (PARTITION BY site_id ORDER BY bucket_ts DESC) AS recency FROM hourly
 ) SELECT site_id,bucket_ts,total,success,avg_latency_ms FROM ranked
 WHERE recency <= 24 ORDER BY site_id,bucket_ts`, append(siteIDs, args...)...)
	if err != nil {
		return err
	}
	for _, row := range rows {
		id := coerceInt64(row["siteId"])
		delete(row, "siteId")
		samples[id] = append(samples[id], row)
	}
	for _, site := range sites {
		site["recentSamples"] = normalizeSlice(samples[coerceInt64(site["siteId"])])
	}
	return nil
}
