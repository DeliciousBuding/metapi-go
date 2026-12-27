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

	"github.com/deliciousbuding/metapi-go/auth"
	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/store"
)

func TestAccounts_LoginDistinguishesUpstreamFromAdminSession(t *testing.T) {
	db, r, _ := setupAccountsTest(t)
	var logins atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/api/user/login" {
			http.NotFound(w, req)
			return
		}
		logins.Add(1)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"success":false,"message":"rejected synthetic-password"}`)
	}))
	defer upstream.Close()
	siteID := createTokenSyncSite(t, r, "login failures", upstream.URL)
	sm := auth.NewSessionManager(db, time.Hour)
	session, _, err := sm.Create(t.Context(), "127.0.0.1", "test")
	if err != nil {
		t.Fatal(err)
	}
	handler := auth.AdminAuth(sm)(r)
	for _, tc := range []struct {
		cookie, code string
		wantCalls    int32
	}{
		{"", "authMissingCredential", 0},
		{"expired-session", "authSessionExpired", 0},
		{session, "upstreamLoginFailed", 1},
	} {
		body := fmt.Sprintf(`{"siteId":%d,"username":"user","password":"synthetic-password"}`, siteID)
		req := httptest.NewRequest(http.MethodPost, "/api/accounts/login", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if tc.cookie != "" {
			req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: tc.cookie})
		}
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		var result struct{ Error, ErrorCode string }
		if err := json.Unmarshal(resp.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if resp.Code != http.StatusUnauthorized || result.ErrorCode != tc.code || result.Error == "" || logins.Load() != tc.wantCalls {
			t.Errorf("want 401 %s and %d login calls, got %d %q and %d calls", tc.code, tc.wantCalls, resp.Code, result.ErrorCode, logins.Load())
		}
		if strings.Contains(resp.Body.String(), "synthetic-password") {
			t.Error("upstream error echoed the password")
		}
	}
}

func TestAccounts_LoginRebind(t *testing.T) {
	t.Run("SQLite", func(t *testing.T) { testLoginRebind(t, false) })
	t.Run("Postgres", func(t *testing.T) { testLoginRebind(t, true) })
}

func TestAccounts_LoginProtectsExistingBinding(t *testing.T) {
	for _, tc := range []struct {
		name, extra, duringLogin string
		wantStatus               int
	}{
		{"different user", `{"platformUserId":17}`, "", 409},
		{"API key", `{"credentialMode":"apikey"}`, "", 409},
		{"OAuth", `{"oauth":{"provider":"fixture"}}`, "", 409},
		{"malformed settings", `{"proxyUrl":`, "", 500},
		{"changed session", `{}`, "UPDATE accounts SET access_token='other-session'", 409},
		{"changed preferences", `{}`, `UPDATE accounts SET checkin_enabled=FALSE, extra_config='{"note":"during-login"}'`, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, router, _ := setupAccountsTest(t)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if req.URL.Path != "/api/user/login" {
					http.NotFound(w, req)
					return
				}
				if tc.duringLogin != "" {
					if _, err := db.Exec(tc.duringLogin); err != nil {
						t.Error(err)
					}
				}
				fmt.Fprint(w, `{"success":true,"data":{"user":{"id":19},"access_token":"new-session"}}`)
			}))
			defer upstream.Close()
			siteID := createTokenSyncSite(t, router, "identity", upstream.URL)
			now := time.Now().UTC().Format(time.RFC3339)
			if _, err := db.Exec(`INSERT INTO accounts (site_id, username, access_token, api_token, extra_config, checkin_enabled, created_at, updated_at)
				VALUES (?, 'fixture', 'old-session', 'old-relay', ?, TRUE, ?, ?)`, siteID, tc.extra, now, now); err != nil {
				t.Fatal(err)
			}
			resp := doPostJSON(t, router, "/api/accounts/login", map[string]any{"siteId": siteID, "username": "fixture", "password": "synthetic-password"})
			if resp.Code != tc.wantStatus {
				t.Fatalf("status %d, want %d", resp.Code, tc.wantStatus)
			}
			var stored store.Account
			if err := db.Get(&stored, "SELECT "+store.AccountSelectColumns+" FROM accounts a WHERE a.site_id=?", siteID); err != nil {
				t.Fatal(err)
			}
			if tc.wantStatus == 200 {
				extra := parseExtraConfigMap(t, stored.ExtraConfig)
				if stored.CheckinEnabled || stored.AccessToken != "new-session" || extra["note"] != "during-login" || extra["platformUserId"] != float64(19) {
					t.Error("new identity and concurrent preferences did not compose")
				}
				return
			}
			wantSession := "old-session"
			if tc.duringLogin != "" {
				wantSession = "other-session"
			}
			if stored.AccessToken != wantSession || stored.APIToken == nil || *stored.APIToken != "old-relay" || stored.ExtraConfig == nil || *stored.ExtraConfig != tc.extra || !stored.CheckinEnabled {
				t.Error("login overwrote a conflicting account")
			}
		})
	}
}

func testLoginRebind(t *testing.T, postgres bool) {
	setup := setupAccountsTest
	if postgres {
		setup = setupAccountsPostgresTest
	}
	db, router, cfg := setup(t)
	const relay = "sk-demo"
	upstream := newTokenSyncUpstream(t, "session-from-login", []string{relay}, false)
	siteID := createTokenSyncSite(t, router, "password rebind", upstream.URL)
	login := map[string]any{"siteId": siteID, "username": "fixture", "password": "synthetic-first"}
	first := doPostJSON(t, router, "/api/accounts/login", login)
	var result struct {
		ReusedAccount bool
		Account       struct {
			ID             int64
			CheckinEnabled bool
			AccessToken    string
		}
	}
	if first.Code != 200 || json.Unmarshal(first.Body.Bytes(), &result) != nil || result.Account.ID <= 0 || result.ReusedAccount || !result.Account.CheckinEnabled {
		t.Fatalf("first binding failed or wrong defaults, HTTP %d", first.Code)
	}
	id := result.Account.ID
	seed := `{"credentialMode":"session","platformUserId":32,"autoRelogin":{"passwordCipher":"stale-cipher","username":"old"},"oauth":{"refreshToken":"old-oauth"},"sub2apiAuth":{"refreshToken":"old-refresh"},"tokenExpiresAt":1712345678,"runtimeHealth":{"source":"auth","state":"unhealthy"},"proxyUrl":"` + upstream.URL + `","skipModelFetch":true,"custom":{"label":"kept","nestedSecret":"private-value"}}`
	if _, err := db.Exec("UPDATE accounts SET extra_config=?, checkin_enabled=FALSE, status='expired', access_token=? WHERE id=?", seed, "old-session", id); err != nil {
		t.Fatal(err)
	}
	login["password"] = "synthetic-second"
	second := doPostJSON(t, router, "/api/accounts/login", login)
	if second.Code != 200 || json.Unmarshal(second.Body.Bytes(), &result) != nil || result.Account.ID != id || !result.ReusedAccount || result.Account.CheckinEnabled || result.Account.AccessToken != "session-from-login" {
		t.Errorf("wrong rebind response or check-in preference, HTTP %d", second.Code)
	}
	for _, resp := range []*httptest.ResponseRecorder{first, second} {
		for _, private := range []string{"passwordCipher", "synthetic-first", "synthetic-second", relay, "old-session", "old-oauth", "old-refresh", "private-value"} {
			if strings.Contains(resp.Body.String(), private) {
				t.Error("password login disclosed an unrelated secret")
			}
		}
	}
	var account store.Account
	if err := db.Get(&account, store.AccountByIDSQL, id); err != nil {
		t.Fatal(err)
	}
	if account.Status != "active" || account.AccessToken != "session-from-login" || account.CheckinEnabled || account.APIToken == nil || *account.APIToken != relay {
		t.Error("did not recover the same account with its check-in preference and relay key")
	}
	extra := parseExtraConfigMap(t, account.ExtraConfig)
	custom, _ := extra["custom"].(map[string]any)
	if extra["credentialMode"] != "session" || extra["proxyUrl"] != upstream.URL || extra["skipModelFetch"] != true || custom["label"] != "kept" {
		t.Error("rebind lost account configuration")
	}
	for _, key := range []string{"oauth", "sub2apiAuth", "tokenExpiresAt", "platformUserId"} {
		if _, found := extra[key]; found {
			t.Errorf("stale %s survived password rebind", key)
		}
	}
	if health := service.ExtractRuntimeHealth(account.ExtraConfig); health != nil && health.Source == service.HealthSourceAuth {
		t.Error("stale authentication failure survived recovery")
	}
	relogin := service.GetAutoReloginConfig(account.ExtraConfig)
	if relogin == nil || relogin.Username != "fixture" || service.DecryptPassword(cfg, relogin.PasswordCipher) != "synthetic-second" {
		t.Error("stored login was not replaced")
	}
}
