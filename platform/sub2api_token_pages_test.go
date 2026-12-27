package platform

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSub2APITokenPages(t *testing.T) {
	for _, tc := range []struct {
		path, collection string
		total            int
	}{
		{"/api/v1/keys", "items", 101},
		{"/api/v1/api-keys", "list", 101},
		{"/api/v1/keys", "data", newAPITokenListMaxItems},
		{"/api/v1/keys", "items", 0},
	} {
		t.Run(fmt.Sprintf("%s/%d", tc.collection, tc.total), func(t *testing.T) {
			var calls []string
			srv := newTokenTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				calls = append(calls, r.URL.RequestURI())
				if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer synthetic" {
					t.Errorf("unexpected method or missing authorization on %s", r.URL)
				}
				if r.URL.Path != tc.path {
					http.NotFound(w, r)
					return
				}
				page, _ := strconv.Atoi(r.URL.Query().Get("page"))
				start := (page - 1) * 100
				if page < 1 || start > tc.total {
					t.Errorf("unexpected page %d", page)
					http.NotFound(w, r)
					return
				}
				items := newAPIPaginationTokens(start+1, min(100, tc.total-start))
				if page == 2 {
					items[0]["status"], items[0]["group_id"], items[0]["name"] = "disabled", 3, " second "
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0, "data": map[string]any{
						tc.collection: items, "total": tc.total, "page_size": 100, "pages": (tc.total + 99) / 100,
					},
				})
			})
			tokens, complete, err := newSub2ApiVerifyTestAdapter().GetAPITokensComplete(t.Context(), srv.URL, "synthetic", nil, nil)
			if err != nil || !complete || len(tokens) != tc.total {
				t.Fatalf("tokens = %d, complete = %v, err = %v", len(tokens), complete, err)
			}
			var want []string
			if tc.path == "/api/v1/api-keys" {
				want = append(want, "/api/v1/keys?page=1&page_size=100")
			}
			for page := 1; page <= max(1, (tc.total+99)/100); page++ {
				want = append(want, fmt.Sprintf("%s?page=%d&page_size=100", tc.path, page))
			}
			if !slices.Equal(calls, want) {
				t.Fatalf("requests = %v, want %v", calls, want)
			}
			for i, token := range tokens {
				if token.Key != fmt.Sprintf("sk-token-%d", i+1) {
					t.Fatalf("unexpected key at index %d", i)
				}
			}
			if tc.total > 100 && (tokens[100].Enabled || tokens[100].TokenGroup != "3" || tokens[100].Name != "second") {
				t.Fatal("lost status, group or name on page two")
			}
		})
	}
}

func TestSub2APITokenLegacyPagesRemainUnproven(t *testing.T) {
	var calls atomic.Int32
	srv := newTokenTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/api/v1/keys" {
			tokenJSONResponse(w, `{"code":0,"data":[]}`)
			return
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0, "data": map[string]any{
				"items": newAPIPaginationTokens(page, 1), "page": page, "page_size": 1, "pages": 2,
			},
		})
	})
	tokens, complete, err := newSub2ApiVerifyTestAdapter().GetAPITokensComplete(t.Context(), srv.URL, "synthetic", nil, nil)
	if err != nil || complete || len(tokens) != 2 || calls.Load() != 3 {
		t.Fatalf("tokens = %d, complete = %v, err = %v, calls = %d", len(tokens), complete, err, calls.Load())
	}
}

func TestSub2APITokenPagesRejectInvalidSnapshot(t *testing.T) {
	const first = `{"code":0,"data":{"items":[{"id":1,"key":"one"}],"page":1,"page_size":1,"total":2}}`
	for _, tc := range []struct {
		name string
		page int
		body string
	}{
		{"missing collection", 1, `{"code":0,"data":{"total":0}}`},
		{"invalid row", 1, `{"code":0,"data":{"total":1,"items":[null]}}`},
		{"blank key", 1, `{"code":0,"data":{"total":1,"items":[{"id":1,"key":" "}]}}`},
		{"fractional id", 1, `{"code":0,"data":[{"id":1.5,"key":"one"}]}`},
		{"invalid total", 1, `{"code":0,"data":{"items":[],"total":"0"}}`},
		{"total exceeded", 1, `{"code":0,"data":{"items":[{"id":1,"key":"one"}],"total":0}}`},
		{"short before total", 1, `{"code":0,"data":{"items":[{"id":1,"key":"one"}],"total":2}}`},
		{"inconsistent pages", 1, `{"code":0,"data":{"items":[{"id":1,"key":"one"}],"total":1,"pages":2}}`},
		{"item limit", 1, `{"code":0,"data":{"items":[{"id":1,"key":"one"}],"page_size":1,"total":1001}}`},
		{"page limit", 1, `{"code":0,"data":{"items":[{"id":1,"key":"one"}],"page_size":1,"total":11}}`},
		{"second page unavailable", 2, ""},
		{"second page refused", 2, `{"code":1,"message":"unavailable"}`},
		{"invalid JSON", 2, `{"code":0,"data":`},
		{"empty final page", 2, `{"code":0,"data":{"items":[],"page_size":1,"total":2}}`},
		{"missing total", 2, `{"code":0,"data":{"items":[{"id":2,"key":"two"}],"page_size":1}}`},
		{"total drift", 2, `{"code":0,"data":{"items":[{"id":2,"key":"two"}],"page_size":1,"total":3}}`},
		{"wrong page", 2, `{"code":0,"data":{"items":[{"id":2,"key":"two"}],"page":1,"page_size":1,"total":2}}`},
		{"duplicate ID", 2, `{"code":0,"data":{"items":[{"id":1,"key":"two"}],"page_size":1,"total":2}}`},
		{"duplicate key", 2, `{"code":0,"data":{"items":[{"id":2,"key":" one "}],"page_size":1,"total":2}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := newTokenTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				page := int(calls.Add(1))
				if r.Method != http.MethodGet || r.URL.Path != "/api/v1/keys" || r.URL.Query().Get("page") != strconv.Itoa(page) || page > tc.page {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
					http.NotFound(w, r)
					return
				}
				if page < tc.page {
					tokenJSONResponse(w, first)
				} else if tc.body == "" {
					w.WriteHeader(http.StatusBadGateway)
				} else {
					tokenJSONResponse(w, tc.body)
				}
			})
			tokens, complete, err := newSub2ApiVerifyTestAdapter().GetAPITokensComplete(t.Context(), srv.URL, "synthetic", nil, nil)
			if err == nil || complete || len(tokens) != 0 || int(calls.Load()) != tc.page {
				t.Fatalf("tokens = %d, complete = %v, err = %v, calls = %d", len(tokens), complete, err, calls.Load())
			}
		})
	}
}

func TestSub2APITokenPagesDecodedByteLimit(t *testing.T) {
	var calls atomic.Int32
	srv := newTokenTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		page := int(calls.Add(1))
		items := newAPIPaginationTokens(page, 1)
		items[0]["padding"] = strings.Repeat("x", newAPITokenListMaxDecodedBytes/3)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0, "data": map[string]any{"items": items, "page_size": 1, "total": 3},
		})
	})
	tokens, err := GetAdapter("sub2api").GetAPITokens(t.Context(), srv.URL, "synthetic", nil, nil)
	if err == nil || len(tokens) != 0 || calls.Load() != 3 {
		t.Fatalf("tokens = %d, err = %v, calls = %d", len(tokens), err, calls.Load())
	}
}

func TestSub2APICreateDoesNotReplayAmbiguousWrites(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusTemporaryRedirect, http.StatusBadGateway} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			var calls atomic.Int32
			srv := newTokenTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != http.MethodPost || r.URL.Path != "/api/v1/keys" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
				w.Header().Set("Location", "/api/v1/api-keys")
				w.WriteHeader(status)
				fmt.Fprint(w, `{"code":0,"data":`)
			})
			ok, err := GetAdapter("sub2api").CreateAPIToken(t.Context(), srv.URL, "synthetic", nil, nil, nil)
			if ok || err == nil || calls.Load() != 1 {
				t.Fatalf("created = %v, err = %v, calls = %d", ok, err, calls.Load())
			}
		})
	}
}

func TestSub2APIDeleteUsesOnlyListedEndpointAfterLastPage(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprintf("fail_page_two=%v", fail), func(t *testing.T) {
			var calls []string
			srv := newTokenTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				calls = append(calls, r.Method+" "+r.URL.RequestURI())
				switch {
				case r.URL.Path == "/api/v1/keys":
					http.NotFound(w, r)
				case r.Method == http.MethodDelete:
					w.WriteHeader(http.StatusBadGateway)
				case r.URL.Query().Get("page") == "1":
					tokenJSONResponse(w, `{"code":0,"data":{"items":[{"id":1,"key":"one"}],"page_size":1,"total":2}}`)
				case fail:
					w.WriteHeader(http.StatusBadGateway)
				default:
					tokenJSONResponse(w, `{"code":0,"data":{"items":[{"id":7,"key":"two"}],"page_size":1,"total":2}}`)
				}
			})
			target := "two"
			want := []string{
				"GET /api/v1/keys?page=1&page_size=100",
				"GET /api/v1/api-keys?page=1&page_size=100",
				"GET /api/v1/api-keys?page=2&page_size=100",
			}
			if fail {
				target = "one" // Even a page-one match cannot hide a failed listing.
			} else {
				want = append(want, "DELETE /api/v1/api-keys/7")
			}
			err := GetAdapter("sub2api").DeleteAPIToken(t.Context(), srv.URL, "synthetic", target, nil, nil)
			if err == nil || !slices.Equal(calls, want) {
				t.Fatalf("err = %v, calls = %v, want one error and %v", err, calls, want)
			}
		})
	}
}
