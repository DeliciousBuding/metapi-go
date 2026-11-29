package oauth

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/deliciousbuding/metapi-go/store"
)

func refreshLeasedAccount(ctx context.Context, record refreshRecord, lease *store.CredentialRefreshLease, account store.Account, oauth *OauthInfo, def *OAuthProviderDefinition) refreshResult {
	var oauthCtx *RefreshOAuthContext
	if oauth.ProjectID != "" || oauth.ProviderData != nil {
		oauthCtx = &RefreshOAuthContext{
			ProjectID:    oauth.ProjectID,
			ProviderData: oauth.ProviderData,
		}
	}

	exchange := refreshExchange{
		def: def, accessToken: account.AccessToken, sessionToken: oauth.SessionToken, force: true,
		input: RefreshTokenInput{RefreshToken: oauth.RefreshToken, OAuth: oauthCtx, ProxyURL: resolveAccountProxyURL(account.SiteID, account.ExtraConfig)},
	}
	result, err := rotateCredential(ctx, record, lease, exchange, func(ctx context.Context, fresh *TokenSet, reuse bool) (*refreshPublication[refreshResult], error) {
		return buildAccountPublication(ctx, record.db, account, oauth, fresh, reuse)
	})
	if err != nil {
		return refreshResult{AccountID: account.ID, Err: err}
	}
	return result
}

func buildAccountPublication(ctx context.Context, db *store.DB, account store.Account, oauth *OauthInfo, refreshed *TokenSet, reuse bool) (*refreshPublication[refreshResult], error) {
	accountID := account.ID
	if oauth.AccountID != "" && refreshed.AccountID != "" && oauth.AccountID != refreshed.AccountID {
		return nil, ErrAccountChangedDuringRefresh
	}
	projectID := oauth.ProjectID
	if !reuse {
		projectID = coalesceStr(refreshed.ProjectID, projectID)
	}
	nextOauth, err := BuildOauthInfoFromAccount(&account, &OauthInfo{
		Provider:       oauth.Provider,
		AccountID:      coalesceStr(refreshed.AccountID, oauth.AccountID),
		AccountKey:     coalesceStr(refreshed.AccountKey, oauth.AccountKey, refreshed.AccountID, oauth.AccountID),
		Email:          coalesceStr(refreshed.Email, oauth.Email),
		PlanType:       coalesceStr(refreshed.PlanType, oauth.PlanType),
		ProjectID:      projectID,
		RefreshToken:   coalesceStr(refreshed.RefreshToken, oauth.RefreshToken),
		TokenExpiresAt: coalesceInt64(refreshed.TokenExpiresAt, oauth.TokenExpiresAt),
		IDToken:        coalesceStr(refreshed.IDToken, oauth.IDToken),
		ProviderData:   mergeProviderData(oauth.ProviderData, refreshed.ProviderData),
	})
	if err != nil {
		return nil, err
	}

	oauthMap := map[string]interface{}{
		"email":          nextOauth.Email,
		"planType":       nextOauth.PlanType,
		"tokenExpiresAt": nextOauth.TokenExpiresAt,
		"refreshToken":   nextOauth.RefreshToken,
		"idToken":        nextOauth.IDToken,
		"sessionToken":   nextOauth.SessionToken,
	}
	if nextOauth.ProviderData != nil {
		oauthMap["providerData"] = nextOauth.ProviderData
	}

	extraPatch := map[string]interface{}{
		"credentialMode": "session",
		"oauth":          oauthMap,
	}

	extraConfig := MergeAccountExtraConfig(account.ExtraConfig, extraPatch)
	accountKey := nextOauth.AccountKey
	if accountKey == "" {
		accountKey = nextOauth.AccountID
	}
	projectID = nextOauth.ProjectID

	now := time.Now().UTC().Format(time.RFC3339)
	update := func(tx *store.Tx) (sql.Result, error) {
		return tx.ExecContext(ctx, `UPDATE accounts SET access_token = ?, oauth_provider = ?, oauth_account_key = ?,
		 oauth_project_id = ?, extra_config = ?, status = 'active', updated_at = ?
		 WHERE id = ? AND access_token = ? AND status = ?
		 AND COALESCE(oauth_provider,'') = COALESCE(?,'')
		 AND COALESCE(oauth_account_key,'') = COALESCE(?,'')
		 AND COALESCE(oauth_project_id,'') = COALESCE(?,'')
		 AND COALESCE(extra_config,'') = COALESCE(?,'')`,
			refreshed.AccessToken, oauth.Provider, accountKey, projectID,
			extraConfig, now, accountID, account.AccessToken, account.Status,
			account.OAuthProvider, account.OAuthAccountKey, account.OAuthProjectID, account.ExtraConfig,
		)
	}
	verify := func(checkCtx context.Context) (refreshResult, error) {
		if err := verifyAccountRefreshPublication(checkCtx, db, accountID, refreshed.AccessToken, oauth.Provider, accountKey, projectID, extraConfig); err != nil {
			return refreshResult{}, err
		}
		return refreshResult{AccountID: accountID, AccessToken: refreshed.AccessToken, AccountKey: accountKey, ExtraConfig: extraConfig}, nil
	}
	return &refreshPublication[refreshResult]{refreshToken: nextOauth.RefreshToken, update: update, verify: verify}, nil
}

func verifyAccountRefreshPublication(ctx context.Context, db *store.DB, id int64, accessToken, provider, accountKey, projectID string, extraConfig *string) error {
	var current store.Account
	if err := db.GetContext(ctx, &current, `SELECT * FROM accounts WHERE id=?`, id); err != nil || current.Status != "active" || current.AccessToken != accessToken ||
		current.OAuthProvider == nil || *current.OAuthProvider != provider || current.OAuthAccountKey == nil || *current.OAuthAccountKey != accountKey ||
		current.OAuthProjectID == nil || *current.OAuthProjectID != projectID || current.ExtraConfig == nil || extraConfig == nil || *current.ExtraConfig != *extraConfig {
		return ErrAccountChangedDuringRefresh
	}
	return nil
}

func coalesceStr(values ...string) string {
	for _, v := range values {
		// Preserve the legacy blank set for opaque provider values.
		if strings.Trim(v, " \t\n\r") != "" {
			return v
		}
	}
	return ""
}

func coalesceInt64(values ...int64) int64 {
	for _, v := range values {
		if v > 0 {
			return v
		}
	}
	return 0
}

func mergeProviderData(existing, refreshed map[string]interface{}) map[string]interface{} {
	if existing == nil && refreshed == nil {
		return nil
	}
	result := make(map[string]interface{})
	for k, v := range existing {
		result[k] = v
	}
	for k, v := range refreshed {
		result[k] = v
	}
	if len(result) == 0 {
		return nil
	}
	return result
}
