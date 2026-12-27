package platform

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAnyRouterAdapter_Detect(t *testing.T) {
	a := &AnyRouterAdapter{
		NewApiAdapter: &NewApiAdapter{BaseAdapter: NewBaseAdapter("anyrouter")},
	}

	ctx := context.Background()

	tests := []struct {
		url     string
		matches bool
	}{
		{"https://anyrouter.example.com", true},
		{"https://ANYROUTER.example.com", true},
		{"https://example.com/anyrouter/v1", true},
		{"https://newapi.example.com", false},
		{"https://oneapi.example.com", false},
	}
	for _, tt := range tests {
		ok, err := a.Detect(ctx, tt.url)
		if err != nil {
			t.Errorf("Detect(%q) error: %v", tt.url, err)
			continue
		}
		if ok != tt.matches {
			t.Errorf("Detect(%q) = %v, want %v", tt.url, ok, tt.matches)
		}
	}
}

func TestAnyRouterAdapter_InheritsNewApiMethods(t *testing.T) {
	a := &AnyRouterAdapter{
		NewApiAdapter: &NewApiAdapter{BaseAdapter: NewBaseAdapter("anyrouter")},
	}
	// Checkin/GetBalance may probe many user-id candidates against an unreachable host.
	// Bound the whole test so dial timeouts cannot blow past pre-push (-timeout 120s).
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// AnyRouter inherits NewAPI-compatible session methods including cookie fallback,
	// shield challenge, and user-ID probing.
	// All HTTP-based methods should gracefully handle unreachable URLs

	// Login
	lr, err := a.Login(ctx, unreachableBaseURL(t), "user", "pass", nil, nil)
	if err != nil {
		t.Errorf("Login error: %v", err)
	}
	if lr.Success {
		t.Error("Login on unreachable URL should fail")
	}

	// Checkin
	cr, err := a.Checkin(ctx, unreachableBaseURL(t), "token", nil, nil)
	if err != nil {
		t.Errorf("Checkin error: %v", err)
	}
	if cr.Success {
		t.Error("Checkin on unreachable URL should fail")
	}

	// GetBalance: AnyRouter inherits New API's ladder, which reports the failure.
	// The old shape accepted either answer, which is how a swallowed failure keeps
	// a test green.
	bi, err := a.GetBalance(ctx, unreachableBaseURL(t), "token", nil, nil)
	if err == nil {
		t.Errorf("GetBalance must report an unreachable upstream, got %+v", bi)
	}
	if bi != nil {
		t.Errorf("a failed balance fetch must not hand back a storable zero value, got %+v", bi)
	}

	// GetModels: same inheritance, and an empty list here is not a neutral answer —
	// the refresh path turns it into `empty_models`, one phrase covering "the site
	// turned /v1/models off", "the credential is dead" and "no models".
	models, err := a.GetModels(ctx, unreachableBaseURL(t), "token", nil, nil)
	if err == nil {
		t.Error("GetModels must report an unreachable upstream, not an empty model list")
	}
	if len(models) != 0 {
		t.Error("GetModels on unreachable should return no models")
	}

	// GetUserGroups - may return error or default on unreachable URL
	groups, err := a.GetUserGroups(ctx, unreachableBaseURL(t), "token", nil, nil)
	if err != nil {
		// Error is acceptable on unreachable URL (terminalError propagation)
		t.Logf("GetUserGroups error (expected on unreachable): %v", err)
	} else {
		if len(groups) == 0 || groups[0] != "default" {
			t.Errorf("GetUserGroups should return ['default'], got %v", groups)
		}
	}
}

func TestAnyRouterAdapterListsNewAPIKeys(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/token/" || r.Header.Get("Authorization") != "Bearer nap_fixture" {
			t.Errorf("unexpected key lookup %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"success":true,"data":{"total":1,"items":[{"id":7,"status":1,"key":"sk-fixture"}]}}`))
	}))
	defer server.Close()
	key, err := GetAdapter("anyrouter").GetAPIToken(t.Context(), server.URL, "nap_fixture", nil, nil)
	if err != nil || key == nil || *key != "sk-fixture" {
		t.Fatalf("missing New API key, err=%v", err)
	}
}

func TestAnyRouterAdapter_UserIDHeaders(t *testing.T) {
	// AnyRouter inherits NewApi's 7-header injection
	a := &AnyRouterAdapter{
		NewApiAdapter: &NewApiAdapter{BaseAdapter: NewBaseAdapter("anyrouter")},
	}

	id := 99
	h := a.userIDHeaders(&id)
	if len(h) != 7 {
		t.Fatalf("expected 7 headers, got %d: %v", len(h), h)
	}
}
