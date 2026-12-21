package admin

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/deliciousbuding/metapi-go/store"
	"github.com/go-chi/chi/v5"
)

func seedGatewayRequest(t *testing.T, db *store.DB, id, status, at string) {
	t.Helper()
	model, path, external := "request-model", "/v1/responses", "same-external-id"
	key := int64(42)
	httpStatus := 200
	entry := store.GatewayRequest{ID: id, ExternalRequestID: &external, Transport: "http", TerminalStatus: status, ModelRequested: &model, DownstreamPath: &path, DownstreamAPIKeyID: &key, HTTPStatus: &httpStatus, OutputStarted: status == "output_interrupted", LatencyMs: 101, StartedAt: at, EndedAt: at}
	if err := store.InsertGatewayRequest(context.Background(), db, entry); err != nil {
		t.Fatal(err)
	}
}

func TestRequestAndAttemptDetailObservations(t *testing.T) {
	type observation struct {
		ordinal int
		status  string
		latency any
	}
	for _, dialect := range []struct {
		name  string
		setup func(*testing.T) (*store.DB, chi.Router)
	}{{"sqlite", setupStatsSQLiteTest}, {"postgres", setupStatsPostgresTest}} {
		t.Run(dialect.name, func(t *testing.T) {
			db, router := dialect.setup(t)
			for _, tc := range []struct {
				id   string
				rows []observation
				gap  bool
			}{
				{"success", []observation{{0, "success", float64(24)}}, false},
				{"continuous", []observation{{0, "failed", nil}, {1, "success", float64(0)}}, false},
				{"gap", []observation{{0, "failed", nil}, {2, "success", float64(0)}}, true},
			} {
				t.Run(tc.id, func(t *testing.T) {
					const at = "2026-10-16T00:00:00Z"
					seedGatewayRequest(t, db, tc.id, "completed", at)
					if _, err := db.Exec(`UPDATE gateway_requests SET attempt_count = ? WHERE id = ?`, len(tc.rows), tc.id); err != nil {
						t.Fatal(err)
					}
					var lastID int64
					for _, row := range tc.rows {
						var err error
						lastID, err = execInsertID(db, `INSERT INTO proxy_logs
							(gateway_request_id, retry_count, status, model_requested, latency_ms, created_at)
							VALUES (?, ?, ?, 'request-model', ?, ?)`, tc.id, row.ordinal, row.status, row.latency, at)
						if err != nil {
							t.Fatal(err)
						}
					}
					response := doGet(t, router, "/api/stats/requests/"+tc.id)
					var request struct {
						AttemptCount int
						Partial      *bool
						Attempts     []map[string]any
					}
					if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &request) != nil || request.Partial == nil || *request.Partial || request.AttemptCount != len(tc.rows) || len(request.Attempts) != len(tc.rows) {
						t.Fatalf("request detail: %d %s", response.Code, response.Body.String())
					}
					ra := getRequestAttempts(t, router, lastID)
					siblings := ra["attempts"].([]any)
					if len(siblings) != len(tc.rows) || ra["partial"] != tc.gap {
						t.Fatalf("correlated attempts: %+v", ra)
					}
					for i, want := range tc.rows {
						attempt, sibling := request.Attempts[i], siblings[i].(map[string]any)
						if attempt["retryCount"] != float64(want.ordinal) || sibling["ordinal"] != attempt["retryCount"] || sibling["id"] != attempt["id"] || attempt["status"] != want.status || sibling["status"] != want.status {
							t.Fatalf("attempt %d: request=%v sibling=%v", i, attempt, sibling)
						}
						for view, row := range map[string]map[string]any{"request": attempt, "sibling": sibling} {
							got, present := row["latencyMs"]
							if !present || got != want.latency {
								t.Errorf("%s attempt %d latencyMs=%v (present=%t), want %v", view, i, got, present, want.latency)
							}
						}
					}
				})
			}
		})
	}
}

func TestGatewayRequestsQueries(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*testing.T) (*store.DB, chi.Router)
	}{{"sqlite", setupStatsSQLiteTest}, {"postgres", setupStatsPostgresTest}} {
		t.Run(tc.name, func(t *testing.T) {
			db, r := tc.setup(t)
			at := "2026-10-16T00:00:00.5Z"
			statuses := []string{"completed", "upstream_failed", "output_interrupted", "client_cancelled", "rejected_no_route", "rejected_policy", "gateway_failed"}
			for i, status := range statuses {
				seedGatewayRequest(t, db, "internal-"+strconv.Itoa(i), status, at)
			}
			if _, err := db.Exec("UPDATE gateway_requests SET reason_code = 'protocol_interrupted' WHERE id = 'internal-2'"); err != nil {
				t.Fatal(err)
			}
			for _, data := range []struct {
				id      string
				ordinal int
				status  string
			}{{"internal-0", 0, "failed"}, {"internal-0", 1, "success"}, {"internal-2", 0, "failed"}} {
				if _, err := db.Exec(`INSERT INTO proxy_logs (gateway_request_id,request_id,retry_count,status,created_at) VALUES (?,'same-external-id',?,?,?)`, data.id, data.ordinal, data.status, at); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := db.Exec("UPDATE gateway_requests SET attempt_count = CASE WHEN id = 'internal-0' THEN 2 WHEN id = 'internal-2' THEN 1 ELSE 0 END"); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec("INSERT INTO proxy_logs (request_id,status,created_at) VALUES ('same-external-id','success',?)", at); err != nil {
				t.Fatal(err)
			}
			response := doGet(t, r, "/api/stats/requests?limit=2&offset=1")
			if response.Code != 200 {
				t.Fatal(response.Body.String())
			}
			var body struct {
				Items             []gatewayRequestListItem `json:"items"`
				Total             int
				Summary           gatewayRequestSummary
				CoverageStartedAt *string
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Total != 7 || len(body.Items) != 2 || body.Summary.CompletedCount != 1 || body.Summary.FailedCount != 3 || body.Summary.CancelledCount != 1 || body.Summary.RejectedCount != 2 || body.CoverageStartedAt == nil {
				t.Fatalf("wrong filtered/terminal summary: %s", response.Body.String())
			}
			if _, err := db.Exec(`UPDATE proxy_logs SET conversion_details='invalid-json',stream_timing='[]' WHERE gateway_request_id='internal-0' AND retry_count=1`); err != nil {
				t.Fatal(err)
			}
			response = doGet(t, r, "/api/stats/requests/internal-0")
			if response.Code != 200 {
				t.Fatal(response.Body.String())
			}
			var detail struct {
				store.GatewayRequest
				Attempts []map[string]any
			}
			if err := json.Unmarshal(response.Body.Bytes(), &detail); err != nil {
				t.Fatal(err)
			}
			if detail.AttemptCount != 2 || detail.Attempts[0]["retryCount"] != float64(0) || detail.Attempts[1]["status"] != "success" {
				t.Fatalf("external IDs conflated requests: %s", response.Body.String())
			}
			for _, attempt := range detail.Attempts {
				for _, key := range []string{"conversion", "streamTiming"} {
					if value, ok := attempt[key]; !ok || value != nil {
						t.Fatal(key, attempt)
					}
				}
			}
			// The compatible attempt-detail API must not merge independent turns
			// either, even though all four seeded attempts share one external ID.
			logID := int64(detail.Attempts[0]["id"].(float64))
			legacyDetail := getRequestAttempts(t, r, logID)
			if attempts := legacyDetail["attempts"].([]any); len(attempts) != 2 {
				t.Fatalf("legacy detail conflated internal requests: %+v", legacyDetail)
			}
			response = doGet(t, r, "/api/stats/requests/internal-4")
			if err := json.Unmarshal(response.Body.Bytes(), &detail); err != nil {
				t.Fatal(err)
			}
			if response.Code != 200 || detail.AttemptCount != 0 || detail.TerminalStatus != "rejected_no_route" || len(detail.Attempts) != 0 {
				t.Fatalf("zero-dispatch invisible: %s", response.Body.String())
			}
			// The installed gateway can generate a correlation ID that exists
			// on attempts, but is neither the internal nor the client ID.
			if _, err := db.Exec(`UPDATE proxy_logs SET request_id = 'req-fixture-header' WHERE gateway_request_id = 'internal-2'`); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`INSERT INTO proxy_logs (gateway_request_id,request_id,retry_count,status,created_at)
				VALUES ('internal-2','req-fixture-header',1,'failed',?)`, at); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`UPDATE gateway_requests SET attempt_count = 2 WHERE id = 'internal-2'`); err != nil {
				t.Fatal(err)
			}
			for _, query := range []string{
				"status=output_interrupted",
				"search=internal-2",
				"search=req-fixture-header",
				"search=PROTOCOL_INTERRUPTED",
				"search=%5F",
				"search=request-model&status=output_interrupted&downstreamKeyId=42",
				"from=" + url.QueryEscape("2026-10-16T08:00:00+08:00") + "&to=2026-10-16T00:00:00.6Z&status=output_interrupted",
			} {
				response = doGet(t, r, "/api/stats/requests?"+query)
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if response.Code != 200 || body.Total != 1 || body.Summary.FailedCount != 1 || len(body.Items) != 1 || body.Items[0].HTTPStatus == nil || *body.Items[0].HTTPStatus != 200 || !body.Items[0].OutputStarted {
					t.Fatalf("query %s: %s", query, response.Body.String())
				}
			}
			for _, query := range []string{"search=%25", "search=req-fixture", "downstreamKeyId=43", "from=2026-10-16T00:00:00.6Z"} {
				response = doGet(t, r, "/api/stats/requests?"+query)
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if response.Code != 200 || body.Total != 0 || body.Summary.TotalCount != 0 || len(body.Items) != 0 {
					t.Fatalf("literal/empty filter %s: %s", query, response.Body.String())
				}
			}
			if response := doGet(t, r, "/api/stats/requests/absent"); response.Code != 404 {
				t.Fatalf("missing request: %d", response.Code)
			}
			for _, query := range []string{"limit=0", "limit=101", "limit=x", "offset=-1", "status=success", "downstreamKeyId=0", "downstreamKeyId=bad", "from=bad", "to=bad", "from=2026-10-17T00:00:00Z&to=2026-10-16T00:00:00Z"} {
				if response := doGet(t, r, "/api/stats/requests?"+query); response.Code != 400 {
					t.Fatalf("invalid query %s: %d %s", query, response.Code, response.Body.String())
				}
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{"/api/stats/requests", "/api/stats/requests/internal-0"} {
				if response := doGet(t, r, path); response.Code != 500 {
					t.Fatalf("read failure hidden: %d", response.Code)
				}
			}
		})
	}
}

func TestGatewayRequestsOverviewWindowsAndEmpty(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*testing.T) (*store.DB, chi.Router)
	}{{"sqlite", setupStatsSQLiteTest}, {"postgres", setupStatsPostgresTest}} {
		t.Run(tc.name, func(t *testing.T) {
			db, r := tc.setup(t)
			response := doGet(t, r, "/api/stats/requests")
			var empty map[string]any
			if err := json.Unmarshal(response.Body.Bytes(), &empty); err != nil {
				t.Fatal(err)
			}
			if empty["coverageStartedAt"] != nil || len(empty["items"].([]any)) != 0 {
				t.Fatalf("invented coverage: %v", empty)
			}
			now := time.Now().UTC()
			for i, days := range []int{0, 3, 20, 120} {
				seedGatewayRequest(t, db, "window-"+strconv.Itoa(i), "rejected_no_route", now.AddDate(0, 0, -days).Format(time.RFC3339Nano))
			}
			seedGatewayRequest(t, db, "future", "completed", now.Add(time.Hour).Format(time.RFC3339Nano))
			for _, tc := range []struct {
				period string
				count  float64
			}{{"24h", 1}, {"7d", 2}, {"30d", 3}, {"all", 4}} {
				response := doGet(t, r, "/api/stats/overview?period="+tc.period)
				var body map[string]any
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if response.Code != 200 {
					t.Fatal(response.Body.String())
				}
				summary := body["gatewayRequestSummary"].(map[string]any)
				if summary["totalCount"] != tc.count || summary["rejectedCount"] != tc.count || summary["coverageStartedAt"] == nil {
					t.Fatalf("wrong real request window: %s", response.Body.String())
				}
				if body["requestSummary"].(map[string]any)["totalCount"] != float64(0) {
					t.Fatal("new terminals mixed with legacy last-attempt inference")
				}
				var total float64
				for _, raw := range body["gatewayRequestPoints"].([]any) {
					point := raw.(map[string]any)
					total += point["requests"].(float64)
					if point["rejectedCount"] != point["requests"] {
						t.Fatal("point outcome mismatch")
					}
				}
				if total != tc.count {
					t.Fatal("request summary/trend window mismatch")
				}
			}
		})
	}
}

func TestGatewayRequestAttemptReadFailureIsNotEmptySuccess(t *testing.T) {
	db, r := setupStatsSQLiteTest(t)
	seedGatewayRequest(t, db, "request", "completed", "2026-10-16T00:00:00Z")
	if _, err := db.Exec("DROP TABLE proxy_logs"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/stats/requests/request"} {
		response := doGet(t, r, path)
		if response.Code != 500 {
			t.Fatalf("attempt query error hidden as empty: %d %s", response.Code, response.Body.String())
		}
	}
}

func TestGatewayRequestPendingOrLostAttemptIsPartial(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*testing.T) (*store.DB, chi.Router)
	}{{"sqlite", setupStatsSQLiteTest}, {"postgres", setupStatsPostgresTest}} {
		t.Run(tc.name, func(t *testing.T) {
			db, r := tc.setup(t)
			seedGatewayRequest(t, db, "pending", "completed", "2026-10-16T00:00:00Z")
			if _, err := db.Exec("UPDATE gateway_requests SET attempt_count = 2 WHERE id = 'pending'"); err != nil {
				t.Fatal(err)
			}
			var detail struct {
				store.GatewayRequest
				Partial  bool
				Attempts []map[string]any
			}
			for persisted := 0; persisted <= 2; persisted++ {
				response := doGet(t, r, "/api/stats/requests/pending")
				if err := json.Unmarshal(response.Body.Bytes(), &detail); err != nil {
					t.Fatal(err)
				}
				if response.Code != 200 || detail.AttemptCount != 2 || len(detail.Attempts) != persisted || detail.Partial != (persisted != 2) {
					t.Fatalf("async/lost attempts presented as zero dispatch: %s", response.Body.String())
				}
				if persisted < 2 {
					if _, err := db.Exec("INSERT INTO proxy_logs (gateway_request_id,retry_count) VALUES ('pending',?)", persisted); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
}

func TestGatewayRequestsSeparateUsageAndAccess(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*testing.T) (*store.DB, chi.Router)
	}{{"sqlite", setupStatsSQLiteTest}, {"postgres", setupStatsPostgresTest}} {
		t.Run(tc.name, func(t *testing.T) {
			db, r := tc.setup(t)
			now := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)
			for _, input := range []struct {
				id, path, model string
			}{
				{"call", "/v1/responses", "model"},
				{"denied-call", "/v1/embeddings", "model"},
				{"directory", "/v1/models", ""},
				{"file", "/v1/files", "model"},
				{"video-query", "/v1/videos/{id}", "model"},
				{"video-remix", "/v1/videos/{id}/remix", "model"},
				{"count", "/v1/messages/count_tokens", "model"},
				{"unidentified", "/v1/responses", ""},
			} {
				entry := store.GatewayRequest{
					ID: input.id, Transport: "http", ModelRequested: &input.model,
					DownstreamPath: &input.path, TerminalStatus: "rejected_policy",
					StartedAt: now, EndedAt: now,
				}
				if input.id == "call" {
					entry.TerminalStatus, entry.AttemptCount = "completed", 2
				}
				if err := store.InsertGatewayRequest(context.Background(), db, entry); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := db.Exec(`INSERT INTO proxy_logs (gateway_request_id,total_tokens,estimated_cost) VALUES ('directory',9999,99)`); err != nil {
				t.Fatal(err)
			}
			for _, input := range []struct {
				ordinal int
				cost    float64
			}{{0, 0.01}, {1, 0.02}} {
				if _, err := db.Exec(db.Rebind(`INSERT INTO proxy_logs
					(gateway_request_id,retry_count,prompt_tokens,completion_tokens,total_tokens,estimated_cost)
					VALUES ('call',?,10,2,12,?)`), input.ordinal, input.cost); err != nil {
					t.Fatal(err)
				}
			}
			var body struct {
				Items   []gatewayRequestListItem
				Total   int
				Summary gatewayRequestSummary
			}
			for _, input := range []struct {
				query string
				count int
			}{{"kind=usage", 3}, {"kind=access", 5}, {"kind=access&search=models", 1}, {"kind=usage&search=directory", 0}} {
				out := doGet(t, r, "/api/stats/requests?"+input.query)
				if err := json.Unmarshal(out.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if out.Code != 200 || body.Total != input.count || body.Summary.TotalCount != int64(input.count) {
					t.Fatalf("scope %s: %s", input.query, out.Body.String())
				}
			}
			out := doGet(t, r, "/api/stats/requests?kind=usage&search=call")
			if err := json.Unmarshal(out.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			for _, item := range body.Items {
				if item.ID != "call" {
					continue
				}
				if item.PromptTokens == nil || *item.PromptTokens != 20 ||
					item.TotalTokens == nil || *item.TotalTokens != 24 ||
					item.EstimatedCost == nil || *item.EstimatedCost < 0.029 || *item.EstimatedCost > 0.031 || item.UsagePartial {
					t.Fatalf("retry usage not preserved: %+v", item)
				}
			}
			if _, err := db.Exec("UPDATE proxy_logs SET total_tokens=NULL, estimated_cost=NULL WHERE gateway_request_id='call' AND retry_count=0"); err != nil {
				t.Fatal(err)
			}
			out = doGet(t, r, "/api/stats/requests?kind=usage&search=call&status=completed")
			if err := json.Unmarshal(out.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if len(body.Items) != 1 || !body.Items[0].UsagePartial || *body.Items[0].TotalTokens != 12 {
				t.Fatalf("unknown usage silently became zero: %s", out.Body.String())
			}
			out = doGet(t, r, "/api/stats/overview?period=24h")
			var overview struct {
				Summary gatewayRequestSummary `json:"gatewayRequestSummary"`
				Usage   struct {
					TotalTokens int64   `json:"totalTokensAll"`
					Cost        float64 `json:"totalCost"`
				} `json:"summary"`
			}
			if err := json.Unmarshal(out.Body.Bytes(), &overview); err != nil {
				t.Fatal(err)
			}
			if overview.Summary.TotalCount != 3 || overview.Summary.CompletedCount != 1 {
				t.Fatalf("ordinary API access polluted model metrics: %s", out.Body.String())
			}
			if overview.Usage.Cost > 0.03 || overview.Usage.TotalTokens >= 9999 {
				t.Fatalf("API access polluted usage totals: %s", out.Body.String())
			}
			if doGet(t, r, "/api/stats/requests?kind=invalid").Code != 400 {
				t.Fatal("unknown scope accepted")
			}
		})
	}
}

func TestGatewayRequestDetailKeyOwner(t *testing.T) {
	bothStatsDatabases(t, func(t *testing.T, db *store.DB, r chi.Router) {
		seedGatewayRequest(t, db, "historic", "completed", time.Now().UTC().Format(time.RFC3339))
		get := func() map[string]any { return catalogCall(t, r, "GET", "/api/stats/requests/historic", nil, 200) }
		if v := get(); v["downstreamKeyName"] != nil || v["ownerUserId"] != nil {
			t.Fatal(v)
		}
		mustExec(t, db, `INSERT INTO downstream_api_keys (id,name,key,key_owner_type,owner_user_id) VALUES (42,'example','synthetic-key','user',7)`)
		if v := get(); v["downstreamKeyName"] != "example" || v["ownerUserId"] != float64(7) {
			t.Fatal(v)
		}
		mustExec(t, db, `UPDATE gateway_requests SET owner_user_id=11 WHERE id='historic'`)
		if v := get(); v["ownerUserId"] != float64(11) {
			t.Fatal(v)
		}
	})
}
