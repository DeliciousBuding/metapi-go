package proxyhandler

import (
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/deliciousbuding/metapi-go/auth"
)

func TestGeminiModelListPages(t *testing.T) {
	withModelsRouter(t, &modelsTestRouter{models: []string{"gemini-a", "gemini-hidden", "gemini-z", "models/gemini-a"}})
	list := func(query string, allowed []string, code int) map[string]any {
		t.Helper()
		policy := auth.EmptyDownstreamRoutingPolicy
		policy.SupportedModels = allowed
		r := auth.ProxyAuthFromRequest(httptest.NewRequest("GET", "/v1beta/models?"+query, nil), &auth.ProxyAuthContext{Source: "global", Token: "test", Policy: policy})
		w := httptest.NewRecorder()
		HandleGeminiModelsList(w, r)
		if w.Code != code {
			t.Fatalf("query %q got %d, want %d: %s", query, w.Code, code, w.Body.String())
		}
		return unmarshalResponse(t, w)
	}
	allowed := []string{"gemini-a", "gemini-z", "models/gemini-a"}
	first := list("pageSize=1", allowed, 200)
	token, _ := first["nextPageToken"].(string)
	if token == "" || len(first["models"].([]any)) != 1 || first["models"].([]any)[0].(map[string]any)["name"] != "models/gemini-a" {
		t.Fatalf("first=%v", first)
	}
	query := "pageSize=1&pageToken=" + url.QueryEscape(token)
	last := list(query, allowed, 200)
	if last["nextPageToken"] != nil || len(last["models"].([]any)) != 1 || last["models"].([]any)[0].(map[string]any)["name"] != "models/gemini-z" {
		t.Fatalf("last=%v", last)
	}
	if got := list(query, []string{"gemini-a"}, 200); len(got["models"].([]any)) != 0 {
		t.Fatalf("old page token showed revoked model: %v", got)
	}
	for _, q := range []string{"pageSize=-2", "pageToken=bad", "pageSize=1&pageSize=5", "pageToken=%zz", "pageSize=999999999999999999999"} {
		list(q, allowed, 400)
	}
}
