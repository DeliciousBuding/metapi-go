package platform

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStandardCheckinRequiresDailyConfirmation(t *testing.T) {
	const yes = `{"success":true,"data":{"enabled":true,"stats":{"checked_in_today":true}}}`
	const no = `{"success":true,"data":{"enabled":true,"stats":{"checked_in_today":false}}}`
	const award = `{"success":true,"data":{"quota_awarded":5000}}`
	const duplicate = `{"success":false,"message":"Already checked in today"}`
	for _, tc := range []struct {
		name, before, submit, after string
		gets, posts                 int
		success, already            bool
		reward                      string
	}{
		{"new", no, award, yes, 2, 1, true, false, "0.01"},
		{"done", yes, "", "", 1, 0, true, true, ""},
		{"racing", no, duplicate, yes, 2, 1, true, true, ""},
		{"lost-response", no, "invalid", yes, 2, 1, true, false, ""},
		{"unconfirmed", no, award, no, 2, 1, false, false, ""},
		{"duplicate-unconfirmed", no, duplicate, no, 2, 1, false, false, ""},
		{"unreadable", no, award, `{}`, 2, 1, false, false, ""},
		{"malformed", `{"success":true,"data":{"stats":{"checked_in_today":"false"}}}`, "", "", 1, 0, false, false, ""},
		{"off", `{"success":true,"data":{"enabled":false,"stats":{"checked_in_today":false}}}`, "", "", 1, 0, false, false, ""},
		{"refused", duplicate, "", "", 1, 0, false, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var gets, posts int
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer nap_test" || r.Header.Get("New-Api-User") != "27" || r.Header.Get("Cookie") != "" {
					t.Error("unexpected credential or UID")
				}
				switch r.Method + " " + r.URL.Path {
				case "GET /api/user/self":
					fmt.Fprint(w, `{"success":true,"data":{"id":27,"username":"demo"}}`)
				case "GET /api/user/checkin":
					gets++
					if gets == 1 {
						fmt.Fprint(w, tc.before)
					} else {
						fmt.Fprint(w, tc.after)
					}
				case "POST /api/user/checkin":
					if gets != 1 {
						t.Errorf("POST after %d status reads", gets)
					}
					posts++
					fmt.Fprint(w, tc.submit)
				default:
					t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			uid := 27
			got, err := GetAdapter("anyrouter").Checkin(t.Context(), srv.URL, "Bearer nap_test", &uid, nil)
			if err != nil || got == nil || got.Success != tc.success || IsAlreadyCheckedInMessage(got.Message) != tc.already || got.Reward != tc.reward || gets != tc.gets || posts != tc.posts {
				t.Fatalf("result=%+v err=%v GET/POST=%d/%d", got, err, gets, posts)
			}
		})
	}
}

func TestNewAPIPersonalAccessTokenIdentity(t *testing.T) {
	for _, name := range []string{"anyrouter", "new-api"} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.URL.Path != "/api/user/self" || r.Header.Get("Authorization") != "Bearer nap_fixture" || r.Header.Get("Cookie") != "" {
					t.Error("expected only dashboard authentication")
					http.NotFound(w, r)
					return
				}
				fmt.Fprint(w, `{"success":true,"data":{"id":7,"username":"demo","quota":1000000}}`)
			}))
			defer srv.Close()
			adapter := GetAdapter(name)
			good, wrong := 7, 8
			result, err := adapter.VerifyToken(t.Context(), srv.URL, "Bearer nap_fixture", &good, nil)
			if err != nil || result == nil || result.TokenType != "session" || result.UserInfo.Username != "demo" || result.Balance.Balance != 2 || result.APIToken != "" || calls != 1 {
				t.Fatalf("verification=%+v, err=%v, calls=%d", result, err, calls)
			}
			result, err = adapter.VerifyToken(t.Context(), srv.URL, "nap_fixture", &wrong, nil)
			if err == nil && result != nil && result.TokenType == "session" {
				t.Fatal("accepted a different user")
			}
			check, err := adapter.Checkin(t.Context(), srv.URL, "nap_fixture", &wrong, nil)
			if err != nil || check.Success || !strings.Contains(check.Message, "ID") || calls != 3 {
				t.Fatalf("mismatch: %+v, %v, calls=%d", check, err, calls)
			}
		})
	}
}
