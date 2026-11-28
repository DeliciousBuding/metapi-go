package admin

import "time"

// proxyLogsSummary is the five-way aggregate behind the proxy-logs summary
// strip (total/success/failed counts + cost + effective tokens). It is the
// most expensive query on the page — five SUM/CASE passes over the filtered
// proxy_logs table (~0.6-1.0s at 500k rows on the audit fixture) — so it is
// cached per filter fingerprint below.
type proxyLogsSummary struct {
	TotalCount     int     `db:"total_count"`
	SuccessCount   int     `db:"success_count"`
	FailedCount    int     `db:"failed_count"`
	TotalCost      float64 `db:"total_cost"`
	TotalTokensAll int64   `db:"total_tokens_all"`
}

const proxyLogsSummaryCacheMaxEntries = 128

var globalProxyLogsSummaryCache = &ttlSnapshotCache[proxyLogsSummary]{ttl: 10 * time.Second, maxEntries: proxyLogsSummaryCacheMaxEntries}
