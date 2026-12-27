package admin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCheckinManagementOnlyRetriesFailed(t *testing.T) {
	db, r, _ := setupCheckinRoutesTest(t)
	var submit, reads atomic.Int32
	var available atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.Method + " " + req.URL.Path {
		case "GET /api/user/self":
			fmt.Fprint(w, `{"success":true,"data":{"username":"demo","id":43,"quota":900}}`)
		case "GET /api/user/checkin":
			reads.Add(1)
			if !available.Load() {
				http.Error(w, "down", 503)
				return
			}
			fmt.Fprintf(w, `{"success":true,"data":{"stats":{"checked_in_today":%t,"records":[],"total_checkins":1,"total_quota":1000}}}`, submit.Load() == 1)
		case "POST /api/user/checkin":
			submit.Add(1)
			fmt.Fprint(w, `{"success":true,"data":{"quota_awarded":1000}}`)
		default:
			http.NotFound(w, req)
		}
	}))
	defer upstream.Close()
	id := insertCheckinRouteAccount(t, db, insertCheckinRouteSite(t, db, upstream.URL), true)
	var other atomic.Int32
	idle := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { other.Add(1); http.NotFound(w, r) }))
	defer idle.Close()
	insertCheckinRouteAccount(t, db, insertCheckinRouteSite(t, db, idle.URL), true)
	query := func() map[string]any {
		t.Helper()
		resp := doGet(t, r, "/api/checkin/accounts")
		if resp.Code != 200 || strings.Contains(resp.Body.String(), "session-token") || strings.Contains(resp.Body.String(), "Binding") {
			t.Fatalf("overview http=%d or credential disclosure", resp.Code)
		}
		var view struct{ Items []map[string]any }
		if err := json.Unmarshal(resp.Body.Bytes(), &view); err != nil {
			t.Fatal(err)
		}
		for _, a := range view.Items {
			if a["accountId"] == float64(id) {
				return a
			}
		}
		t.Fatal("account missing")
		return nil
	}
	if query()["status"] != "unknown" || reads.Load() != 0 {
		t.Fatal("overview touched upstream or fabricated eligibility")
	}
	resp := doPostJSON(t, r, "/api/checkin/trigger/"+itoa(id), nil)
	if resp.Code != 200 || query()["canRetry"] != true || reads.Load() != 1 || submit.Load() != 0 {
		t.Fatalf("failed read: %s %+v", resp.Body.String(), query())
	}
	a := query()
	if time.Now().UTC().Hour() < 23 && a["nextRetry"].(float64) <= float64(time.Now().Unix()) {
		t.Fatalf("no backoff: %+v", a)
	}
	available.Store(true)
	for i := 1; i >= 0; i-- {
		resp = doPostJSON(t, r, "/api/checkin/retry-failed", nil)
		var run struct{ Summary struct{ Total, Success int } }
		if err := json.Unmarshal(resp.Body.Bytes(), &run); err != nil || resp.Code != 200 || run.Summary.Total != i || run.Summary.Success != i {
			t.Fatalf("round %s", resp.Body.String())
		}
	}
	if query()["status"] != "confirmed" || query()["canRetry"] != false || submit.Load() != 1 || other.Load() != 0 {
		t.Fatalf("incorrect targeting: %+v submits=%d other=%d", query(), submit.Load(), other.Load())
	}
	resp = doPostJSON(t, r, "/api/checkin/reconcile/"+itoa(id), nil)
	if resp.Code != 200 || reads.Load() != 4 || submit.Load() != 1 {
		t.Fatalf("reconciliation had side effects: %d/%d", reads.Load(), submit.Load())
	}
}
