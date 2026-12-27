package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOptionalBodyRejectsInvalidInputBeforeWork(t *testing.T) {
	resetBackgroundTasksForTests()
	t.Cleanup(resetBackgroundTasksForTests)
	_, accounts := setupTokensTest(t)
	_, oauth := setupOAuthRoutesTest(t)
	_, routes := setupTokenRoutesDecisionTest(t, TokenRoutesDeps{})
	for _, tc := range []struct {
		router       http.Handler
		method, path string
	}{
		{accounts, "POST", "/api/account-tokens/sync-all"},
		{accounts, "POST", "/api/sites/1/probe-now"},
		{routes, "POST", "/api/routes/decision/refresh"},
		{oauth, "POST", "/api/oauth/providers/codex/start"},
		{oauth, "POST", "/api/oauth/connections/1/rebind"},
		{oauth, "PATCH", "/api/oauth/connections/1/proxy"},
		{oauth, "POST", "/api/oauth/connections/quota/refresh-batch"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			for _, body := range []string{`{"wait":`, `null`, `{}{}`, `{"a":1,"a":2}`, `[]`, `{"wait":true}`} {
				r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(body))
				w := httptest.NewRecorder()
				want := 400
				if body == `{"wait":true}` {
					r.Body = http.MaxBytesReader(w, r.Body, 5)
					want = 413
				}
				tc.router.ServeHTTP(w, r)
				if w.Code != want {
					t.Errorf("%q status %d, want %d", body, w.Code, want)
				}
			}
		})
	}
	if got, err := listBackgroundTasks(t.Context(), nil, 10); err != nil || len(got) > 0 {
		t.Error("invalid request started a task")
	}
}

func TestSyncAllDistinguishesEmptyAccountsFromStorageFailure(t *testing.T) {
	resetBackgroundTasksForTests()
	t.Cleanup(resetBackgroundTasksForTests)
	db, r := setupTokensTest(t)
	syncAll := func() *httptest.ResponseRecorder {
		return doPostJSON(t, r, "/api/account-tokens/sync-all", map[string]any{"wait": true})
	}
	if w := syncAll(); w.Code != 200 || !strings.Contains(w.Body.String(), `"total":0`) {
		t.Fatalf("empty list: %d %s", w.Code, w.Body)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if w := syncAll(); w.Code != 500 || !strings.Contains(w.Body.String(), `"errorCode":"resourceLoadFailed"`) {
		t.Errorf("closed DB: %d %s", w.Code, w.Body)
	}
	for _, body := range []string{"", "  ", "{}"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("POST", "/api/account-tokens/sync-all", strings.NewReader(body)))
		var result struct {
			ID string `json:"taskId"`
		}
		if w.Code != 202 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.ID == "" {
			t.Fatalf("optional body: %d %s", w.Code, w.Body)
		}
		waitAllBackgroundTasksForTests(time.Second)
		if task := getBackgroundTask(db, result.ID); task == nil || task.Status != BackgroundTaskFailed || task.Result != nil {
			t.Errorf("storage error reported as success for body %q", body)
		}
	}
}
