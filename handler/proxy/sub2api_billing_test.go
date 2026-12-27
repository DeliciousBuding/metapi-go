package proxyhandler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/deliciousbuding/metapi-go/auth"
	"github.com/deliciousbuding/metapi-go/platform"
	"github.com/deliciousbuding/metapi-go/proxy"
	"github.com/deliciousbuding/metapi-go/routing"
	"github.com/deliciousbuding/metapi-go/store"
)

const sub2APIFixtureRow = `{"id":%d,"model":"provider-model","request_id":"client:%s","api_key":{"key":"fixture-site-key"},"created_at":"%s","input_tokens":13,"output_tokens":5,"cache_read_tokens":1000,"cache_creation_tokens":4,"total_cost":6,"actual_cost":%s}`

func TestSub2APIBillingSettlement(t *testing.T) {
	const wire = `{"input_tokens":1017,"output_tokens":5,"total_tokens":1022}`
	for _, tc := range []struct {
		name, cost, usage, wantSource string
		stream, delayed               bool
	}{
		{"discount", "0.000123", wire, "upstream", false, false},
		{"delayed-free", "0", wire, "upstream", true, true},
		{"absent-cost", "null", wire, "upstream", false, false},
		{"missing-usage", "0.015", "null", "self-log", true, false},
		{"reported-zero", "0.015", `{"input_tokens":0,"output_tokens":0}`, "upstream", false, false},
		{"zero-read", "0.015", `{"input_tokens":1017,"output_tokens":5,"input_tokens_details":{"cached_tokens":0}}`, "upstream", true, false},
		{"zero-write", "0.015", `{"input_tokens":1017,"output_tokens":5,"cache_creation_input_tokens":0}`, "upstream", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var lookups atomic.Int32
			downstreamDone := make(chan struct{})
			panelStarted := make(chan struct{}, 1)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/usage":
					if r.Header.Get("Authorization") != "Bearer fixture-session" || r.URL.Query().Get("model") != "provider-model" {
						t.Error("lookup lost session or routed model")
					}
					if lookups.Add(1) == 1 {
						panelStarted <- struct{}{}
						select {
						case <-downstreamDone:
						case <-r.Context().Done():
							t.Error("panel read blocked downstream completion")
							return
						}
						if tc.delayed {
							fmt.Fprint(w, `{"code":0,"data":{"items":[]}}`)
							return
						}
					}
					row := fmt.Sprintf(sub2APIFixtureRow, 41, "upstream-id", time.Now().UTC().Format(time.RFC3339Nano), tc.cost)
					fmt.Fprintf(w, `{"code":0,"data":{"items":[%s]}}`, row)
				case "/v1/responses", "/v1/responses/compact":
					if r.Header.Get("Authorization") != "Bearer fixture-site-key" {
						t.Error("model call used wrong identity")
					}
					w.Header().Set("X-Client-Request-ID", "upstream-id")
					if tc.stream {
						w.Header().Set("Content-Type", "text/event-stream")
						fmt.Fprintf(w, "event: response.completed\ndata: "+`{"type":"response.completed","response":{"id":"resp_fixture","model":"provider-model","status":"completed","output":[],"usage":%s}}`+"\n\n", tc.usage)
					} else {
						w.Header().Set("Content-Type", "application/json")
						fmt.Fprintf(w, `{"id":"resp_fixture","object":"response.compaction","output":[{"type":"compaction","encrypted_content":"opaque"}],"usage":%s}`, tc.usage)
					}
				default:
					t.Errorf("unexpected upstream path %s", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer upstream.Close()
			db := installSiteNativeFixture(t, "sub2api", upstream.URL, "provider-model", "", false)
			videoExec(t, db, `UPDATE accounts SET access_token='fixture-session',extra_config='{"credentialMode":"session"}'`)
			keyID := insertWSAdmissionKey(t, db, "synthetic-client-key", nil, 0, nil, 0)
			persisted := make(chan error, 1)
			getUpstreamConfig().LogProxy = func(ctx context.Context, entry proxy.ProxyLogEntry) error {
				err := InsertProxyLog(ctx, db, entry)
				persisted <- err
				return err
			}
			path := "/v1/responses/compact"
			users := store.NewGatewayUserStore(db)
			var userID int64
			if tc.stream {
				path = "/v1/responses"
				user, err := users.CreateUser(t.Context(), "fixture", "", 0, true)
				if err != nil {
					t.Fatal(err)
				}
				userID = user.ID
				if _, err := users.SetUserBudget(t.Context(), userID, 1, false); err != nil {
					t.Fatal(err)
				}
				if err := users.GrantUserGroupRoute(t.Context(), user.GroupID, 1); err != nil {
					t.Fatal(err)
				}
				videoExec(t, db, `UPDATE downstream_api_keys SET key_owner_type='user',owner_user_id=? WHERE id=?`, userID, keyID)
			}
			h := RequestLifecycle(db)(auth.ProxyAuth(db)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				HandleResponses(w, r, path)
			})))
			gateway := httptest.NewUnstartedServer(h)
			if tc.name == "zero-write" {
				gateway.EnableHTTP2 = true
				gateway.StartTLS()
			} else {
				gateway.Start()
			}
			defer gateway.Close()
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, gateway.URL+path, strings.NewReader(fmt.Sprintf(`{"model":"client-alias","input":"hello","stream":%t}`, tc.stream)))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer synthetic-client-key")
			req.Header.Set("X-Client-Request-ID", "untrusted-client-id")
			res, err := gateway.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			rawResponse, err := io.ReadAll(res.Body)
			res.Body.Close()
			if err != nil || res.StatusCode != 200 || !strings.Contains(string(rawResponse), "resp_fixture") || strings.Contains(string(rawResponse), "actual_cost") {
				t.Fatalf("response status=%d body=%s err=%v", res.StatusCode, rawResponse, err)
			}
			if gateway.EnableHTTP2 && res.ProtoMajor != 2 {
				t.Fatal("HTTP/2 fixture did not negotiate HTTP/2")
			}
			select {
			case <-panelStarted:
			case <-time.After(2 * time.Second):
				t.Fatal("no billing lookup")
			}
			var settled int
			if err := db.Get(&settled, `SELECT COUNT(*) FROM downstream_quota_usage WHERE key_id=?`, keyID); err != nil || settled != 1 {
				t.Errorf("quota events before panel reply=%d err=%v", settled, err)
			}
			wireUsage := ParseUsageFromBody([]byte(`{"usage":` + tc.usage + `}`))
			estimate := EstimateBillingCostFromUsage("client-alias", "sub2api", wireUsage).EstimatedCost
			if got := readUsedCost(t, db, keyID); got != estimate {
				t.Errorf("used_cost before panel reply=%g want %g", got, estimate)
			}
			if err := db.Get(&settled, `SELECT COUNT(*) FROM gateway_requests WHERE terminal_status='completed' AND attempt_count=1`); err != nil || settled != 1 {
				t.Errorf("gateway terminal before panel reply=%d err=%v", settled, err)
			}
			if tc.stream {
				budget, err := users.GetUserBudget(t.Context(), userID)
				if err != nil || (!budget.Frozen && budget.Reserved != 0) || budget.Frozen != (tc.usage == "null") {
					t.Errorf("unsettled user budget before panel reply %+v err=%v", budget, err)
				}
			}
			close(downstreamDone)
			select {
			case err := <-persisted:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("missing upstream observation")
			}
			wantReads := int32(1)
			if tc.delayed {
				wantReads++
			}
			if lookups.Load() != wantReads {
				t.Fatalf("got %d panel reads, want %d", lookups.Load(), wantReads)
			}
			wantCost, wantTokens := estimate, wireUsage.TotalTokens
			matched := tc.name == "discount" || tc.name == "delayed-free" || tc.name == "missing-usage"
			if matched {
				if err := json.Unmarshal([]byte(tc.cost), &wantCost); err != nil {
					t.Fatal(err)
				}
				wantTokens = 1022
			}
			var logged, channelCost float64
			var tokens, successes, logLatency, channelLatency int64
			var raw string
			if err := db.QueryRow(`SELECT estimated_cost,total_tokens,billing_details,latency_ms FROM proxy_logs WHERE downstream_api_key_id=?`, keyID).Scan(&logged, &tokens, &raw, &logLatency); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(`SELECT success_count,total_cost,total_latency_ms FROM route_channels`).Scan(&successes, &channelCost, &channelLatency); err != nil {
				t.Fatal(err)
			}
			var gatewayLatency int64
			if err := db.Get(&gatewayLatency, `SELECT latency_ms FROM gateway_requests`); err != nil || channelLatency != logLatency || logLatency > gatewayLatency {
				t.Fatalf("timing changed after response: log=%d channel=%d request=%d err=%v", logLatency, channelLatency, gatewayLatency, err)
			}
			if logged != wantCost || channelCost != wantCost || tokens != wantTokens || successes != 1 {
				t.Fatalf("log=%g tokens=%d channel=%g successes=%d want cost=%g tokens=%d", logged, tokens, channelCost, successes, wantCost, wantTokens)
			}
			var details struct {
				Source string `json:"usage_source"`
				Usage  struct {
					Read  int64 `json:"cache_read_tokens"`
					Input int64 `json:"billable_prompt_tokens"`
				}
				Pricing   struct{ Source string }
				Breakdown struct {
					Total float64 `json:"total_cost"`
				}
			}
			if json.Unmarshal([]byte(raw), &details) != nil || details.Source != tc.wantSource || details.Breakdown.Total != wantCost ||
				(details.Pricing.Source == "sub2api_actual_cost") != matched || matched && (details.Usage.Read != 1000 || details.Usage.Input != 13) {
				t.Fatalf("unexpected billing metadata %+v", details)
			}
			for _, secret := range []string{"fixture-session", "fixture-site-key", "upstream-id"} {
				if strings.Contains(raw, secret) {
					t.Fatal("private panel fields stored")
				}
			}
			var quotaCost sql.NullFloat64
			var quotaTokens sql.NullInt64
			var events int
			if err := db.QueryRow(`SELECT COUNT(*),SUM(cost),SUM(total_tokens) FROM downstream_quota_usage WHERE key_id=?`, keyID).Scan(&events, &quotaCost, &quotaTokens); err != nil {
				t.Fatal(err)
			}
			if events != 1 || quotaCost.Valid != wireUsage.Found || quotaTokens.Valid != wireUsage.Found ||
				quotaTokens.Int64 != wireUsage.TotalTokens || quotaCost.Float64 != estimate || readUsedCost(t, db, keyID) != estimate {
				t.Fatalf("downstream accounting changed: events=%d tokens=%v quota=%v used=%g want estimate=%g", events, quotaTokens, quotaCost, readUsedCost(t, db, keyID), estimate)
			}
			if tc.stream {
				budget, err := users.GetUserBudget(t.Context(), userID)
				if err != nil || budget.Frozen != !wireUsage.Found || budget.Used != float64(wireUsage.TotalTokens)/1e6 {
					t.Fatalf("user must settle solely from wire usage: %+v err=%v", budget, err)
				}
			}
		})
	}
}

func sub2APIFixtureReply(baseURL, clientID string) endpointReply {
	s := &routing.SelectedChannel{
		Site:       store.Site{ID: 1, URL: baseURL, Platform: "sub2api"},
		Account:    store.Account{SiteID: 1, AccessToken: "fixture-session"},
		TokenValue: "fixture-site-key",
	}
	reply := endpointReply{response: &http.Response{Header: http.Header{}}}
	reply.selected, reply.upstreamModel = s, "provider-model"
	reply.response.Header.Set("X-Client-Request-ID", clientID)
	return reply
}

func TestSub2APIBillingConcurrentClaims(t *testing.T) {
	timestamp := time.Now().UTC().Format(time.RFC3339Nano)
	paid := fmt.Sprintf(sub2APIFixtureRow, 81, "paid", timestamp, "0.123")
	free := fmt.Sprintf(sub2APIFixtureRow, 82, "free", timestamp, "0")
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"code":0,"data":{"items":[%s,%s]}}`, free, paid)
	}))
	defer up.Close()
	usage := ParsedUsage{Found: true, PromptTokens: 1017, CompletionTokens: 5, TotalTokens: 1022}
	var wg sync.WaitGroup
	var accepted atomic.Int32
	for _, id := range []string{"paid", "free", "paid", "free", "other"} {
		wg.Go(func() {
			charge := sub2APIFixtureReply(up.URL, id).sub2APIBilling(t.Context(), usage).charge(t.Context())
			if charge == nil {
				return
			}
			if id == "paid" && charge.ActualCost != 0.123 || id == "free" && charge.ActualCost != 0 || id == "other" {
				t.Errorf("wrong charge for %s: %g", id, charge.ActualCost)
			}
			accepted.Add(1)
		})
	}
	wg.Wait()
	if accepted.Load() != 2 {
		t.Fatalf("accepted %d charges, want exactly two", accepted.Load())
	}
}

func TestSub2APIBillingUsageBoundaries(t *testing.T) {
	now := time.Now()
	row := &platform.Sub2APICharge{CreatedAt: now.Add(-sub2APIClockSkew), Input: 10, Output: 5, CacheRead: 2, CacheCreation: 7}
	usage := ParsedUsage{Found: true, PromptTokens: 19, CompletionTokens: 5, TotalTokens: 24, CacheReadTokens: 2, CacheCreationTokens: 7}
	if !matchesSub2APIUsage(row, usage, now) || matchesSub2APIUsage(row, usage, now.Add(time.Millisecond)) {
		t.Fatal("completion window boundary")
	}
	for _, mismatch := range []ParsedUsage{
		{Found: true, PromptTokens: 20, CompletionTokens: 4, TotalTokens: 24},
		{Found: true, PromptTokens: 19, CompletionTokens: 5, TotalTokens: 24, CacheReadTokens: 7, CacheCreationTokens: 2},
		{Found: true, PromptTokens: 19, CompletionTokens: 5, TotalTokens: 25},
		{Found: true},
	} {
		if matchesSub2APIUsage(row, mismatch, now) {
			t.Errorf("mismatch accepted %+v", mismatch)
		}
	}
}

func TestSub2APIBillingCacheZeroAcrossFrames(t *testing.T) {
	now := time.Now()
	row := &platform.Sub2APICharge{CreatedAt: now, Input: 10, Output: 5, CacheRead: 2, CacheCreation: 7}
	for _, fields := range []string{
		`"cache_read_input_tokens":0`, `"cache_creation_input_tokens":0`,
		`"input_tokens_details":{"cached_tokens":0}`, `"prompt_tokens_details":{"cache_write_tokens":0}`,
		`"cachedContentTokenCount":0`, `"cache_creation":{"ephemeral_5m_input_tokens":0}`,
	} {
		usage := ParseUsageFromSSEEvents([]SseEvent{
			{Data: `{"message":{"usage":{"input_tokens":19,` + fields + `}}}`},
			{Data: `{"usage":{"output_tokens":5}}`},
		})
		if usage.TotalTokens != 24 || matchesSub2APIUsage(row, usage, now) {
			t.Errorf("explicit cache zero was lost across frames for %s", fields)
		}
	}
}

func TestSub2APIBillingInterruptedResponse(t *testing.T) {
	for _, tc := range []struct {
		name   string
		writer http.ResponseWriter
	}{
		{"write", &failedLifecycleWriter{header: make(http.Header)}},
		{"flush", &flushErrorWriter{header: make(http.Header)}},
		{"stream-write", &failedLifecycleWriter{header: make(http.Header)}},
		{"upstream-error", httptest.NewRecorder()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reads atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/usage" {
					reads.Add(1)
					w.WriteHeader(http.StatusForbidden)
					return
				}
				w.Header().Set("X-Client-Request-ID", "interrupted")
				if tc.name == "upstream-error" {
					http.Error(w, `{"error":{"message":"bad request"}}`, 400)
					return
				}
				if tc.name == "stream-write" {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, "event: response.completed\ndata: "+`{"type":"response.completed","response":{"status":"completed","output":[],"usage":{"input_tokens":12,"output_tokens":5}}}`+"\n\n")
					return
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{"id":"resp_fixture","object":"response.compaction","output":[{"type":"compaction","encrypted_content":"opaque"}],"usage":{"input_tokens":12,"output_tokens":5}}`)
			}))
			defer up.Close()
			db := installSiteNativeFixture(t, "sub2api", up.URL, "provider-model", "", false)
			videoExec(t, db, `UPDATE accounts SET access_token='fixture-session',extra_config='{"credentialMode":"session"}'`)
			id := insertWSAdmissionKey(t, db, "fixture-client", nil, 0, nil, 0)
			getUpstreamConfig().LogProxy = defaultLogProxyWriter
			path := "/v1/responses/compact"
			if tc.name == "stream-write" {
				path = "/v1/responses"
			}
			h := RequestLifecycle(db)(auth.ProxyAuth(db)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				HandleResponses(w, r, path)
			})))
			r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(fmt.Sprintf(`{"model":"client-alias","input":"hello","stream":%t}`, tc.name == "stream-write")))
			r.Header.Set("Authorization", "Bearer fixture-client")
			h.ServeHTTP(tc.writer, r)
			var terminal string
			if err := db.Get(&terminal, `SELECT terminal_status FROM gateway_requests`); err != nil || reads.Load() != 0 {
				t.Fatalf("panel reads=%d err=%v", reads.Load(), err)
			}
			var events int
			if err := db.Get(&events, `SELECT COUNT(*) FROM downstream_quota_usage WHERE key_id=?`, id); err != nil {
				t.Fatal(err)
			}
			if tc.name == "upstream-error" {
				if terminal != "upstream_failed" || events != 0 || readUsedCost(t, db, id) != 0 {
					t.Fatalf("upstream rejection terminal=%s quota=%d", terminal, events)
				}
				return
			}
			var logs, successes int
			var logged, channel float64
			if err := db.QueryRow(`SELECT COUNT(*),SUM(estimated_cost) FROM proxy_logs WHERE status='success'`).Scan(&logs, &logged); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(`SELECT success_count,total_cost FROM route_channels`).Scan(&successes, &channel); err != nil {
				t.Fatal(err)
			}
			if terminal != "output_interrupted" || events != 1 || logs != 1 || successes != 1 ||
				logged <= 0 || channel != logged || readUsedCost(t, db, id) != logged {
				t.Fatalf("terminal=%s events=%d logs=%d successes=%d logged=%g channel=%g", terminal, events, logs, successes, logged, channel)
			}
		})
	}
}

func TestSub2APIBillingSaturatedFallback(t *testing.T) {
	if err := sub2APISlots.Acquire(t.Context(), sub2APIWorkers); err != nil {
		t.Fatal(err)
	}
	defer sub2APISlots.Release(sub2APIWorkers)
	var lookups, logs atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lookups.Add(1)
		w.WriteHeader(500)
	}))
	defer up.Close()
	router := &upstreamTestRouter{}
	reply := sub2APIFixtureReply(up.URL, "saturated")
	reply.effectiveStream = true
	reply.cfg = &UpstreamConfig{Router: router, LogProxy: func(_ context.Context, entry proxy.ProxyLogEntry) error {
		if entry.EstimatedCost != 0.5 || entry.LatencyMs != 45 {
			t.Errorf("unexpected fallback cost=%g latency=%d", entry.EstimatedCost, entry.LatencyMs)
		}
		logs.Add(1)
		return nil
	}}
	b := reply.sub2APIBilling(t.Context(), ParsedUsage{})
	b.entry = proxy.ProxyLogEntry{EstimatedCost: 0.5, LatencyMs: 45}
	b.finish(t.Context(), true, true)
	if lookups.Load() != 0 || logs.Load() != 1 || len(router.successes) != 1 || router.successes[0].cost != 0.5 || router.successes[0].latencyMs != 45 {
		t.Fatalf("lookups=%d logs=%d successes=%+v", lookups.Load(), logs.Load(), router.successes)
	}
}

func TestSub2APIBillingLookupGuardsAndDeadline(t *testing.T) {
	var reads atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
			t.Error("lookup was not canceled")
		}
	}))
	defer up.Close()
	for _, mutate := range []func(*endpointReply){
		func(r *endpointReply) { r.selected.Direct = &store.DirectUpstreamCandidate{} },
		func(r *endpointReply) { r.selected.Site.Platform = "openai" },
		func(r *endpointReply) { r.selected.Account.SiteID++ },
		func(r *endpointReply) { r.selected.Account.AccessToken = r.selected.TokenValue },
		func(r *endpointReply) { r.selected.Account.ExtraConfig = strPtrOrEmpty(`{"credentialMode":"apikey"}`) },
		func(r *endpointReply) { r.response.Header.Del("X-Client-Request-ID") },
		func(r *endpointReply) { r.response.Header.Add("X-Client-Request-ID", "other") },
		func(r *endpointReply) { r.upstreamModel = "" },
	} {
		reply := sub2APIFixtureReply(up.URL, "sample")
		mutate(&reply)
		if reply.sub2APIBilling(t.Context(), ParsedUsage{}) != nil || reads.Load() != 0 {
			t.Fatal("untrusted lookup dispatched")
		}
	}
	reply := sub2APIFixtureReply(up.URL, "sample")
	reply.effectiveStream = true
	start := time.Now()
	if reply.sub2APIBilling(t.Context(), ParsedUsage{}).charge(t.Context()) != nil || reads.Load() != 1 || time.Since(start) > time.Second {
		t.Fatalf("unbounded or retried timeout: reads=%d elapsed=%v", reads.Load(), time.Since(start))
	}
}
