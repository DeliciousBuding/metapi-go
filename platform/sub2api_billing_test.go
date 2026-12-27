package platform

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestFindSub2APICharge(t *testing.T) {
	const valid = `{"id":9007199254740993,"request_id":"client:fixture","model":"a/b + c","api_key":{"key":"synthetic-key"},"created_at":"2026-10-11T12:13:14Z","input_tokens":0,"output_tokens":1,"total_cost":3,"actual_cost":0}`
	page := func(items string) string {
		return fmt.Sprintf(`{"code":0,"data":{"items":[%s]}}`, items)
	}
	replace := func(from, to string) string { return page(strings.Replace(valid, from, to, 1)) }
	for _, tc := range []struct {
		name, response string
		missing, valid bool
	}{
		{"free", page(valid), false, true},
		{"empty", page(""), true, false},
		{"different-request", replace("client:fixture", "client:other"), true, false},
		{"no-cost", replace(`,"actual_cost":0`, ""), true, false},
		{"null-cost", replace(`"actual_cost":0`, `"actual_cost":null`), true, false},
		{"negative", replace(`"actual_cost":0`, `"actual_cost":-1`), false, false},
		{"overflow", replace(`"actual_cost":0`, `"actual_cost":1e999`), false, false},
		{"bad-type", replace(`"actual_cost":0`, `"actual_cost":false`), false, false},
		{"missing-token-count", replace(`"input_tokens":0,`, ""), false, false},
		{"fraction", replace(`"input_tokens":0`, `"input_tokens":1.5`), false, false},
		{"overflow-tokens", replace(`"input_tokens":0`, `"input_tokens":9223372036854775807`), false, false},
		{"negative-cache", replace(`"input_tokens":0`, `"input_tokens":0,"cache_read_tokens":-1`), false, false},
		{"other-key", replace("synthetic-key", "another-key"), false, false},
		{"masked", replace("synthetic-key", "syn***key"), false, false},
		{"other-model", replace("a/b + c", "a/b"), false, false},
		{"no-timestamp", replace(`"created_at":"2026-10-11T12:13:14Z",`, ""), false, false},
		{"ambiguous-request", page(valid + "," + strings.Replace(valid, "9007199254740993", "2", 1)), false, false},
		{"duplicate-row", page(valid + "," + strings.Replace(valid, "client:fixture", "client:other", 1)), false, false},
		{"error-envelope", strings.Replace(page(valid), `"code":0`, `"code":1`, 1), false, false},
		{"bad-json", page(valid) + " trailing", false, false},
		{"oversize", page(valid) + strings.Repeat(" ", 256<<10), false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				if r.Method != "GET" || r.URL.Path != "/api/v1/usage" || len(q) != 3 ||
					q.Get("page") != "1" || q.Get("page_size") != "20" || q.Get("model") != "a/b + c" ||
					r.Header.Get("Authorization") != "Bearer synthetic-session" || r.Header.Get("X-Fixture") != "site" {
					t.Error("lookup lost filtering, session or site proxy settings")
				}
				fmt.Fprint(w, tc.response)
			}))
			defer up.Close()
			proxy := &ProxyConfig{CustomHeaders: map[string]string{"X-Fixture": "site"}}
			got, err := FindSub2APICharge(t.Context(), up.URL+"/v1", "synthetic-session", "synthetic-key", "a/b + c", "fixture", proxy)
			if (err == nil) != (tc.valid || tc.missing) || (got != nil) != tc.valid {
				t.Fatalf("charge=%v err=%v", got, err)
			}
			if got != nil && (got.ActualCost != 0 || got.Input != 0 || got.Output != 1 || got.ID != 9007199254740993) {
				t.Fatalf("free charge not preserved %+v", got)
			}
		})
	}
}

func TestSub2APIChargePanelScope(t *testing.T) {
	var unexpected atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		unexpected.Add(1)
	}))
	defer other.Close()
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tenant/A/api/v1/usage":
			if r.Header.Get("Authorization") != "Bearer synthetic-session" {
				t.Error("missing panel session")
			}
			fmt.Fprint(w, `{"code":0,"data":{"items":[]}}`)
		case "/redirect/api/v1/usage":
			http.Redirect(w, r, "/api/v1/usage", http.StatusTemporaryRedirect)
		case "/external/api/v1/usage":
			http.Redirect(w, r, other.URL, http.StatusFound)
		default:
			unexpected.Add(1)
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer panel.Close()
	lookup := func(suffix string) error {
		_, err := FindSub2APICharge(t.Context(), panel.URL+suffix, "synthetic-session", "synthetic-key", "a/b", "fixture", nil)
		return err
	}
	for _, suffix := range []string{"", "/", "/v1/", "/api/v1", "/v1/models", "/v1beta/models"} {
		if err := lookup("/tenant/A" + suffix); err != nil {
			t.Errorf("lost panel prefix with suffix %q: %v", suffix, err)
		}
	}
	for _, suffix := range []string{"/redirect", "/external", "/tenant/../A", "/tenant/%2e%2e", "/tenant%2fA", "/tenant/A?override=1"} {
		if err := lookup(suffix); err == nil {
			t.Errorf("ambiguous target %q accepted", suffix)
		}
	}
	if unexpected.Load() != 0 {
		t.Fatalf("%d requests escaped panel scope", unexpected.Load())
	}
}
