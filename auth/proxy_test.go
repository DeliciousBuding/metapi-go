package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/internal/sqlitetest"
	"github.com/deliciousbuding/metapi-go/store"
)

// ---------------------------------------------------------------------------
// extractProxyToken tests — token extraction from 4 sources with
// EXCLUSIVE Authorization priority semantics.
// ---------------------------------------------------------------------------

func newProxyRequest(method, path string, headers map[string]string, queryKey string) *http.Request {
	req := httptest.NewRequest(method, path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if queryKey != "" {
		q := req.URL.Query()
		q.Set("key", queryKey)
		req.URL.RawQuery = q.Encode()
	}
	return req
}

func TestExtractProxyToken_AuthorizationBearer(t *testing.T) {
	req := newProxyRequest("GET", "/v1/models", map[string]string{
		"Authorization": "Bearer sk-managed-key-123",
	}, "")
	if got := extractProxyToken(req); got != "sk-managed-key-123" {
		t.Errorf("expected sk-managed-key-123, got %q", got)
	}
}

func TestExtractProxyToken_AuthorizationBearerLowercase(t *testing.T) {
	// Proxy auth uses case-INSENSITIVE regex for "Bearer "
	req := newProxyRequest("GET", "/v1/models", map[string]string{
		"Authorization": "bearer sk-managed-key-123",
	}, "")
	if got := extractProxyToken(req); got != "sk-managed-key-123" {
		t.Errorf("expected sk-managed-key-123 from lowercase bearer, got %q", got)
	}
}

func TestExtractProxyToken_AuthorizationBearerMixedCase(t *testing.T) {
	req := newProxyRequest("GET", "/v1/models", map[string]string{
		"Authorization": "BEARER sk-managed-key-123",
	}, "")
	if got := extractProxyToken(req); got != "sk-managed-key-123" {
		t.Errorf("expected sk-managed-key-123 from uppercase BEARER, got %q", got)
	}
}

func TestExtractProxyToken_AuthorizationBearerExtraWhitespace(t *testing.T) {
	// Regex /^Bearer\s+/i matches any whitespace after "Bearer"
	req := newProxyRequest("GET", "/v1/models", map[string]string{
		"Authorization": "Bearer    sk-managed-key-123",
	}, "")
	if got := extractProxyToken(req); got != "sk-managed-key-123" {
		t.Errorf("expected sk-managed-key-123 with extra whitespace, got %q", got)
	}
}

func TestExtractProxyToken_AuthorizationBearerTrim(t *testing.T) {
	// Token should be trimmed after Bearer prefix removal
	req := newProxyRequest("GET", "/v1/models", map[string]string{
		"Authorization": "Bearer   sk-managed-key-123   ",
	}, "")
	if got := extractProxyToken(req); got != "sk-managed-key-123" {
		t.Errorf("expected sk-managed-key-123 (trimmed), got %q", got)
	}
}

func TestExtractProxyToken_AuthorizationExclusive(t *testing.T) {
	// If Authorization is present, it is the EXCLUSIVE source — even if Bearer
	// token ends up empty, NO fallback to x-api-key or other headers.
	req := newProxyRequest("GET", "/v1/models", map[string]string{
		"Authorization": "Bearer ",
		"x-api-key":     "sk-valid-key",
	}, "")
	if got := extractProxyToken(req); got != "" {
		t.Errorf("expected empty (exclusive Authorization), got %q", got)
	}
}

func TestExtractProxyToken_AuthorizationBearerOnly(t *testing.T) {
	// "Bearer " with nothing after it (just whitespace)
	req := newProxyRequest("GET", "/v1/models", map[string]string{
		"Authorization": "Bearer ",
	}, "")
	if got := extractProxyToken(req); got != "" {
		t.Errorf("expected empty, got %q", got)
	}
}

func TestExtractProxyToken_AuthorizationNoBearerPrefix(t *testing.T) {
	// Authorization without "Bearer " prefix — the regex won't match, so the
	// whole value is treated as token (since regex replaces nothing).
	req := newProxyRequest("GET", "/v1/models", map[string]string{
		"Authorization": "sk-direct-key",
	}, "")
	if got := extractProxyToken(req); got != "sk-direct-key" {
		t.Errorf("expected sk-direct-key (no Bearer prefix), got %q", got)
	}
}

func TestExtractProxyToken_XApiKey(t *testing.T) {
	// x-api-key header when Authorization is absent
	req := newProxyRequest("GET", "/v1/models", map[string]string{
		"x-api-key": "sk-api-key-123",
	}, "")
	if got := extractProxyToken(req); got != "sk-api-key-123" {
		t.Errorf("expected sk-api-key-123 from x-api-key, got %q", got)
	}
}

func TestExtractProxyToken_XApiKeyTrimmed(t *testing.T) {
	req := newProxyRequest("GET", "/v1/models", map[string]string{
		"x-api-key": "  sk-api-key-123  ",
	}, "")
	if got := extractProxyToken(req); got != "sk-api-key-123" {
		t.Errorf("expected sk-api-key-123 (trimmed), got %q", got)
	}
}

func TestExtractProxyToken_XApiKeyEmpty(t *testing.T) {
	req := newProxyRequest("GET", "/v1/models", map[string]string{
		"x-api-key": "   ",
	}, "")
	if got := extractProxyToken(req); got != "" {
		t.Errorf("expected empty (whitespace x-api-key), got %q", got)
	}
}

func TestExtractProxyToken_XGoogleApiKey(t *testing.T) {
	// x-goog-api-key header when Authorization and x-api-key are absent
	req := newProxyRequest("GET", "/v1/models", map[string]string{
		"x-goog-api-key": "sk-goog-key-123",
	}, "")
	if got := extractProxyToken(req); got != "sk-goog-key-123" {
		t.Errorf("expected sk-goog-key-123 from x-goog-api-key, got %q", got)
	}
}

func TestExtractProxyToken_XGoogleApiKeyTrimmed(t *testing.T) {
	req := newProxyRequest("GET", "/v1/models", map[string]string{
		"x-goog-api-key": "  sk-goog-key-123  ",
	}, "")
	if got := extractProxyToken(req); got != "sk-goog-key-123" {
		t.Errorf("expected sk-goog-key-123 (trimmed), got %q", got)
	}
}

func TestExtractProxyToken_QueryKey(t *testing.T) {
	// ?key= query parameter when all headers are absent
	req := newProxyRequest("GET", "/v1/models", nil, "sk-query-key-123")
	if got := extractProxyToken(req); got != "sk-query-key-123" {
		t.Errorf("expected sk-query-key-123 from query, got %q", got)
	}
}

func TestExtractProxyToken_QueryKeyTrimmed(t *testing.T) {
	req := newProxyRequest("GET", "/v1/models", nil, "  sk-query-key-123  ")
	if got := extractProxyToken(req); got != "sk-query-key-123" {
		t.Errorf("expected sk-query-key-123 (trimmed query), got %q", got)
	}
}

func TestExtractProxyToken_NoTokenSource(t *testing.T) {
	req := newProxyRequest("GET", "/v1/models", nil, "")
	if got := extractProxyToken(req); got != "" {
		t.Errorf("expected empty (no token source), got %q", got)
	}
}

func TestExtractProxyToken_XApiKeyPriorityOverXGoogleApiKey(t *testing.T) {
	// x-api-key takes priority over x-goog-api-key when Authorization is absent
	req := newProxyRequest("GET", "/v1/models", map[string]string{
		"x-api-key":      "sk-api-key-first",
		"x-goog-api-key": "sk-goog-key-second",
	}, "")
	if got := extractProxyToken(req); got != "sk-api-key-first" {
		t.Errorf("expected x-api-key value, got %q", got)
	}
}

func TestExtractProxyToken_XApiKeyPriorityOverQuery(t *testing.T) {
	req := newProxyRequest("GET", "/v1/models", map[string]string{
		"x-api-key": "sk-api-key-first",
	}, "sk-query-key-second")
	if got := extractProxyToken(req); got != "sk-api-key-first" {
		t.Errorf("expected x-api-key value, got %q", got)
	}
}

func TestExtractProxyToken_XGoogleApiKeyPriorityOverQuery(t *testing.T) {
	req := newProxyRequest("GET", "/v1/models", map[string]string{
		"x-goog-api-key": "sk-goog-key-first",
	}, "sk-query-key-second")
	if got := extractProxyToken(req); got != "sk-goog-key-first" {
		t.Errorf("expected x-goog-api-key value, got %q", got)
	}
}

// ---------------------------------------------------------------------------
// AuthorizeDownstreamToken tests — global token and error cases (no DB)
// ---------------------------------------------------------------------------

// proxyCfg returns runtime settings carrying the global proxy token for
// proxy auth tests. AuthorizeDownstreamToken takes the snapshot directly;
// the ProxyAuth middleware reads it from the global atomic pointer (see the
// publish sites below).
func proxyCfg(proxyToken string) *config.RuntimeSettings {
	return &config.RuntimeSettings{
		ProxyToken: proxyToken,
	}
}

func TestAuthorizeDownstreamToken_EmptyToken(t *testing.T) {
	result := AuthorizeDownstreamToken(nil, "", proxyCfg("global-secret"))
	if result.OK {
		t.Error("expected OK=false for empty token")
	}
	if result.StatusCode != 401 {
		t.Errorf("expected 401, got %d", result.StatusCode)
	}
	if result.Reason != "missing" {
		t.Errorf("expected reason=missing, got %q", result.Reason)
	}
}

func TestAuthorizeDownstreamToken_WhitespaceOnlyToken(t *testing.T) {
	result := AuthorizeDownstreamToken(nil, "   ", proxyCfg("global-secret"))
	if result.OK {
		t.Error("expected OK=false for whitespace-only token")
	}
	if result.StatusCode != 401 {
		t.Errorf("expected 401, got %d", result.StatusCode)
	}
}

func TestAuthorizeDownstreamToken_RootKeyRequiresMigration(t *testing.T) {
	db := sqlitetest.Open(t)
	rt := proxyCfg("global-secret")
	if result := AuthorizeDownstreamToken(db, "global-secret", rt); result.OK || result.StatusCode != 401 {
		t.Fatal("unmanaged root credential was accepted")
	}
	if err := store.MigrateLegacyProxyToken(db, rt, 0); err != nil {
		t.Fatal(err)
	}
	result := AuthorizeDownstreamToken(db, "global-secret", rt)
	if !result.OK {
		t.Fatalf("expected OK=true, got error: %s (code=%d)", result.Error, result.StatusCode)
	}
	if result.Source != "managed" {
		t.Errorf("expected source=managed, got %q", result.Source)
	}
	if result.Key == nil {
		t.Fatal("migrated key has no managed identity")
	}
	if len(result.Policy.SupportedModels) != 1 || result.Policy.SupportedModels[0] != "*" {
		t.Error("migrated token lost full model access")
	}
}

func TestAuthorizeDownstreamToken_DatabaseFailureRejectsRootCredential(t *testing.T) {
	result := AuthorizeDownstreamToken(nil, "synthetic-root", proxyCfg("synthetic-root"))
	if result.OK || result.StatusCode != 503 || result.Reason != "unavailable" {
		t.Fatalf("database outage result: %+v", result)
	}
}

func TestAuthorizeDownstreamToken_UnknownToken(t *testing.T) {
	// Unknown token that is neither a managed key nor the global proxy token
	db := sqlitetest.Open(t)
	result := AuthorizeDownstreamToken(db, "unknown-key-12345", proxyCfg("global-secret"))
	if result.OK {
		t.Error("expected OK=false for unknown token")
	}
	if result.StatusCode != 401 {
		t.Errorf("expected 401, got %d", result.StatusCode)
	}
	if result.Reason != "invalid" {
		t.Errorf("expected reason=invalid, got %q", result.Reason)
	}
	if !strings.Contains(result.Error, "Invalid API key") {
		t.Errorf("expected 'Invalid API key' error, got %q", result.Error)
	}
}

// ---------------------------------------------------------------------------
// AuthorizeDownstreamToken DB-backed tests — managed key scenarios.
// These insert rows into downstream_api_keys and test the full auth flow.
// ---------------------------------------------------------------------------

// insertTestKey inserts a downstream_api_key row and returns the ID.
func insertTestKey(t *testing.T, db *store.DB, key string, enabled bool, maxCost *float64, usedCost float64, maxRequests *int64, usedRequests int64, expiresAt *string) int64 {
	t.Helper()

	now := "2026-07-04T00:00:00Z"
	res, err := db.Exec(
		`INSERT INTO downstream_api_keys
		 (name, key, enabled, expires_at, max_cost, used_cost, max_requests, used_requests,
		  supported_models, allowed_route_ids, site_weight_multipliers, excluded_site_ids, excluded_credential_refs,
		  created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, '[]', '[]', '{}', '[]', '[]', ?, ?)`,
		"test-key-"+key, key, enabled, expiresAt, maxCost, usedCost, maxRequests, usedRequests,
		now, now,
	)
	if err != nil {
		t.Fatalf("insert test key: %v", err)
	}
	id, _ := res.LastInsertId()
	return id
}

func TestAuthorizeDownstreamToken_ManagedKeyMatch(t *testing.T) {
	db := sqlitetest.Open(t)
	id := insertTestKey(t, db, "sk-managed-valid", true, nil, 0, nil, 0, nil)

	result := AuthorizeDownstreamToken(db, "sk-managed-valid", proxyCfg("global-secret"))
	if !result.OK {
		t.Fatalf("expected OK=true, got error: %s (code=%d)", result.Error, result.StatusCode)
	}
	if result.Source != "managed" {
		t.Errorf("expected source=managed, got %q", result.Source)
	}
	if result.Key == nil {
		t.Fatal("expected Key to be non-nil for managed key")
	}
	if result.Key.ID != id {
		t.Errorf("expected key ID=%d, got %d", id, result.Key.ID)
	}
	// Managed keys have DenyAllWhenEmpty=true
	if !result.Policy.DenyAllWhenEmpty {
		t.Error("expected DenyAllWhenEmpty=true for managed key policy")
	}
}

func TestAuthorizeDownstreamToken_ManagedKeyDisabled(t *testing.T) {
	db := sqlitetest.Open(t)
	insertTestKey(t, db, "sk-disabled-key", false, nil, 0, nil, 0, nil)

	result := AuthorizeDownstreamToken(db, "sk-disabled-key", proxyCfg("global-secret"))
	if result.OK {
		t.Error("expected OK=false for disabled key")
	}
	if result.StatusCode != 403 {
		t.Errorf("expected 403, got %d", result.StatusCode)
	}
	if result.Reason != "disabled" {
		t.Errorf("expected reason=disabled, got %q", result.Reason)
	}
	if !strings.Contains(result.Error, "disabled") {
		t.Errorf("expected 'disabled' error, got %q", result.Error)
	}
}

func TestAuthorizeDownstreamToken_ManagedKeyExpired(t *testing.T) {
	db := sqlitetest.Open(t)
	// Set expires_at to a past date
	expiredAt := "2020-01-01T00:00:00Z"
	insertTestKey(t, db, "sk-managed-expired", true, nil, 0, nil, 0, &expiredAt)

	result := AuthorizeDownstreamToken(db, "sk-managed-expired", proxyCfg("global-secret"))
	if result.OK {
		t.Error("expected OK=false for expired key")
	}
	if result.StatusCode != 403 {
		t.Errorf("expected 403, got %d", result.StatusCode)
	}
	if result.Reason != "expired" {
		t.Errorf("expected reason=expired, got %q", result.Reason)
	}
	if !strings.Contains(result.Error, "expired") {
		t.Errorf("expected 'expired' error, got %q", result.Error)
	}
}

func TestAuthorizeDownstreamToken_ManagedKeyNotExpired(t *testing.T) {
	db := sqlitetest.Open(t)
	// Set expires_at to a future date
	futureExpiry := "2099-12-31T23:59:59Z"
	insertTestKey(t, db, "sk-managed-future", true, nil, 0, nil, 0, &futureExpiry)

	result := AuthorizeDownstreamToken(db, "sk-managed-future", proxyCfg("global-secret"))
	if !result.OK {
		t.Fatalf("expected OK=true for non-expired key, got error: %s (code=%d)", result.Error, result.StatusCode)
	}
	if result.Source != "managed" {
		t.Errorf("expected source=managed, got %q", result.Source)
	}
}

func TestAuthorizeDownstreamToken_ManagedKeyOverCost(t *testing.T) {
	db := sqlitetest.Open(t)
	maxCost := 10.0
	usedCost := 10.0 // usedCost >= maxCost → over_cost
	insertTestKey(t, db, "sk-overcost-key", true, &maxCost, usedCost, nil, 0, nil)

	result := AuthorizeDownstreamToken(db, "sk-overcost-key", proxyCfg("global-secret"))
	if result.OK {
		t.Error("expected OK=false for over-cost key")
	}
	if result.StatusCode != 429 {
		t.Errorf("expected 429, got %d", result.StatusCode)
	}
	if result.Reason != "over_cost" {
		t.Errorf("expected reason=over_cost, got %q", result.Reason)
	}
	if !strings.Contains(result.Error, "max cost") {
		t.Errorf("expected 'max cost' error, got %q", result.Error)
	}
}

func TestAuthorizeDownstreamToken_ManagedKeyMaxCostZero_ImmediateBlock(t *testing.T) {
	db := sqlitetest.Open(t)
	// max_cost=0 with used_cost=0 → usedCost (0) >= maxCost (0) → blocked immediately
	maxCost := 0.0
	insertTestKey(t, db, "sk-costzero-key", true, &maxCost, 0, nil, 0, nil)

	result := AuthorizeDownstreamToken(db, "sk-costzero-key", proxyCfg("global-secret"))
	if result.OK {
		t.Error("expected OK=false for max_cost=0 key")
	}
	if result.Reason != "over_cost" {
		t.Errorf("expected reason=over_cost, got %q", result.Reason)
	}
}

func TestAuthorizeDownstreamToken_ManagedKeyOverRequests(t *testing.T) {
	db := sqlitetest.Open(t)
	maxRequests := int64(100)
	usedRequests := int64(100) // usedRequests >= maxRequests → over_requests
	insertTestKey(t, db, "sk-managed-overreq", true, nil, 0, &maxRequests, usedRequests, nil)

	result := AuthorizeDownstreamToken(db, "sk-managed-overreq", proxyCfg("global-secret"))
	if result.OK {
		t.Error("expected OK=false for over-requests key")
	}
	if result.StatusCode != 429 {
		t.Errorf("expected 429, got %d", result.StatusCode)
	}
	if result.Reason != "over_requests" {
		t.Errorf("expected reason=over_requests, got %q", result.Reason)
	}
	if !strings.Contains(result.Error, "max requests") {
		t.Errorf("expected 'max requests' error, got %q", result.Error)
	}
}

func TestAuthorizeDownstreamToken_ManagedKeyMaxRequestsZero_ImmediateBlock(t *testing.T) {
	db := sqlitetest.Open(t)
	// max_requests=0 with used_requests=0 → usedRequests (0) >= maxRequests (0) → blocked immediately
	maxRequests := int64(0)
	insertTestKey(t, db, "sk-managed-reqzero", true, nil, 0, &maxRequests, 0, nil)

	result := AuthorizeDownstreamToken(db, "sk-managed-reqzero", proxyCfg("global-secret"))
	if result.OK {
		t.Error("expected OK=false for max_requests=0 key")
	}
	if result.Reason != "over_requests" {
		t.Errorf("expected reason=over_requests, got %q", result.Reason)
	}
}

func TestAuthorizeDownstreamToken_ManagedKeyUnderLimits(t *testing.T) {
	db := sqlitetest.Open(t)
	// Under cost and request limits — should pass
	maxCost := 100.0
	usedCost := 50.0
	maxRequests := int64(1000)
	usedRequests := int64(500)
	insertTestKey(t, db, "sk-managed-under", true, &maxCost, usedCost, &maxRequests, usedRequests, nil)

	result := AuthorizeDownstreamToken(db, "sk-managed-under", proxyCfg("global-secret"))
	if !result.OK {
		t.Fatalf("expected OK=true for under-limits key, got error: %s", result.Error)
	}
	if result.Source != "managed" {
		t.Errorf("expected source=managed, got %q", result.Source)
	}
}

func TestAuthorizeDownstreamToken_GlobalTokenTakesPriorityOverManaged(t *testing.T) {
	db := sqlitetest.Open(t)
	// If a managed key has the SAME value as the global proxy token,
	// the managed key should be found first (it's checked before global fallback).
	insertTestKey(t, db, "shared-token", true, nil, 0, nil, 0, nil)

	result := AuthorizeDownstreamToken(db, "shared-token", proxyCfg("shared-token"))
	if !result.OK {
		t.Fatalf("expected OK=true, got: %s", result.Error)
	}
	// Managed key is checked first, so it should win
	if result.Source != "managed" {
		t.Errorf("expected source=managed (managed key checked before global), got %q", result.Source)
	}
}

// ---------------------------------------------------------------------------
// ProxyAuth middleware integration tests
// ---------------------------------------------------------------------------

func proxyAuthMiddlewareHelper(t *testing.T, db *store.DB, rt *config.RuntimeSettings, headers map[string]string, queryKey string) *httptest.ResponseRecorder {
	t.Helper()
	config.SetRuntime(rt)
	t.Cleanup(func() { config.SetRuntime(nil) })
	middleware := ProxyAuth(db)

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Verify proxy auth context is stored
		pac := GetProxyAuth(r.Context())
		if pac == nil {
			t.Error("expected ProxyAuthContext in handler context")
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))

	req := newProxyRequest("POST", "/v1/chat/completions", headers, queryKey)

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w
}

func TestProxyAuthMiddleware_MigratedRootToken(t *testing.T) {
	db := sqlitetest.Open(t)
	cfg := proxyCfg("global-secret")
	if err := store.MigrateLegacyProxyToken(db, cfg, 0); err != nil {
		t.Fatal(err)
	}
	w := proxyAuthMiddlewareHelper(t, db, cfg, map[string]string{
		"Authorization": "Bearer global-secret",
	}, "")
	if w.Code != http.StatusOK {
		t.Errorf("expected 200 for global token, got %d: %s", w.Code, w.Body.String())
	}
}

func TestProxyAuthMiddleware_UnknownToken(t *testing.T) {
	db := sqlitetest.Open(t)
	cfg := proxyCfg("global-secret")
	w := proxyAuthMiddlewareHelper(t, db, cfg, map[string]string{
		"Authorization": "Bearer unknown-token",
	}, "")
	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for unknown token (OpenAI convention), got %d", w.Code)
	}
	// The /v1 auth surface must answer with the OpenAI error envelope, not a
	// bare string: SDKs and upstream-relay integrations parse error.message.
	var body struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
			Code    string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal error body: %v (body=%q)", err, w.Body.String())
	}
	if body.Error.Message == "" || body.Error.Type != "authentication_error" || body.Error.Code != "invalid_api_key" {
		t.Errorf("error envelope = %+v, want authentication_error/invalid_api_key", body.Error)
	}
}

func TestProxyAuthMiddleware_EmptyToken_401(t *testing.T) {
	// No Authorization, no other token source → empty token → 401
	// Does NOT need DB — returns early before AuthorizeDownstreamToken.
	cfg := proxyCfg("global-secret")
	w := proxyAuthMiddlewareHelper(t, nil, cfg, nil, "")
	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for empty token, got %d", w.Code)
	}
}

func TestProxyAuthMiddleware_XApiKey(t *testing.T) {
	db := sqlitetest.Open(t)
	insertTestKey(t, db, "global-secret", true, nil, 0, nil, 0, nil)
	cfg := proxyCfg("global-secret")
	w := proxyAuthMiddlewareHelper(t, db, cfg, map[string]string{
		"x-api-key": "global-secret",
	}, "")
	if w.Code != http.StatusOK {
		t.Errorf("expected 200 for x-api-key, got %d: %s", w.Code, w.Body.String())
	}
}

func TestProxyAuthMiddleware_AuthorizationExclusive_EmptyToken(t *testing.T) {
	// Authorization: Bearer (empty) + x-api-key: valid → Authorization is exclusive,
	// token is empty → 401, does NOT fall back to x-api-key.
	// Does NOT need DB — returns early before AuthorizeDownstreamToken.
	cfg := proxyCfg("global-secret")
	w := proxyAuthMiddlewareHelper(t, nil, cfg, map[string]string{
		"Authorization": "Bearer ",
		"x-api-key":     "global-secret",
	}, "")
	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 (Authorization exclusive, empty token), got %d", w.Code)
	}
}

func TestProxyAuthMiddleware_ManagedKey(t *testing.T) {
	db := sqlitetest.Open(t)
	insertTestKey(t, db, "sk-managed-mw", true, nil, 0, nil, 0, nil)

	cfg := proxyCfg("global-secret")
	w := proxyAuthMiddlewareHelper(t, db, cfg, map[string]string{
		"Authorization": "Bearer sk-managed-mw",
	}, "")
	if w.Code != http.StatusOK {
		t.Errorf("expected 200 for managed key, got %d: %s", w.Code, w.Body.String())
	}
}

func TestProxyAuthMiddleware_ManagedKeyDisabled_403(t *testing.T) {
	db := sqlitetest.Open(t)
	insertTestKey(t, db, "sk-mw-disabled", false, nil, 0, nil, 0, nil)

	cfg := proxyCfg("global-secret")
	w := proxyAuthMiddlewareHelper(t, db, cfg, map[string]string{
		"Authorization": "Bearer sk-mw-disabled",
	}, "")
	if w.Code != http.StatusForbidden {
		t.Errorf("expected 403 for disabled managed key, got %d", w.Code)
	}
}

func TestProxyAuthMiddleware_ResponseContentType(t *testing.T) {
	// Does NOT need DB — empty token returns early.
	cfg := proxyCfg("global-secret")
	w := proxyAuthMiddlewareHelper(t, nil, cfg, nil, "")
	ct := w.Header().Get("Content-Type")
	if !strings.Contains(ct, "application/json") {
		t.Errorf("expected application/json Content-Type, got %q", ct)
	}
}

func TestAuthorizeDownstreamToken_ManagedKeyProxyURL(t *testing.T) {
	db := sqlitetest.Open(t)
	now := "2026-07-04T00:00:00Z"
	proxyURL := "http://key-proxy:9090"
	_, err := db.Exec(
		`INSERT INTO downstream_api_keys
		 (name, key, enabled, expires_at, max_cost, used_cost, max_requests, used_requests, proxy_url,
		  supported_models, allowed_route_ids, site_weight_multipliers, excluded_site_ids, excluded_credential_refs,
		  created_at, updated_at)
		 VALUES (?, ?, TRUE, NULL, NULL, 0, NULL, 0, ?, '[]', '[]', '{}', '[]', '[]', ?, ?)`,
		"proxy-key", "sk-with-proxy", proxyURL, now, now,
	)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}

	result := AuthorizeDownstreamToken(db, "sk-with-proxy", proxyCfg("global-secret"))
	if !result.OK {
		t.Fatalf("expected OK, got %s", result.Error)
	}
	if result.Key == nil || result.Key.ProxyURL == nil || *result.Key.ProxyURL != proxyURL {
		t.Fatalf("Key.ProxyURL = %#v, want %q", result.Key, proxyURL)
	}
}

func TestAuthorizeDownstreamToken_ManagedKeyProxyURLWhitespaceInherits(t *testing.T) {
	db := sqlitetest.Open(t)
	now := "2026-07-04T00:00:00Z"
	_, err := db.Exec(
		`INSERT INTO downstream_api_keys
		 (name, key, enabled, expires_at, max_cost, used_cost, max_requests, used_requests, proxy_url,
		  supported_models, allowed_route_ids, site_weight_multipliers, excluded_site_ids, excluded_credential_refs,
		  created_at, updated_at)
		 VALUES (?, ?, TRUE, NULL, NULL, 0, NULL, 0, '   ', '[]', '[]', '{}', '[]', '[]', ?, ?)`,
		"proxy-blank", "sk-blank-proxy", now, now,
	)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}

	result := AuthorizeDownstreamToken(db, "sk-blank-proxy", proxyCfg("global-secret"))
	if !result.OK {
		t.Fatalf("expected OK, got %s", result.Error)
	}
	if result.Key == nil {
		t.Fatal("expected key")
	}
	if result.Key.ProxyURL != nil {
		t.Fatalf("whitespace proxy_url should inherit (nil), got %#v", *result.Key.ProxyURL)
	}
}

func TestProxyAuthMiddleware_PropagatesKeyProxyURL(t *testing.T) {
	db := sqlitetest.Open(t)
	now := "2026-07-04T00:00:00Z"
	proxyURL := "socks5://key-proxy:1080"
	_, err := db.Exec(
		`INSERT INTO downstream_api_keys
		 (name, key, enabled, expires_at, max_cost, used_cost, max_requests, used_requests, proxy_url,
		  supported_models, allowed_route_ids, site_weight_multipliers, excluded_site_ids, excluded_credential_refs,
		  created_at, updated_at)
		 VALUES (?, ?, TRUE, NULL, NULL, 0, NULL, 0, ?, '[]', '[]', '{}', '[]', '[]', ?, ?)`,
		"mw-proxy", "sk-mw-proxy", proxyURL, now, now,
	)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}

	config.SetRuntime(proxyCfg("global-secret"))
	t.Cleanup(func() { config.SetRuntime(nil) })
	middleware := ProxyAuth(db)
	var captured *ProxyAuthContext
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = GetProxyAuth(r.Context())
		w.WriteHeader(http.StatusOK)
	}))
	req := newProxyRequest("POST", "/v1/chat/completions", map[string]string{
		"Authorization": "Bearer sk-mw-proxy",
	}, "")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	if captured == nil || captured.ProxyURL == nil || *captured.ProxyURL != proxyURL {
		t.Fatalf("captured ProxyURL = %#v, want %q", captured, proxyURL)
	}
}

// ---------------------------------------------------------------------------
// #512 — admission deny must not burn used_requests / max_requests quota
// ---------------------------------------------------------------------------

func insertTestKeyWithRPM(t *testing.T, db *store.DB, key string, maxRequests *int64, usedRequests int64, maxRPM *int64, maxTPM *int64) int64 {
	t.Helper()
	now := "2026-07-04T00:00:00Z"
	res, err := db.Exec(
		`INSERT INTO downstream_api_keys
		 (name, key, enabled, expires_at, max_cost, used_cost, max_requests, used_requests,
		  max_rpm, max_tpm,
		  supported_models, allowed_route_ids, site_weight_multipliers, excluded_site_ids, excluded_credential_refs,
		  created_at, updated_at)
		 VALUES (?, ?, TRUE, NULL, NULL, 0, ?, ?, ?, ?, '[]', '[]', '{}', '[]', '[]', ?, ?)`,
		"test-key-"+key, key, maxRequests, usedRequests, maxRPM, maxTPM, now, now,
	)
	if err != nil {
		t.Fatalf("insert test key with rpm: %v", err)
	}
	id, _ := res.LastInsertId()
	return id
}

func readUsedRequests(t *testing.T, db *store.DB, id int64) int64 {
	t.Helper()
	var used int64
	err := db.QueryRow(`SELECT COALESCE(used_requests, 0) FROM downstream_api_keys WHERE id = ?`, id).Scan(&used)
	if err != nil {
		t.Fatalf("read used_requests: %v", err)
	}
	return used
}

func TestProxyAuthMiddleware_AdmissionDenyDoesNotBurnUsedRequests(t *testing.T) {
	db := sqlitetest.Open(t)
	ResetKeyAdmissionForTest()
	t.Cleanup(ResetKeyAdmissionForTest)

	maxRPM := int64(1)
	maxRequests := int64(100)
	id := insertTestKeyWithRPM(t, db, "sk-adm-deny", &maxRequests, 0, &maxRPM, nil)

	config.SetRuntime(proxyCfg("global-secret"))
	t.Cleanup(func() { config.SetRuntime(nil) })
	middleware := ProxyAuth(db)
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// First request: admission allows → used_requests +1
	req1 := newProxyRequest("POST", "/v1/chat/completions", map[string]string{
		"Authorization": "Bearer sk-adm-deny",
	}, "")
	w1 := httptest.NewRecorder()
	handler.ServeHTTP(w1, req1)
	if w1.Code != http.StatusOK {
		t.Fatalf("first request expected 200, got %d: %s", w1.Code, w1.Body.String())
	}
	if got := readUsedRequests(t, db, id); got != 1 {
		t.Fatalf("after allow used_requests=%d, want 1", got)
	}

	// Second request: over_rpm 429 → used_requests must stay 1 (no burn)
	req2 := newProxyRequest("POST", "/v1/chat/completions", map[string]string{
		"Authorization": "Bearer sk-adm-deny",
	}, "")
	w2 := httptest.NewRecorder()
	handler.ServeHTTP(w2, req2)
	if w2.Code != http.StatusTooManyRequests {
		t.Fatalf("second request expected 429, got %d: %s", w2.Code, w2.Body.String())
	}
	if ra := w2.Header().Get("Retry-After"); ra == "" {
		t.Fatal("expected Retry-After header on 429")
	}
	if got := readUsedRequests(t, db, id); got != 1 {
		t.Fatalf("after admit deny used_requests=%d, want 1 (unchanged)", got)
	}
}

func TestProxyAuthMiddleware_AdmissionAllowIncrementsUsedRequestsOnce(t *testing.T) {
	db := sqlitetest.Open(t)
	ResetKeyAdmissionForTest()
	t.Cleanup(ResetKeyAdmissionForTest)

	maxRPM := int64(10)
	maxRequests := int64(100)
	id := insertTestKeyWithRPM(t, db, "sk-adm-allow", &maxRequests, 5, &maxRPM, nil)

	cfg := proxyCfg("global-secret")
	w := proxyAuthMiddlewareHelper(t, db, cfg, map[string]string{
		"Authorization": "Bearer sk-adm-allow",
	}, "")
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if got := readUsedRequests(t, db, id); got != 6 {
		t.Fatalf("after allow used_requests=%d, want 6 (exactly +1)", got)
	}
}

func TestProxyAuthMiddleware_AdmissionDenyFromZeroDoesNotIncrement(t *testing.T) {
	// Pure deny case: fill RPM window without going through ProxyAuth consume path
	// by pre-saturating GlobalKeyAdmission, then hit middleware once.
	db := sqlitetest.Open(t)
	ResetKeyAdmissionForTest()
	t.Cleanup(ResetKeyAdmissionForTest)

	maxRPM := int64(1)
	maxRequests := int64(50)
	id := insertTestKeyWithRPM(t, db, "sk-adm-prefill", &maxRequests, 0, &maxRPM, nil)

	// Saturate admission window for this key id without consuming DB quota.
	if d := GlobalKeyAdmission.Allow(context.Background(), id, &maxRPM, nil, 0); !d.Allowed {
		t.Fatalf("prefill should allow once: %#v", d)
	}

	cfg := proxyCfg("global-secret")
	w := proxyAuthMiddlewareHelper(t, db, cfg, map[string]string{
		"Authorization": "Bearer sk-adm-prefill",
	}, "")
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after prefilled rpm, got %d: %s", w.Code, w.Body.String())
	}
	if got := readUsedRequests(t, db, id); got != 0 {
		t.Fatalf("admit deny from zero used_requests=%d, want 0", got)
	}
}

func TestProxyAuthPersistedIPAllowlist(t *testing.T) {
	db := sqlitetest.Open(t)
	key := "fixture-policy"
	id := insertTestKey(t, db, key, true, nil, 0, nil, 0, nil)
	for _, tc := range []struct {
		acl  string
		code int
	}{{"", 200}, {"192.0.2.0/24", 200}, {"bad/24", 403}, {"192.0.2.0/24,bad", 403}, {",", 403}} {
		if _, err := db.Exec(`UPDATE downstream_api_keys SET ip_allowlist=? WHERE id=?`, tc.acl, id); err != nil {
			t.Fatal(err)
		}
		rec := proxyAuthMiddlewareHelper(t, db, proxyCfg(""), map[string]string{"x-api-key": key}, "")
		if rec.Code != tc.code {
			t.Fatalf("persisted ACL %q: %d want %d", tc.acl, rec.Code, tc.code)
		}
		if tc.code == 403 && !strings.Contains(rec.Body.String(), "ip_not_allowed") {
			t.Fatalf("unexpected denial: %s", rec.Body.String())
		}
	}
}
