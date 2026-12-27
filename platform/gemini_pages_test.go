package platform

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestGeminiDiscoveryPages(t *testing.T) {
	for _, tc := range []struct {
		name, second string
		valid        bool
	}{
		{"empty-middle", `{"models":[],"nextPageToken":"next"}`, true},
		{"cursor-loop", `{"models":[],"nextPageToken":"r+/="}`, false},
		{"invalid-cursor", `{"models":[],"nextPageToken":4}`, false},
		{"error", `{"error":{"code":403}}`, false},
		{"bad-model", `{"models":[{}]}`, false},
		{"unavailable", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.URL.Path != "/v1beta/models" || r.URL.Query().Get("key") != "fixture" || calls > 3 {
					t.Errorf("unexpected endpoint or extra request on call %d", calls)
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Query().Get("pageToken") {
				case "":
					fmt.Fprint(w, `{"models":[{"name":"models/gemini-a"}],"nextPageToken":"r+/="}`)
				case "r+/=":
					if tc.second == "" {
						w.WriteHeader(503)
						return
					}
					fmt.Fprint(w, tc.second)
				case "next":
					fmt.Fprint(w, `{"models":[{"name":"models/gemini-a"},{"name":"models/gemini-b"}]}`)
				default:
					t.Error("corrupt page token")
				}
			}))
			defer srv.Close()
			models, err := GetAdapter("gemini").GetModels(t.Context(), srv.URL, "fixture", nil, nil)
			if tc.valid {
				if err != nil || !slices.Equal(models, []string{"gemini-a", "gemini-b"}) || calls != 3 {
					t.Fatalf("got %v, %v, calls=%d", models, err, calls)
				}
			} else if err == nil || len(models) != 0 || calls != 2 {
				t.Fatalf("partial listing returned %v, err=%v, calls=%d", models, err, calls)
			}
		})
	}
}
