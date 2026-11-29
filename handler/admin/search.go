package admin

import (
	"net/http"
	"strings"
	"time"

	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/store"
	"github.com/go-chi/chi/v5"
)

// RegisterSearchRoutes registers all /api/search routes.
func RegisterSearchRoutes(r chi.Router, db *store.DB) {
	handler := &searchHandler{db: db}
	r.Post("/api/search", handler.search)
}

type searchHandler struct {
	db *store.DB
}

type searchRequestBody struct {
	Query string `json:"query"`
	Limit int    `json:"limit"`
}

// searchQueryMaxLength caps the trimmed query length before it is interpolated
// into a LIKE pattern. Prevents unbounded SQL pattern construction and guards
// against request-size abuse on the admin search surface.
const searchQueryMaxLength = 200

// accountPublicSelectColumns lists every accounts column EXCEPT the plaintext
// credentials (access_token, api_token). List/search endpoints pair this with
// store.CredentialFragmentsSelect() to expose masked secrets without ever scanning
// the full plaintext into Go memory. Mirrors service.SiteSelectColumns.
const accountPublicSelectColumns = `a.id, a.site_id, a.username, a.balance, a.balance_used,
	a.quota, a.unit_cost, a.value_score, a.status, a.is_pinned, a.sort_order,
	a.checkin_enabled, a.last_checkin_at, a.last_balance_refresh, a.oauth_provider,
	a.oauth_account_key, a.oauth_project_id, a.extra_config, a.created_at,
	a.updated_at, a.tags, a.remark`

// accountTokenPublicSelectColumns lists every account_tokens column EXCEPT the
// plaintext token. Paired with store.CredentialFragmentsSelect("at.token", ...).
const accountTokenPublicSelectColumns = `at.id, at.account_id, at.name, at.token_group,
	at.value_status, at.source, at.enabled, at.is_default, at.created_at, at.updated_at`

// POST /api/search
func (h *searchHandler) search(w http.ResponseWriter, r *http.Request) {
	// Search rows may include redacted credential projections and account
	// display metadata; never let an intermediary cache the response.
	setNoStore(w)
	var body searchRequestBody
	if err := decodeJSONRequest(r, &body); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"accounts":      []any{},
			"accountTokens": []any{},
			"sites":         []any{},
			"checkinLogs":   []any{},
			"proxyLogs":     []any{},
			"models":        []any{},
		})
		return
	}

	q := strings.TrimSpace(body.Query)
	if q == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"accounts":      []any{},
			"accountTokens": []any{},
			"sites":         []any{},
			"checkinLogs":   []any{},
			"proxyLogs":     []any{},
			"models":        []any{},
		})
		return
	}

	if len(q) > searchQueryMaxLength {
		writeError(w, http.StatusBadRequest, "search query too long (max 200 characters)")
		return
	}

	limit := body.Limit
	if limit <= 0 {
		limit = 20
	}
	perCategory := limit / 6
	if perCategory < 1 {
		perCategory = 1
	}
	if perCategory > 10 {
		perCategory = 10
	}

	// SQLite LIKE is case-insensitive for ASCII but PostgreSQL LIKE is
	// case-sensitive; normalize both sides with LOWER() so the same query
	// matches the same rows on both dialects.
	likePattern := "%" + strings.ToLower(q) + "%"

	// Search sites. Each query surfaces its error so a DB failure yields an
	// explicit HTTP 500 instead of an empty 200 (silent swallows from the old
	// queryRows helper masked real outages as "no results").
	sites, err := queryRowsErr(h.db, "SELECT "+service.SiteSelectColumns+" FROM sites WHERE LOWER(name) LIKE ? OR LOWER(url) LIKE ? OR LOWER(platform) LIKE ? LIMIT ?",
		likePattern, likePattern, likePattern, perCategory)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "search query failed")
		return
	}

	// Search accounts. Select only credential fragments (first4/last4/length)
	// instead of a.* — the plaintext access_token/api_token never cross the
	// DB→Go boundary, so a stray slog/metrics call cannot leak them. The masked
	// form is rebuilt in Go by redactSearchAccountSecrets().
	accounts, err := queryRowsErr(h.db,
		`SELECT `+accountPublicSelectColumns+`, `+
			store.CredentialFragmentsSelect(h.db, "a.access_token", "access_token")+`, `+
			store.CredentialFragmentsSelect(h.db, "a.api_token", "api_token")+`,
			s.name as site_name, s.platform as site_platform
		 FROM accounts a INNER JOIN sites s ON a.site_id = s.id
		 WHERE LOWER(a.username) LIKE ? OR LOWER(s.name) LIKE ? OR LOWER(s.platform) LIKE ?
		 LIMIT ?`,
		likePattern, likePattern, likePattern, perCategory)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "search query failed")
		return
	}

	// Search account tokens. Same fragment pattern for at.token.
	accountTokens, err := queryRowsErr(h.db,
		`SELECT `+accountTokenPublicSelectColumns+`, `+
			store.CredentialFragmentsSelect(h.db, "at.token", "token")+`,
			a.username as account_username, s.name as site_name
		 FROM account_tokens at
		 INNER JOIN accounts a ON at.account_id = a.id
		 INNER JOIN sites s ON a.site_id = s.id
		 WHERE LOWER(at.name) LIKE ? OR LOWER(coalesce(at.token_group,'')) LIKE ? OR LOWER(a.username) LIKE ? OR LOWER(s.name) LIKE ?
		 ORDER BY at.updated_at DESC LIMIT ?`,
		likePattern, likePattern, likePattern, likePattern, perCategory)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "search query failed")
		return
	}

	// Search checkin logs
	checkinLogs, err := queryRowsErr(h.db,
		`SELECT cl.*, a.username as account_username
		 FROM checkin_logs cl
		 INNER JOIN accounts a ON cl.account_id = a.id
		 WHERE LOWER(coalesce(cl.message,'')) LIKE ?
		 ORDER BY cl.created_at DESC LIMIT ?`,
		likePattern, perCategory)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "search query failed")
		return
	}

	// Search proxy logs
	proxyLogs, err := queryRowsErr(h.db,
		"SELECT * FROM proxy_logs WHERE created_at >= ? AND LOWER(coalesce(model_requested,'')) LIKE ? ORDER BY created_at DESC LIMIT ?",
		time.Now().UTC().AddDate(0, 0, -30).Format(time.RFC3339), likePattern, perCategory)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "search query failed")
		return
	}

	// Search models
	modelRows, err := queryRowsErr(h.db,
		`SELECT DISTINCT tma.model_name, COUNT(DISTINCT at.id) as token_count,
		        COUNT(DISTINCT a.id) as account_count, COUNT(DISTINCT s.id) as site_count
		 FROM token_model_availability tma
		 INNER JOIN account_tokens at ON tma.token_id = at.id
		 INNER JOIN accounts a ON at.account_id = a.id
		 INNER JOIN sites s ON a.site_id = s.id
		 WHERE LOWER(tma.model_name) LIKE ? AND tma.available = TRUE AND at.enabled = TRUE AND a.status = 'active'
		 GROUP BY tma.model_name
		 ORDER BY account_count DESC LIMIT ?`,
		likePattern, perCategory)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "search query failed")
		return
	}

	for _, row := range accounts {
		redactSearchAccountSecrets(row)
	}
	for _, row := range proxyLogs {
		omitProxyAttemptDetail(row)
	}
	for _, row := range sites {
		service.RedactSiteCredentials(row)
	}
	for _, row := range accountTokens {
		redactSearchTokenSecrets(row)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"accounts":      normalizeSlice(accounts),
		"accountTokens": normalizeSlice(accountTokens),
		"sites":         normalizeSlice(sites),
		"checkinLogs":   normalizeSlice(checkinLogs),
		"proxyLogs":     normalizeSlice(proxyLogs),
		"models":        normalizeSlice(modelRows),
	})
}

// redactSearchAccountSecrets rebuilds masked credentials from the
// prefix/suffix/length fragments selected by store.CredentialFragmentsSelect(), then
// applies the same service.RedactAccountSecrets policy used by GET /api/accounts
// so the search surface cannot grow a second, drifting credential field list.
// The plaintext access_token/api_token are never pulled from the DB; the shared
// pass additionally strips nested extraConfig credentials (oauth refreshToken,
// sub2apiAuth, passwordCipher, apiKey, ...).
func redactSearchAccountSecrets(row map[string]any) {
	if row == nil {
		return
	}
	if accessTokenLen := coerceInt64(row["accessTokenLen"]); accessTokenLen > 0 {
		row["accessTokenMasked"] = maskSecretFromFragments(row["accessTokenPrefix"], row["accessTokenSuffix"], accessTokenLen)
	}
	if apiTokenLen := coerceInt64(row["apiTokenLen"]); apiTokenLen > 0 {
		row["apiTokenMasked"] = maskSecretFromFragments(row["apiTokenPrefix"], row["apiTokenSuffix"], apiTokenLen)
	}
	service.RedactAccountSecrets(row)
}

// redactSearchTokenSecrets rebuilds the masked token from the prefix/suffix/
// length fragments selected by store.CredentialFragmentsSelect(). The plaintext
// token is never pulled from the DB.
func redactSearchTokenSecrets(row map[string]any) {
	if row == nil {
		return
	}
	if tokenLen := coerceInt64(row["tokenLen"]); tokenLen > 0 {
		row["tokenMasked"] = maskSecretFromFragments(row["tokenPrefix"], row["tokenSuffix"], tokenLen)
	}
}
