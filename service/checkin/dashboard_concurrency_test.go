package checkin

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/deliciousbuding/metapi-go/config"
)

func TestCheckinSameDashboardUserAcrossAccounts(t *testing.T) {
	db := openCheckinEdgeTestDB(t)
	started, release := make(chan struct{}), make(chan struct{})
	var posts atomic.Int32
	var done atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /api/user/self":
			fmt.Fprint(w, `{"success":true,"data":{"id":42,"username":"fixture","quota":1000000,"used_quota":0}}`)
		case "GET /api/user/checkin":
			fmt.Fprintf(w, `{"success":true,"data":{"stats":{"checked_in_today":%t}}}`, done.Load())
		case "POST /api/user/checkin":
			if posts.Add(1) == 1 {
				close(started)
				select {
				case <-release:
				case <-r.Context().Done():
					return
				}
			}
			done.Store(true)
			fmt.Fprint(w, `{"success":true,"data":{"quota_awarded":5000}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	now := time.Now().UTC().Format(time.RFC3339)
	site := insertAnyRouterSite(t, db, srv.URL, now)
	leader := insertAnyRouterAccount(t, db, site, now)
	res, err := db.Exec("INSERT INTO accounts(site_id,username,access_token,status,checkin_enabled,created_at,updated_at) VALUES(?,?,?,'active',?,?,?)", site, "second", "nap_other", true, now, now)
	if err != nil {
		t.Fatal(err)
	}
	follower, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	run := func(id int64) CheckinResult {
		return CheckinAccount(&config.Config{}, db, id, &CheckinOptions{SkipEvent: true, SkipNotification: true})
	}
	result := make(chan CheckinResult, 1)
	go func() { result <- run(leader) }()
	select {
	case <-started:
	case r := <-result:
		t.Fatalf("first request ended before POST: %+v", r)
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("first POST did not arrive")
	}
	other := run(follower)
	close(release)
	first := <-result
	if first.Status != CheckinSuccess || first.Reward != "0.01" || !other.Skipped || other.Reason != "already_in_progress" || other.Reward != "" || posts.Load() != 1 {
		t.Fatalf("leader=%+v follower=%+v posts=%d", first, other, posts.Load())
	}
	retry := run(follower)
	if !retry.Success || retry.Skipped || retry.Reward != "" || posts.Load() != 1 {
		t.Fatalf("status after release=%+v posts=%d", retry, posts.Load())
	}
	var count int
	if err := db.Get(&count, "SELECT count(*) FROM checkin_logs WHERE reward='0.01'"); err != nil || count != 1 {
		t.Fatalf("rewards=%d err=%v", count, err)
	}
}
