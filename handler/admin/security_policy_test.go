package admin

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/deliciousbuding/metapi-go/auth"
	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/internal/sqlitetest"
	"github.com/deliciousbuding/metapi-go/store"
	"github.com/go-chi/chi/v5"
)

func TestAdminSecuritySQLite(t *testing.T) { testAdminSecurity(t, sqlitetest.Open(t)) }

func testAdminSecurity(t *testing.T, db *store.DB) {
	cfg := &config.Config{}
	oldToken, newToken := strings.Repeat("A", 20), strings.Repeat("B", 20)
	config.SetRuntime(&config.RuntimeSettings{AuthToken: oldToken})
	t.Cleanup(func() { config.SetRuntime(nil) })
	sessions := auth.NewSessionManager(db, time.Hour)
	r := chi.NewRouter()
	r.Use(auth.AdminAuth(sessions), auth.RequireReauth())
	RegisterSessionRoutes(r, cfg, sessions)
	RegisterAuthSettingsRoutes(r, db)
	RegisterSettingsRoutes(r, db, cfg)
	RegisterBackupRoutes(r, db)
	request := func(method, path, body, source string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.RemoteAddr = source
		req.Header.Set("Authorization", "Bearer "+oldToken)
		req.Header.Set(auth.ReauthConfirmHeader, oldToken)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	const settings = "/api/settings/runtime"
	const client = "192.0.2.9:1234"
	t.Run("persisted and live ACL", func(t *testing.T) {
		for _, acl := range []string{`null`, `[false]`, `["192.0.2.9","bad/24"]`, `"192.0.2.0/33"`, `[""]`} {
			if rec := request("PUT", settings, `{"adminIpAllowlist":`+acl+`,"systemName":"invalid-patch"}`, client); rec.Code != 400 {
				t.Fatalf("invalid ACL = %d", rec.Code)
			}
		}
		if config.Runtime().SystemName != "" {
			t.Fatal("invalid ACL patch changed runtime")
		}
		var count int
		if err := db.Get(&count, `SELECT count(*) FROM settings WHERE key IN ('system_name','admin_ip_allowlist')`); err != nil || count != 0 {
			t.Fatalf("invalid patch persisted: rows %d err %v", count, err)
		}
		for _, tc := range []struct {
			raw  string
			code int
		}{{`[]`, 200}, {`null`, 403}, {`[true]`, 403}, {`["192.0.2.9",false]`, 403}, {`["bad/24"]`, 403}, {`{}`, 403}, {``, 403}, {`"[\"192.0.2.9\"]"`, 200}} {
			mustExec(t, db, `INSERT INTO settings(key,value) VALUES ('admin_ip_allowlist',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, tc.raw)
			draft := &config.RuntimeSettings{AuthToken: oldToken}
			if err := store.LoadRuntimeSettings(db, cfg, draft); err != nil {
				t.Fatal(err)
			}
			config.SetRuntime(draft)
			if rec := request("GET", "/api/auth/session", "", client); rec.Code != tc.code {
				t.Fatalf("persisted %q: status %d want %d", tc.raw, rec.Code, tc.code)
			}
		}
		if rec := request("PUT", settings, `{"adminIpAllowlist":["192.0.2.0/24"]}`, client); rec.Code != 200 {
			t.Fatalf("save ACL: %d %s", rec.Code, rec.Body.String())
		}
		probe := func(source string) int { return request("GET", "/api/auth/session", "", source).Code }
		const outside = "198.51.100.7:1234"
		if probe(client) != 200 || probe(outside) != 403 {
			t.Fatal("router did not enforce new policy")
		}
		// Make just the durable store unavailable; only the last committed policy may be used.
		mustExec(t, db, `ALTER TABLE settings RENAME TO saved_acl_settings`)
		rec := request("PUT", settings, `{"adminIpAllowlist":[]}`, client)
		mustExec(t, db, `ALTER TABLE saved_acl_settings RENAME TO settings`)
		if rec.Code != 500 || probe(outside) != 403 || probe(client) != 200 {
			t.Fatal("failed save changed live ACL")
		}
		if rec := request("PUT", settings, `{"adminIpAllowlist":[]}`, client); rec.Code != 200 || probe(outside) != 200 {
			t.Fatal("explicit clear did not take effect")
		}
	})
	t.Run("sanitized backup failure", func(t *testing.T) {
		const marker = "private_fixture_detail"
		if db.Dialect == store.DialectSQLite {
			mustExec(t, db, `CREATE TRIGGER fail_backup BEFORE INSERT ON settings BEGIN SELECT RAISE(ABORT,'private_fixture_detail'); END`)
			defer mustExec(t, db, `DROP TRIGGER fail_backup`)
		} else {
			mustExec(t, db, `CREATE FUNCTION fail_backup() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'private_fixture_detail'; END $$`)
			defer mustExec(t, db, `DROP FUNCTION fail_backup()`)
			mustExec(t, db, `CREATE TRIGGER fail_backup BEFORE INSERT ON settings FOR EACH ROW EXECUTE FUNCTION fail_backup()`)
			defer mustExec(t, db, `DROP TRIGGER fail_backup ON settings`)
		}
		var log bytes.Buffer
		prev := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
		defer slog.SetDefault(prev)
		const route = "/api/settings/backup/import"
		rec := request("POST", route, `{"tables":{"settings":[{"key":"sample","value":"private_fixture_detail"}]}}`, client)
		if rec.Code != 500 || !strings.Contains(rec.Body.String(), "Backup import failed") || !strings.Contains(log.String(), "format=tables") || strings.Contains(rec.Body.String()+log.String(), marker) {
			t.Fatalf("unsafe or undiagnosed backup failure (status %d)", rec.Code)
		}
		if rec := request("POST", route, `{"tables":{"settings":[{"unknown_field":true}]}}`, client); rec.Code != 400 || !strings.Contains(rec.Body.String(), "unknown column") {
			t.Fatalf("format error: %d %s", rec.Code, rec.Body.String())
		}
	})
	loginBody := fmt.Sprintf(`{"token":%q}`, oldToken)
	rotationBody := fmt.Sprintf(`{"oldToken":%q,"newToken":%q}`, oldToken, newToken)
	login := request("POST", "/api/auth/login", loginBody, client)
	cookie := sessionCookieFrom(login)
	if login.Code != 200 || cookie == nil {
		t.Fatalf("login: %d", login.Code)
	}
	cookieRequest := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	t.Run("revocation failure and rollback", func(t *testing.T) {
		mustExec(t, db, `CREATE TABLE session_delete_guard (session_hash TEXT REFERENCES admin_sessions(token_hash) ON DELETE RESTRICT)`)
		defer mustExec(t, db, `DROP TABLE session_delete_guard`)
		mustExec(t, db, `INSERT INTO session_delete_guard SELECT token_hash FROM admin_sessions`)
		if err := upsertSettingDB(db, "auth_token", oldToken); err != nil {
			t.Fatal(err)
		}
		logout := cookieRequest("POST", "/api/auth/logout")
		if logout.Code != 503 || logout.Header().Get("Set-Cookie") != "" {
			t.Fatalf("logout reported revocation: %d", logout.Code)
		}
		rec := request("POST", "/api/settings/auth/change", rotationBody, client)
		if rec.Code != 500 {
			t.Fatalf("rotation: %d", rec.Code)
		}
		var saved string
		if err := db.Get(&saved, `SELECT value FROM settings WHERE key='auth_token'`); err != nil || saved != fmt.Sprintf("%q", oldToken) || config.Runtime().AuthToken != oldToken {
			t.Fatal("failed rotation modified token")
		}
		if rec := cookieRequest("GET", settings); rec.Code != 200 {
			t.Fatalf("rollback lost existing session: %d", rec.Code)
		}
	})
	t.Run("login during rotation", func(t *testing.T) {
		// Park rotation at BeginTx after it has verified the old credential. While
		// the sole connection is reserved, deliver an old-token login to the handler.
		db.SetMaxOpenConns(1)
		conn, err := db.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		before := db.Stats().WaitCount
		rotated := make(chan *httptest.ResponseRecorder, 1)
		go func() { rotated <- request("POST", "/api/settings/auth/change", rotationBody, client) }()
		deadline := time.Now().Add(5 * time.Second)
		for db.Stats().WaitCount == before {
			if time.Now().After(deadline) {
				t.Fatal("rotation did not reach DB")
			}
			time.Sleep(time.Millisecond)
		}
		reader, writer := io.Pipe()
		pending := httptest.NewRequest("POST", "/api/auth/login", reader)
		loggedIn := make(chan *httptest.ResponseRecorder, 1)
		go func() {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, pending)
			loggedIn <- w
		}()
		if _, err := io.WriteString(writer, loginBody); err != nil {
			t.Fatal(err)
		}
		writer.Close()
		conn.Close()
		if rec := <-rotated; rec.Code != 200 {
			t.Fatalf("rotation: %d", rec.Code)
		}
		if rec := <-loggedIn; rec.Code != 403 || sessionCookieFrom(rec) != nil {
			t.Fatalf("old credential obtained a session: %d", rec.Code)
		}
		if cookieRequest("GET", settings).Code != 401 || sessions.Count(t.Context()) != 0 {
			t.Fatal("old session survived committed rotation")
		}
		if rec := request("POST", "/api/auth/login", fmt.Sprintf(`{"token":%q}`, newToken), client); rec.Code != 200 || sessionCookieFrom(rec) == nil {
			t.Fatalf("new login: %d", rec.Code)
		}
	})
}
