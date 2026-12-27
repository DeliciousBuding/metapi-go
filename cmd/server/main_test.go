package main

import (
	"bytes"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/internal/admintoken"
	"github.com/deliciousbuding/metapi-go/store"
)

func TestHealthcheckRejectsRedirectsAndRedactsFailures(t *testing.T) {
	const secret = "private-fixture"
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/login", 302)
		case "/login":
			w.WriteHeader(200)
		default:
			http.Error(w, secret, 503)
		}
	}))
	defer ts.Close()
	for _, target := range []string{ts.URL + "/redirect", ts.URL + "/error?key=" + secret, "http://[::1/" + secret} {
		t.Setenv("METAPI_HEALTHCHECK_URL", target)
		var out bytes.Buffer
		if code := runHealthcheck(&out); code != 1 || out.Len() == 0 || strings.Contains(out.String(), secret) {
			t.Errorf("unexpected probe result code=%d, output=%q", code, out.String())
		}
	}
}

func TestHealthcheckUsesIPv6Listener(t *testing.T) {
	l, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("IPv6 unavailable: %v", err)
	}
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ready" {
			w.WriteHeader(404)
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok","database":"ok"}`))
	}))
	ts.Listener.Close()
	ts.Listener = l
	ts.Start()
	defer ts.Close()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	t.Setenv("METAPI_HEALTHCHECK_URL", "")
	t.Setenv("METAPI_HEALTHCHECK_PATH", "")
	t.Setenv("PORT", port)
	for _, host := range []string{"::1", "[::1]", "::"} {
		t.Setenv("HOST", host)
		var out bytes.Buffer
		if runHealthcheck(&out) != 0 {
			t.Errorf("healthcheck HOST=%s: %s", host, out.String())
		}
	}
}

func TestDefaultHealthcheckRequiresReadyPayload(t *testing.T) {
	for _, body := range []string{"<html>login</html>", `{"status":"ok"}`, `{"status":"ok","database":"error"}`, `{"status":"ok","database":"ok"} trailing`} {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, body) }))
		t.Cleanup(ts.Close)
		host, port, _ := net.SplitHostPort(ts.Listener.Addr().String())
		t.Setenv("HOST", host)
		t.Setenv("PORT", port)
		t.Setenv("METAPI_HEALTHCHECK_URL", "")
		t.Setenv("METAPI_HEALTHCHECK_PATH", "")
		if runHealthcheck(io.Discard) == 0 {
			t.Fatalf("accepted non-ready body %q", body)
		}
	}
}

func TestRunHealthcheckUsesConfiguredURL(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ready" {
			t.Fatalf("healthcheck path = %q, want /ready", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	t.Setenv("METAPI_HEALTHCHECK_URL", ts.URL+"/ready")
	var out bytes.Buffer
	if code := runHealthcheck(&out); code != 0 {
		t.Fatalf("runHealthcheck healthy exit = %d, want 0", code)
	}
	if out.Len() != 0 {
		t.Fatalf("runHealthcheck healthy output = %q, want none", out.String())
	}
}

func TestRunHealthcheckFailsOnUnreadyStatus(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer ts.Close()

	t.Setenv("METAPI_HEALTHCHECK_URL", ts.URL+"/ready")
	if code := runHealthcheck(io.Discard); code != 1 {
		t.Fatalf("runHealthcheck unready exit = %d, want 1", code)
	}
}

func TestRunHealthcheckReportsUnreadyReason(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"status":"degraded","database":"error"}`))
	}))
	defer ts.Close()

	t.Setenv("METAPI_HEALTHCHECK_URL", ts.URL+"/ready")
	var out bytes.Buffer
	if code := runHealthcheck(&out); code != 1 {
		t.Fatalf("runHealthcheck unready exit = %d, want 1", code)
	}
	if got := out.String(); !strings.Contains(got, "503") || !strings.Contains(got, `"database":"error"`) {
		t.Fatalf("runHealthcheck unready output = %q, want the status and the readiness body", got)
	}
}

// A server that never answers must end in a reported reason before the
// container's 5s HEALTHCHECK timeout can kill the client without one.
func TestRunHealthcheckReportsTimeoutBeforeContainerKillsIt(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer ts.Close()

	t.Setenv("METAPI_HEALTHCHECK_URL", ts.URL+"/ready")
	var out bytes.Buffer
	start := time.Now()
	code := runHealthcheck(&out)
	elapsed := time.Since(start)
	if code != 1 {
		t.Fatalf("runHealthcheck timeout exit = %d, want 1", code)
	}
	if elapsed >= 5*time.Second {
		t.Fatalf("runHealthcheck gave up after %s; the container kills it at 5s", elapsed)
	}
	if got := out.String(); !strings.Contains(got, "deadline") {
		t.Fatalf("runHealthcheck timeout output = %q, want the timeout reason", got)
	}
}

func TestBootstrapRuntimeFailsOnUnavailablePostgres(t *testing.T) {
	_ = store.CloseDatabase()
	t.Cleanup(func() { _ = store.CloseDatabase() })

	cfg, rt := config.Load(map[string]string{
		"DB_TYPE":      "postgres",
		"DATABASE_URL": "postgres://user:pass@127.0.0.1:1/metapi?sslmode=disable&connect_timeout=1",
		"DATA_DIR":     t.TempDir(),
	})

	_, err := bootstrapRuntime(cfg, rt, "", "")
	if err == nil {
		t.Fatal("bootstrapRuntime succeeded with unavailable PostgreSQL")
	}
	if !strings.Contains(err.Error(), "ensure runtime database") {
		t.Fatalf("bootstrapRuntime error = %v, want ensure runtime database context", err)
	}
	if !strings.Contains(err.Error(), "failed to ping postgres database") {
		t.Fatalf("bootstrapRuntime error = %v, want PostgreSQL connection failure", err)
	}
}

func TestStartupValidationRejectsDefaultTokens(t *testing.T) {
	cfg, rt := config.Load(map[string]string{})

	// Admin token checks live on the runtime snapshot. Downstream keys are
	// created or migrated after the database opens.
	var critical []string
	for _, err := range append(cfg.Validate(), rt.Validate()...) {
		if config.IsCritical(err) {
			critical = append(critical, err.Error())
		}
	}
	got := strings.Join(critical, "\n")
	if !strings.Contains(got, "auth_token") {
		t.Fatalf("startup validation critical errors = %q, want auth_token", got)
	}
	if strings.Contains(got, "proxy_token") {
		t.Fatalf("startup incorrectly requires a retired root token: %q", got)
	}
}

func TestBootstrapRuntimeInitializesSQLite(t *testing.T) {
	_ = store.CloseDatabase()

	dataDir := t.TempDir()
	t.Cleanup(func() { _ = store.CloseDatabase() })
	cfg, rt := config.Load(map[string]string{
		"DB_TYPE":    "sqlite",
		"DB_URL":     filepath.Join(dataDir, "bootstrap.db"),
		"DATA_DIR":   dataDir,
		"AUTH_TOKEN": "bootstrap-test-admin-token",
	})

	db, err := bootstrapRuntime(cfg, rt, "bootstrap-test-admin-token", "")
	if err != nil {
		t.Fatalf("bootstrapRuntime sqlite: %v", err)
	}
	again, err := store.OpenRuntimeDatabase(cfg, rt)
	if err != nil || db == nil || again != db {
		t.Fatalf("reopen returned %p, %v; want original database %p", again, err, db)
	}
}

// seedPersistedAuthToken writes a settings row the way the admin rotation path
// stores it (JSON-encoded string) into a fresh SQLite file.
func seedPersistedAuthToken(t *testing.T, dbPath, token string) {
	t.Helper()
	db, err := store.Open(store.DialectSQLite, dbPath, false)
	if err != nil {
		t.Fatalf("open seed database: %v", err)
	}
	defer db.Close()
	if err := store.AutoMigrate(db); err != nil {
		t.Fatalf("migrate seed database: %v", err)
	}
	if err := store.NewSettingsStore(db).Set("auth_token", `"`+token+`"`); err != nil {
		t.Fatalf("seed auth_token: %v", err)
	}
}

// M8: hydration runs after the env-based validation, so a database that still
// carries the built-in default must abort startup instead of silently
// downgrading a strong AUTH_TOKEN.
func TestBootstrapRuntimeRejectsPersistedDefaultAuthToken(t *testing.T) {
	_ = store.CloseDatabase()

	dataDir := t.TempDir()
	// Registered after TempDir so the database closes first (LIFO), letting
	// Windows remove the temp directory.
	t.Cleanup(func() { _ = store.CloseDatabase() })
	dbPath := filepath.Join(dataDir, "bootstrap.db")
	seedPersistedAuthToken(t, dbPath, config.DefaultAuthToken)

	cfg, rt := config.Load(map[string]string{
		"DB_TYPE":    "sqlite",
		"DB_URL":     dbPath,
		"DATA_DIR":   dataDir,
		"AUTH_TOKEN": "strong-env-admin-token",
	})
	db, err := bootstrapRuntime(cfg, rt, "strong-env-admin-token", "")
	if err == nil || db != nil {
		t.Fatalf("bootstrapRuntime with a persisted default auth_token returned %p, %v", db, err)
	}
	if !strings.Contains(err.Error(), "auth_token") {
		t.Fatalf("bootstrapRuntime error = %v, want auth_token context", err)
	}
	if strings.Contains(err.Error(), config.DefaultAuthToken) {
		t.Fatalf("bootstrapRuntime error leaks the token value: %v", err)
	}
}

// A persisted token that is not the shipped default but is trivially short
// must be rejected too: hydration bypasses config.Validate, so checking only
// the default value would let a tampered database install e.g. "secret".
func TestBootstrapRuntimeRejectsPersistedWeakAuthToken(t *testing.T) {
	_ = store.CloseDatabase()

	dataDir := t.TempDir()
	t.Cleanup(func() { _ = store.CloseDatabase() })
	dbPath := filepath.Join(dataDir, "bootstrap.db")
	seedPersistedAuthToken(t, dbPath, "short")

	cfg, rt := config.Load(map[string]string{
		"DB_TYPE":    "sqlite",
		"DB_URL":     dbPath,
		"DATA_DIR":   dataDir,
		"AUTH_TOKEN": "strong-env-admin-token",
	})
	_, err := bootstrapRuntime(cfg, rt, "strong-env-admin-token", "")
	if err == nil {
		t.Fatal("bootstrapRuntime accepted a persisted auth_token shorter than 8 bytes")
	}
	if !strings.Contains(err.Error(), "auth_token") {
		t.Fatalf("bootstrapRuntime error = %v, want auth_token context", err)
	}
	if strings.Contains(err.Error(), "short\"") || strings.Contains(err.Error(), "short ") {
		t.Fatalf("bootstrapRuntime error leaks the token value: %v", err)
	}
}

// A strong persisted token still wins over env (existing rotation behavior),
// and the conflict is reported without either value.
func TestBootstrapRuntimeUsesPersistedAuthTokenAndWarns(t *testing.T) {
	_ = store.CloseDatabase()

	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	dataDir := t.TempDir()
	t.Cleanup(func() { _ = store.CloseDatabase() })
	dbPath := filepath.Join(dataDir, "bootstrap.db")
	const persisted = "strong-persisted-admin-token"
	const envToken = "strong-env-admin-token"
	seedPersistedAuthToken(t, dbPath, persisted)

	cfg, rt := config.Load(map[string]string{
		"DB_TYPE":    "sqlite",
		"DB_URL":     dbPath,
		"DATA_DIR":   dataDir,
		"AUTH_TOKEN": envToken,
	})
	if _, err := bootstrapRuntime(cfg, rt, envToken, ""); err != nil {
		t.Fatalf("bootstrapRuntime: %v", err)
	}
	if rt.AuthToken != persisted {
		t.Fatalf("AuthToken = %q, want the persisted rotated token", rt.AuthToken)
	}
	output := logs.String()
	if !strings.Contains(output, "persisted auth_token overrides AUTH_TOKEN") {
		t.Fatalf("startup log missing the override warning: %s", output)
	}
	if strings.Contains(output, persisted) || strings.Contains(output, envToken) {
		t.Fatalf("startup log leaks a token value: %s", output)
	}
}

// When AUTH_TOKEN is unset, main generates a random token before validation
// and bootstrap persists it. The operator retrieves it from the 0600 handoff
// file, never from logs.
func TestBootstrapRuntimePersistsGeneratedAdminToken(t *testing.T) {
	_ = store.CloseDatabase()

	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	dataDir := t.TempDir()
	t.Cleanup(func() { _ = store.CloseDatabase() })
	dbPath := filepath.Join(dataDir, "bootstrap.db")

	cfg, rt := config.Load(map[string]string{
		"DB_TYPE":  "sqlite",
		"DB_URL":   dbPath,
		"DATA_DIR": dataDir,
	})
	if rt.AuthToken != config.DefaultAuthToken {
		t.Fatalf("precondition: AuthToken = %q, want the default placeholder", rt.AuthToken)
	}
	token, err := admintoken.Generate()
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	if len(token) != 2*admintoken.GeneratedBytes {
		t.Fatalf("generated token length = %d, want %d", len(token), 2*admintoken.GeneratedBytes)
	}
	rt.AuthToken = token

	db, err := bootstrapRuntime(cfg, rt, "", token)
	if err != nil {
		t.Fatalf("bootstrapRuntime: %v", err)
	}
	if rt.AuthToken != token {
		t.Fatalf("AuthToken = %q, want the generated token", rt.AuthToken)
	}
	var stored string
	if err := db.Get(&stored, "SELECT value FROM settings WHERE key = 'auth_token'"); err != nil {
		t.Fatalf("read persisted auth_token: %v", err)
	}
	if stored != `"`+token+`"` {
		t.Fatalf("persisted auth_token = %q, want the JSON-encoded generated token", stored)
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, admintoken.FileName))
	if err != nil {
		t.Fatalf("read handoff file: %v", err)
	}
	if strings.TrimSpace(string(raw)) != token {
		t.Fatalf("handoff file does not contain the generated token")
	}
	if strings.Contains(logs.String(), token) {
		t.Fatalf("startup log leaks the generated token")
	}
}

func TestAdminTokenGenerateIsRandom(t *testing.T) {
	first, err := admintoken.Generate()
	if err != nil {
		t.Fatalf("generate first: %v", err)
	}
	second, err := admintoken.Generate()
	if err != nil {
		t.Fatalf("generate second: %v", err)
	}
	if first == second {
		t.Fatal("two generated tokens are identical")
	}
	for _, token := range []string{first, second} {
		if len(token) != 2*admintoken.GeneratedBytes {
			t.Fatalf("token length = %d, want %d", len(token), 2*admintoken.GeneratedBytes)
		}
		for _, r := range token {
			if !strings.ContainsRune("0123456789abcdef", r) {
				t.Fatalf("token contains non-hex rune %q", r)
			}
		}
	}
}
