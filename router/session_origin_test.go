package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/deliciousbuding/metapi-go/auth"
	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/internal/sqlitetest"
	"github.com/deliciousbuding/metapi-go/store"
	"github.com/deliciousbuding/metapi-go/web"
)

func TestUnavailableSessionStoreIsNotExpiry(t *testing.T) {
	config.SetRuntime(&config.RuntimeSettings{AuthToken: portalAdminToken})
	t.Cleanup(func() { config.SetRuntime(nil) })
	db := sqlitetest.Open(t)
	r := New(db, &config.Config{DataDir: t.TempDir(), RequestBodyLimit: config.DefaultRequestBodyLimit}, web.Dist)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/auth/session", "/api/about"} {
		req := httptest.NewRequest("GET", path, nil)
		req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: "synthetic"})
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusServiceUnavailable || w.Header().Get("Set-Cookie") != "" {
			t.Errorf("%s: expected 503 with no cookie change, got %d", path, w.Code)
		}
	}
}

func TestBrowserLoginBehindTLSProxy(t *testing.T) {
	for _, dialect := range []string{store.DialectSQLite, store.DialectPostgres} {
		t.Run(dialect, func(t *testing.T) {
			testBrowserLoginBehindTLSProxy(t, newPortalFixture(t, dialect).db)
		})
	}
}

func testBrowserLoginBehindTLSProxy(t *testing.T, db *store.DB) {
	for _, tc := range []struct {
		name, trusted, site string
	}{
		{"published loopback port with bridge peer", "127.0.0.1/32", "same-origin"},
		{"trusted bridge peer without fetch metadata", "192.0.2.1/32", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			router := New(db, &config.Config{
				TrustedProxyCidrs:      []string{tc.trusted},
				DataDir:                t.TempDir(),
				RequestBodyLimit:       config.DefaultRequestBodyLimit,
				AdminSessionTTLMinutes: 60,
			}, web.Dist)
			call := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
				req := httptest.NewRequest(method, "http://admin.example:8443/api/auth/"+path, strings.NewReader(body))
				req.RemoteAddr = "192.0.2.1:43210"
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-Forwarded-Proto", "https")
				if method == "POST" {
					req.Header.Set("Origin", "https://admin.example:8443")
				}
				if tc.site != "" {
					req.Header.Set("Sec-Fetch-Site", tc.site)
				}
				if cookie != nil {
					req.AddCookie(cookie)
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				if !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
					t.Errorf("%s response is cacheable", path)
				}
				return w
			}
			login := call("POST", "login", `{"token":"`+portalAdminToken+`"}`, nil)
			portalJSON(t, login, 200)
			cookies := login.Result().Cookies()
			if len(cookies) != 1 || cookies[0].Name != auth.SessionCookieName || !cookies[0].Secure ||
				!cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
				t.Fatal("expected a Secure, HttpOnly, SameSite=Strict session cookie")
			}
			session := cookies[0]
			if portalJSON(t, call("GET", "session", "", session), 200)["authenticated"] != true {
				t.Fatal("session was not established")
			}
			portalJSON(t, call("POST", "ws-ticket", "", session), 200)
			logout := call("POST", "logout", "", session)
			portalJSON(t, logout, 200)
			if cleared := logout.Result().Cookies(); len(cleared) != 1 || !cleared[0].Secure || cleared[0].MaxAge >= 0 {
				t.Fatal("secure logout did not expire cookie")
			}
			if portalJSON(t, call("GET", "session", "", session), 200)["authenticated"] != false {
				t.Fatal("logout did not revoke session")
			}
		})
	}
}
