package admin

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/deliciousbuding/metapi-go/store"
	"github.com/go-chi/chi/v5"
)

type gatewayRequestListItem struct {
	store.GatewayRequest
	DownstreamKeyName *string  `db:"downstream_key_name" json:"downstreamKeyName"`
	PromptTokens      *int64   `db:"prompt_tokens" json:"promptTokens"`
	CompletionTokens  *int64   `db:"completion_tokens" json:"completionTokens"`
	TotalTokens       *int64   `db:"total_tokens" json:"totalTokens"`
	EstimatedCost     *float64 `db:"estimated_cost" json:"estimatedCost"`
	UsagePartial      bool     `db:"usage_partial" json:"usagePartial"`
}

type gatewayRequestSummary struct {
	TotalCount     int64 `db:"total_count" json:"totalCount"`
	CompletedCount int64 `db:"completed_count" json:"completedCount"`
	FailedCount    int64 `db:"failed_count" json:"failedCount"`
	CancelledCount int64 `db:"cancelled_count" json:"cancelledCount"`
	RejectedCount  int64 `db:"rejected_count" json:"rejectedCount"`
}

const gatewayRequestAggregateSQL = `COUNT(*) AS total_count,
	COALESCE(SUM(CASE WHEN gr.terminal_status = 'completed' THEN 1 ELSE 0 END),0) AS completed_count,
	COALESCE(SUM(CASE WHEN gr.terminal_status IN ('upstream_failed','output_interrupted','gateway_failed') THEN 1 ELSE 0 END),0) AS failed_count,
	COALESCE(SUM(CASE WHEN gr.terminal_status = 'client_cancelled' THEN 1 ELSE 0 END),0) AS cancelled_count,
	COALESCE(SUM(CASE WHEN gr.terminal_status IN ('rejected_no_route','rejected_policy') THEN 1 ELSE 0 END),0) AS rejected_count`

// Usage records require a named model invocation. Directory, token-count and
// object-management requests remain accessible in the access audit, including
// pre-authentication failures for which no model was parsed. This is a read
// projection: neither historical records nor their retention are rewritten.
const gatewayModelInvocationSQL = `(TRIM(COALESCE(gr.model_requested,'')) <> ''
	AND COALESCE(gr.downstream_path,'') IN (
		'/v1/chat/completions','/v1/responses','/v1/responses/compact','/v1/messages',
		'/v1/completions','/v1/embeddings','/v1/rerank','/v1/search',
		'/v1/images/generations','/v1/images/edits','/v1/images/variations',
		'/v1/audio/speech','/v1/audio/transcriptions','/v1/audio/translations',
		'/v1/moderations','/v1/videos','/v1/videos/{id}/remix',
		'/v1/systemone','/v1/alpha/search','/v1/decisions',
		'/v1beta/models/{model}:generateContent','/v1beta/models/{model}:streamGenerateContent',
		'/v1beta/models/{model}:embedContent','/v1beta/models/{model}:batchEmbedContents',
		'/v1internal::generateContent','/v1internal::streamGenerateContent'))`

// gatewayRequestFilter is shared by rows and summary: filtering one must not
// silently leave another panel showing an unfiltered denominator.
func gatewayRequestFilter(r *http.Request) (string, []any, int, int, error) {
	q := r.URL.Query()
	limit, offset := 50, 0
	for _, spec := range []struct {
		name     string
		min, max int
		target   *int
	}{{"limit", 1, 100, &limit}, {"offset", 0, 0, &offset}} {
		if raw, present := q[spec.name]; present {
			if len(raw) != 1 {
				return "", nil, 0, 0, fmt.Errorf("%s must be a single integer", spec.name)
			}
			value, err := strconv.Atoi(raw[0])
			if err != nil || value < spec.min || (spec.max > 0 && value > spec.max) {
				return "", nil, 0, 0, fmt.Errorf("%s is out of range", spec.name)
			}
			*spec.target = value
		}
	}
	conditions := []string{"1=1"}
	args := []any{}
	switch q.Get("kind") {
	case "", "all":
	case "usage":
		conditions = append(conditions, gatewayModelInvocationSQL)
	case "access":
		conditions = append(conditions, "NOT "+gatewayModelInvocationSQL)
	default:
		return "", nil, 0, 0, fmt.Errorf("invalid request kind")
	}
	if status := q.Get("status"); status != "" {
		switch status {
		case "completed", "upstream_failed", "output_interrupted", "client_cancelled", "rejected_no_route", "rejected_policy", "gateway_failed":
			conditions = append(conditions, "gr.terminal_status = ?")
			args = append(args, status)
		default:
			return "", nil, 0, 0, fmt.Errorf("invalid request status")
		}
	}
	if search := strings.TrimSpace(q.Get("search")); search != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(search)) + "%"
		conditions = append(conditions, `(LOWER(COALESCE(gr.model_requested,'')) LIKE ? ESCAPE '\' OR LOWER(gr.id) LIKE ? ESCAPE '\' OR LOWER(COALESCE(gr.external_request_id,'')) LIKE ? ESCAPE '\' OR LOWER(COALESCE(gr.reason_code,'')) LIKE ? ESCAPE '\' OR LOWER(COALESCE(gr.downstream_path,'')) LIKE ? ESCAPE '\')`)
		args = append(args, like, like, like, like, like)
	}
	if raw := q.Get("downstreamKeyId"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return "", nil, 0, 0, fmt.Errorf("downstreamKeyId must be a positive integer")
		}
		conditions = append(conditions, "gr.downstream_api_key_id = ?")
		args = append(args, id)
	}
	var bounds [2]time.Time
	for i, name := range []string{"from", "to"} {
		if raw := q.Get(name); raw != "" {
			value, err := time.Parse(time.RFC3339Nano, raw)
			if err != nil {
				return "", nil, 0, 0, fmt.Errorf("%s must be RFC3339", name)
			}
			bounds[i] = value
			operator := ">="
			if i == 1 {
				operator = "<="
			}
			conditions = append(conditions, "gr.started_at "+operator+" ?")
			args = append(args, value.UTC().Format(store.GatewayRequestTimeLayout))
		}
	}
	if !bounds[0].IsZero() && !bounds[1].IsZero() && bounds[0].After(bounds[1]) {
		return "", nil, 0, 0, fmt.Errorf("from must not be after to")
	}
	return strings.Join(conditions, " AND "), args, limit, offset, nil
}

func (h *statsHandler) gatewayRequests(w http.ResponseWriter, r *http.Request) {
	where, args, limit, offset, err := gatewayRequestFilter(r)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	var totals struct {
		gatewayRequestSummary
		Coverage *string `db:"coverage"`
	}
	if err := h.db.GetContext(r.Context(), &totals, `SELECT `+gatewayRequestAggregateSQL+`, MIN(gr.started_at) AS coverage FROM gateway_requests gr WHERE `+where, args...); err != nil {
		h.gatewayRequestLoadError(w, r, err)
		return
	}
	items := []gatewayRequestListItem{}
	pageArgs := append(append([]any{}, args...), limit, offset)
	// Limit the page before aggregating its attempts. SUM stays NULL when
	// every observation is missing, including a request with no attempts.
	const usageColumns = `SUM(prompt_tokens) AS prompt_tokens, SUM(completion_tokens) AS completion_tokens,
   SUM(total_tokens) AS total_tokens, SUM(estimated_cost) AS estimated_cost, COUNT(*) AS logged,
   COUNT(*) FILTER (WHERE prompt_tokens IS NOT NULL AND completion_tokens IS NOT NULL
     AND total_tokens IS NOT NULL AND estimated_cost IS NOT NULL) AS complete`
	usageJoin := `LEFT JOIN (SELECT gateway_request_id, ` + usageColumns + ` FROM proxy_logs
   WHERE gateway_request_id IN (SELECT id FROM page) GROUP BY gateway_request_id) usage ON usage.gateway_request_id=page.id`
	if h.db.Dialect == store.DialectPostgres {
		// A lateral aggregate keeps PostgreSQL on the page's indexed attempt ranges.
		usageJoin = `LEFT JOIN LATERAL (SELECT ` + usageColumns + ` FROM proxy_logs WHERE gateway_request_id=page.id) usage ON TRUE`
	}
	if err := h.db.SelectContext(r.Context(), &items, `WITH page AS (
   SELECT gr.* FROM gateway_requests gr WHERE `+where+` ORDER BY gr.started_at DESC, gr.id DESC LIMIT ? OFFSET ?)
   SELECT page.*, dk.name AS downstream_key_name, usage.prompt_tokens, usage.completion_tokens, usage.total_tokens, usage.estimated_cost,
     (COALESCE(usage.logged,0) <> page.attempt_count OR COALESCE(usage.complete,0) <> page.attempt_count) AS usage_partial
   FROM page `+usageJoin+` LEFT JOIN downstream_api_keys dk ON dk.id = page.downstream_api_key_id
   ORDER BY page.started_at DESC,page.id DESC`, pageArgs...); err != nil {
		h.gatewayRequestLoadError(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items, "total": totals.TotalCount, "page": offset/limit + 1, "pageSize": limit, "summary": totals.gatewayRequestSummary, "coverageStartedAt": totals.Coverage})
}

func (h *statsHandler) gatewayRequestDetail(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if strings.TrimSpace(id) == "" || len(id) > 256 {
		writeError(w, 400, "invalid request ID")
		return
	}
	var entry struct {
		store.GatewayRequest
		DownstreamKeyName *string          `db:"downstream_key_name" json:"downstreamKeyName"`
		KeyOwner          *int64           `db:"key_owner" json:"-"`
		Partial           bool             `json:"partial"`
		Attempts          []map[string]any `json:"attempts"`
	}
	err := h.db.GetContext(r.Context(), &entry, `SELECT gr.*, dk.name AS downstream_key_name, dk.owner_user_id AS key_owner FROM gateway_requests gr LEFT JOIN downstream_api_keys dk ON dk.id=gr.downstream_api_key_id WHERE gr.id = ?`, id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, 404, "request not found")
		return
	}
	if err != nil {
		h.gatewayRequestLoadError(w, r, err)
		return
	}
	attempts, err := queryRowsErr(h.db, `SELECT pl.*, a.username, s.id AS site_id,s.name AS site_name,
		dk.name AS downstream_key_name FROM proxy_logs pl
		LEFT JOIN accounts a ON a.id = pl.account_id LEFT JOIN sites s ON s.id = a.site_id
		LEFT JOIN downstream_api_keys dk ON dk.id = pl.downstream_api_key_id
		WHERE pl.gateway_request_id = ? ORDER BY pl.retry_count,pl.id`, id)
	if err != nil {
		h.gatewayRequestLoadError(w, r, err)
		return
	}
	if attempts == nil {
		attempts = []map[string]any{}
	}
	for _, attempt := range attempts {
		projectProxyAttemptDetail(attempt)
	}
	if entry.OwnerUserID == nil {
		entry.OwnerUserID = entry.KeyOwner
	}
	entry.Partial = len(attempts) != entry.AttemptCount
	entry.Attempts = attempts
	writeJSON(w, 200, entry)
}

func (h *statsHandler) gatewayRequestLoadError(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("gateway request query failed", "error", err)
	writeErrorCodeWithRequest(w, r, 500, ErrorCodeResourceLoadFailed, "failed to load gateway requests")
}

func (h *statsHandler) gatewayRequestOverview(period string, from, to time.Time) (map[string]any, []map[string]any, error) {
	where := gatewayModelInvocationSQL + " AND gr.started_at <= ?"
	args := []any{to.UTC().Format(store.GatewayRequestTimeLayout)}
	if !from.IsZero() {
		where += " AND gr.started_at >= ?"
		args = append(args, from.UTC().Format(store.GatewayRequestTimeLayout))
	}
	var coverage *string
	if err := h.db.Get(&coverage, `SELECT MIN(gr.started_at) FROM gateway_requests gr WHERE `+gatewayModelInvocationSQL); err != nil {
		return nil, nil, err
	}

	bucket := dayBucketSQLExpr(h.db, "gr.started_at")
	if period == "24h" {
		bucket = hourBucketSQLExpr(h.db, "gr.started_at")
	}
	points, err := queryRowsErr(h.db, `SELECT `+bucket+` AS date, `+gatewayRequestAggregateSQL+` FROM gateway_requests gr WHERE `+where+` GROUP BY `+bucket+` ORDER BY date`, args...)
	if err != nil {
		return nil, nil, err
	}
	if points == nil {
		points = []map[string]any{}
	}
	summary := map[string]any{"coverageStartedAt": coverage}
	for _, key := range []string{"totalCount", "completedCount", "failedCount", "cancelledCount", "rejectedCount"} {
		var n int64
		for _, point := range points {
			n += coerceInt64(point[key])
		}
		summary[key] = n
	}
	for _, point := range points {
		point["requests"] = point["totalCount"]
		delete(point, "totalCount")
	}
	return summary, points, nil
}
