package platform

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDashboardCheckinScope(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		credential := r.Header.Get("Authorization")
		if strings.HasSuffix(r.URL.Path, "/api/user/self") {
			id := 42
			if credential == "Bearer nap_distinct" {
				id++
			}
			fmt.Fprintf(w, `{"success":true,"data":{"id":%d}}`, id)
			return
		}
		if r.Method != http.MethodGet || !strings.HasSuffix(r.URL.Path, "/api/user/checkin") {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if credential == "Bearer nap_owner" {
			close(entered)
			<-release
		}
		fmt.Fprint(w, `{"success":true,"data":{"stats":{"checked_in_today":true}}}`)
	}))
	defer srv.Close()

	ctx := t.Context()
	ready := make(chan struct{})
	go func() {
		defer close(ready)
		_, _ = GetAdapter("anyrouter").Checkin(ctx, srv.URL+"/one/", "nap_owner", nil, nil)
	}()
	defer func() { close(release); <-ready }()
	select {
	case <-entered:
	case <-ready:
		t.Fatal("first status check did not arrive")
	}
	for _, tc := range []struct {
		path, token string
		busy        bool
	}{
		{"/one", "nap_other", true},
		{"/one", "nap_distinct", false},
		{"/two", "nap_other", false},
	} {
		got, err := GetAdapter("new-api").Checkin(ctx, srv.URL+tc.path, tc.token, nil, nil)
		if err != nil || got == nil || got.InProgress != tc.busy || got.Success == tc.busy || got.Reward != "" {
			t.Errorf("%+v: got %+v, %v", tc, got, err)
		}
	}
}
