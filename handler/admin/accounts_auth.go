package admin

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/deliciousbuding/metapi-go/handler/admin/payloads"
	"github.com/deliciousbuding/metapi-go/platform"
	"github.com/deliciousbuding/metapi-go/routing"
	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/service/checkin"
	"github.com/deliciousbuding/metapi-go/service/oauth"
	"github.com/deliciousbuding/metapi-go/store"
)

func (h *accountsHandler) loginAccount(w http.ResponseWriter, r *http.Request) {
	setNoStore(w)
	var body payloads.AccountLoginPayload
	if err := decodeJSONRequest(r, &body); err != nil {
		writeErrorWithRequest(w, r, http.StatusBadRequest, "Invalid login payload: "+err.Error())
		return
	}

	if body.SiteID <= 0 {
		writeErrorWithRequest(w, r, http.StatusBadRequest, "Invalid siteId. Expected positive number.")
		return
	}
	if strings.TrimSpace(body.Username) == "" {
		writeErrorWithRequest(w, r, http.StatusBadRequest, "Invalid username. Expected string.")
		return
	}
	if strings.TrimSpace(body.Password) == "" {
		writeErrorWithRequest(w, r, http.StatusBadRequest, "Invalid password. Expected string.")
		return
	}

	// Get site
	var site store.Site
	if err := h.db.Get(&site, "SELECT "+service.SiteSelectColumns+" FROM sites WHERE id = ?", body.SiteID); err != nil {
		writeErrorCodeWithRequest(w, r, http.StatusNotFound, ErrorCodeSiteNotFound, "site not found")
		return
	}

	adp := platform.GetAdapter(site.Platform)
	if adp == nil {
		writeErrorWithRequest(w, r, http.StatusBadRequest, "unsupported platform: "+site.Platform)
		return
	}
	var matches []store.Account
	if err := h.db.Select(&matches,
		"SELECT "+store.AccountSelectColumns+" FROM accounts a WHERE a.site_id = ? AND a.username = ? LIMIT 2",
		body.SiteID, body.Username,
	); err != nil {
		writeErrorWithRequest(w, r, http.StatusInternalServerError, "Failed to load account.")
		return
	}
	// A display name can also belong to a relay key or OAuth connection.
	// Never attach a password to an ambiguous or independently managed row.
	if len(matches) > 1 {
		writeErrorWithRequest(w, r, http.StatusConflict, "Multiple accounts match this site and username.")
		return
	}
	reused := len(matches) == 1
	var existing store.Account
	if reused {
		existing = matches[0]
		if service.IsAPIKeyConnection(&existing) || oauth.GetOauthInfoFromAccount(&existing) != nil {
			writeErrorWithRequest(w, r, http.StatusConflict, "This username belongs to a different connection type.")
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	loginResult, err := platform.LoginReusingCredential(adp, ctx, site.URL, body.Username, body.Password, nil, service.BuildPlatformProxyConfigForToken(h.cfg, &site, body.Username), existing.AccessToken)
	if err != nil || loginResult == nil || !loginResult.Success || strings.TrimSpace(loginResult.AccessToken) == "" {
		message := "login failed"
		if err == nil && loginResult != nil && strings.TrimSpace(loginResult.Message) != "" {
			message = strings.TrimSpace(loginResult.Message)
			// Keep adapter guidance (MFA, manual PAT import, rate limits) but
			// never relay an upstream echo of a submitted or stored credential.
			for _, secret := range []string{body.Password, existing.AccessToken, coalescePtr(existing.APIToken, ""), loginResult.AccessToken} {
				if secret = strings.TrimSpace(secret); secret != "" && strings.Contains(message, secret) {
					message = "login failed"
					break
				}
			}
		}
		writeErrorCodeWithRequest(w, r, http.StatusUnauthorized, ErrorCodeUpstreamLoginFailed, message)
		return
	}
	loginAccessToken := strings.TrimSpace(loginResult.AccessToken)

	now := time.Now().UTC().Format(time.RFC3339)

	// Encrypt password for autoRelogin
	passwordCipher, encErr := service.EncryptPassword(h.cfg, body.Password)
	if encErr != nil {
		writeErrorWithRequest(w, r, http.StatusInternalServerError, "Failed to encrypt password.")
		return
	}

	extraConfig := map[string]any{
		"credentialMode": "session",
		"autoRelogin": map[string]any{
			"username":       body.Username,
			"passwordCipher": passwordCipher,
			"updatedAt":      now,
		},
	}

	if uid := loginResult.PlatformUserID; uid != nil && *uid > 0 {
		if previous, ok := service.GetPlatformUserIdFromExtraConfig(existing.ExtraConfig); ok && previous > 0 && previous != int64(*uid) {
			writeErrorWithRequest(w, r, http.StatusConflict, "Login returned a different platform user ID.")
			return
		}
		extraConfig["platformUserId"] = *uid
	}
	extraConfigStr := service.MarshalExtraConfig(extraConfig)

	accountID := existing.ID
	if reused {
		expected := &service.AccountWithSite{Account: existing, Site: site}
		err := service.WithAccountTarget(r.Context(), h.db, expected, func(tx *store.Tx, current *service.AccountWithSite) error {
			merged, err := passwordBindingConfig(current.Account.ExtraConfig, extraConfig)
			if err != nil {
				return err
			}
			return service.UpdateAccountFieldsTx(tx, accountID, map[string]any{
				"accessToken": loginAccessToken, "status": "active", "extraConfig": merged,
			})
		})
		if errors.Is(err, service.ErrAccountTargetChanged) {
			writeErrorWithRequest(w, r, http.StatusConflict, "Account or site changed during login. Retry with the current settings.")
			return
		}
		if err != nil {
			slog.Error("Failed to update login account", "err", err, "account_id", existing.ID)
			writeErrorWithRequest(w, r, http.StatusInternalServerError, "Failed to save account.")
			return
		}
	} else {
		sortOrder, _ := service.GetNextAccountSortOrder(h.db)
		if err := h.db.QueryRowx(
			`INSERT INTO accounts (site_id, username, access_token, checkin_enabled, status,
			 is_pinned, sort_order, extra_config, created_at, updated_at)
			 VALUES (?, ?, ?, ?, 'active', ?, ?, ?, ?, ?) RETURNING id`,
			body.SiteID, body.Username, loginAccessToken, true, false, sortOrder, extraConfigStr, now, now,
		).Scan(&accountID); err != nil {
			slog.Error("Failed to insert login account", "err", err, "site_id", body.SiteID)
			writeErrorWithRequest(w, r, http.StatusInternalServerError, "Failed to save account.")
			return
		}
	}

	// Fetch the created/updated account for response
	var loginAcct store.Account
	if err := h.db.Get(&loginAcct, store.AccountByIDSQL, accountID); err != nil {
		slog.Error("Failed to load login account", "err", err, "site_id", body.SiteID)
		writeErrorCodeWithRequest(w, r, http.StatusInternalServerError, ErrorCodeResourceLoadFailed, "Failed to load account.")
		return
	}
	loginAcctMap := map[string]any{
		"id":             loginAcct.ID,
		"siteId":         loginAcct.SiteID,
		"username":       loginAcct.Username,
		"apiToken":       loginAcct.APIToken,
		"balance":        loginAcct.Balance,
		"status":         loginAcct.Status,
		"isPinned":       loginAcct.IsPinned,
		"sortOrder":      loginAcct.SortOrder,
		"checkinEnabled": loginAcct.CheckinEnabled,
		"extraConfig":    extraConfigStr,
		"createdAt":      loginAcct.CreatedAt,
		"updatedAt":      loginAcct.UpdatedAt,
	}
	// Only the newly obtained session is provisioned to the caller. The
	// caller has no need for saved proxy details, relay keys or passwordCipher.
	service.RedactAccountSecrets(loginAcctMap)
	loginAcctMap["accessToken"] = loginAccessToken
	loginAcctMap["apiToken"] = nil
	// Auto-sync upstream tokens for the session-credential account (#1002);
	// report the real persisted count instead of a fixed tokenCount.
	syncReport := syncTokensAfterAccountCreate(r.Context(), h.db, h.cfg, loginAcct.ID)

	// A successful login is the only moment we know the control credential is
	// fresh. Discover and persist models now instead of leaving a brand-new
	// account at totalCount=0 until the periodic scheduler happens to run. That
	// empty interval made manual route creation produce channels with no usable
	// model and was the user-visible #1179 failure. The refresh is reported
	// honestly but remains partial initialization: the verified account and its
	// synced relay keys stay saved when a particular upstream cannot list models.
	modelRefresh := accountModelRefresher(r.Context(), h.db, loginAcct.ID, false)

	routing.InvalidateCache()
	globalAccountsCache.clear()
	writeJSON(w, http.StatusOK, map[string]any{
		"success":          true,
		"account":          loginAcctMap,
		"apiTokenFound":    loginAcct.APIToken != nil,
		"tokenCount":       syncReport.TokenCount,
		"tokenSyncStatus":  syncReport.Status,
		"tokenSyncMessage": syncReport.Message,
		"modelRefresh":     modelRefresh,
		"reusedAccount":    reused,
		"checkinStatus":    checkin.InspectBinding(r.Context(), h.cfg, h.db, &site, &loginAcct),
	})
}

// Merge preferences from the locked row. Rebuild identity and expiration
// fields exclusively from this login, even when it supplied no user ID.
func passwordBindingConfig(stored *string, binding map[string]any) (*string, error) {
	config := service.ParseExtraConfig(stored)
	if config == nil {
		if stored != nil && strings.TrimSpace(*stored) != "" {
			return nil, errors.New("invalid account configuration")
		}
		config = make(map[string]any)
	}
	for _, key := range []string{"platformUserId", "oauth", "sub2apiAuth", "tokenExpiresAt", "refreshToken", "accessToken", "apiToken", "sessionToken", "idToken"} {
		delete(config, key)
	}
	if health, ok := config["runtimeHealth"].(map[string]any); ok && health["source"] == string(service.HealthSourceAuth) {
		delete(config, "runtimeHealth")
	}
	for k, v := range binding {
		config[k] = v
	}
	return service.MarshalExtraConfig(config), nil
}
